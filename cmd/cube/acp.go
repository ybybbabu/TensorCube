package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"voice-agent-system/internal/acp"
	"voice-agent-system/internal/applog"
	"voice-agent-system/internal/bootstrap"
	"voice-agent-system/internal/config"
)

// runACP absorbs cmd/agentd: the ACP gateway for third-party clients, over
// stdio (local embeds) or HTTP with JWT (remote). The service is the host
// translation layer, so ACP sessions share persistence with chat turns.
func runACP(args []string) error {
	closeLog, err := applog.Setup("cube-acp")
	if err != nil {
		return err
	}
	defer closeLog()

	flags := flag.NewFlagSet("acp", flag.ContinueOnError)
	stdio := flags.Bool("stdio", false, "serve ACP over stdin/stdout")
	httpAddr := flags.String("http", "", "serve ACP over HTTP on this address")
	wsAddr := flags.String("ws", "", "serve ACP over WebSocket on this address")
	configPath := flags.String("config", config.DefaultFile(), "configuration file")
	ownerID := flags.String("owner", "", "owner ID used by the local ACP service")
	if err := flags.Parse(args); err != nil {
		return err
	}

	cfg, err := config.LoadFile(*configPath)
	if err != nil {
		return err
	}
	application, err := bootstrap.NewApplication(cfg)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := application.Close(); closeErr != nil {
			fmt.Printf("cube acp: close application: %v\n", closeErr)
		}
	}()

	resolvedOwner := strOr(*ownerID, cfg.Auth.DefaultUserID, "local")
	service := acp.NewHostSessionService(application.App.ConversationHost, application.App.ConversationHost, application.App.Conversations, resolvedOwner)
	service.SetMCPManager(application.App.MCPManager)
	server := acp.NewServerWithSystemPrompt(service, cfg.Agent.SystemPrompt)
	if *stdio || (strings.TrimSpace(*httpAddr) == "" && strings.TrimSpace(*wsAddr) == "") {
		return server.ServeStdio(context.Background(), os.Stdin, os.Stdout)
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	protected := http.NewServeMux()
	protected.HandleFunc("/acp/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	protected.Handle("/acp/ws", agentWebSocketAuth(application.App, server.WebSocketHandler()))
	protected.Handle("/", server.HTTPHandlerWithCORS(cfg.HTTP.CORSOrigins))
	if wsAddr != nil && strings.TrimSpace(*wsAddr) != "" && strings.TrimSpace(*httpAddr) == "" {
		// WS-only mode: the root serves the WebSocket handler directly.
		public2 := http.NewServeMux()
		public2.Handle("/", agentWebSocketAuth(application.App, server.WebSocketHandler()))
		var handler2 http.Handler = public2
		handler2 = corsMiddleware(handler2, cfg.HTTP.CORSOrigins)
		httpServer2 := &http.Server{Addr: *wsAddr, Handler: handler2, ReadHeaderTimeout: 10 * time.Second}
		go func() {
			<-ctx.Done()
			_ = httpServer2.Shutdown(context.Background())
		}()
		fmt.Printf("cube acp WebSocket listening on %s\n", *wsAddr)
		if err := httpServer2.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	}
	public := http.NewServeMux()
	public.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	public.Handle("/", authMiddleware(application.App, protected))
	handler := corsMiddleware(public, cfg.HTTP.CORSOrigins)
	httpServer := &http.Server{
		Addr:              *httpAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = httpServer.Shutdown(shutdownCtx)
	}()
	fmt.Printf("cube acp HTTP listening on %s (jwt=%t, cors_origins=%v)\n", *httpAddr, application.App.AuthEnabled, cfg.HTTP.CORSOrigins)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
