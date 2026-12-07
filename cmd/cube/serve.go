package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"voice-agent-system/internal/applog"
	"voice-agent-system/internal/bootstrap"
	"voice-agent-system/internal/config"
	"voice-agent-system/internal/platform/telemetry"
)

// runServe absorbs cmd/api: the resident product service (REST + WS + ACP).
func runServe(args []string) error {
	closeLog, err := applog.Setup("cube-serve")
	if err != nil {
		return err
	}
	defer closeLog()

	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	configPath := flags.String("config", config.DefaultFile(), "configuration file")
	httpAddr := flags.String("http", "", "override HTTP listen address")
	corsOrigin := flags.String("cors-origin", "", "additional CORS origin, or * for local development")
	if err := flags.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.LoadFile(*configPath)
	if err != nil {
		return err
	}
	if addr := strOr(*httpAddr, ""); addr != "" {
		cfg.HTTP.Addr = addr
	}
	if origin := strOr(*corsOrigin, ""); origin != "" {
		cfg.HTTP.CORSOrigins = append(cfg.HTTP.CORSOrigins, origin)
	}
	shutdownTelemetry, err := telemetry.Setup(ctx, telemetryFromConfig(cfg))
	if err != nil {
		return err
	}
	defer telemetry.ShutdownWithTimeout(shutdownTelemetry)

	watcher, err := config.WatchFile(*configPath, func(next config.Config) {
		fmt.Printf("config reloaded: http.addr=%s\n", next.HTTP.Addr)
	})
	if err != nil {
		fmt.Printf("config watch disabled: %v\n", err)
	} else {
		defer watcher.Close()
	}

	application, err := bootstrap.NewApplication(cfg)
	if err != nil {
		return err
	}
	defer func() {
		if err := application.Close(); err != nil {
			fmt.Printf("application close: %v\n", err)
		}
	}()

	speechCtx, stopSpeech := context.WithCancel(ctx)
	speechDone := make(chan struct{})
	go func() {
		defer close(speechDone)
		application.App.SpeechSettings.Monitor(speechCtx)
	}()
	defer func() {
		stopSpeech()
		<-speechDone
	}()

	handler := bootstrap.NewHTTPHandler(application.App, cfg)
	server := &http.Server{Addr: cfg.HTTP.Addr, Handler: handler}

	shutdownErr := make(chan error, 1)
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		shutdownErr <- server.Shutdown(shutdownCtx)
	}()

	fmt.Printf("cube serve listening on %s (WS: /ws · ACP: /acp)\n", cfg.HTTP.Addr)
	err = server.ListenAndServe()
	if err != nil && err != http.ErrServerClosed {
		return err
	}
	if err == http.ErrServerClosed && ctx.Err() != nil {
		if err := <-shutdownErr; err != nil {
			return err
		}
	}
	return nil
}

func telemetryFromConfig(cfg config.Config) telemetry.Config {
	return telemetry.Config{
		ServiceName: cfg.Observability.ServiceName,
		Environment: cfg.Observability.Environment,
		Traces: telemetry.TracesConfig{
			Enabled:     cfg.Observability.Traces.Enabled,
			Exporter:    cfg.Observability.Traces.Exporter,
			Endpoint:    cfg.Observability.Traces.Endpoint,
			SampleRatio: cfg.Observability.Traces.SampleRatio,
		},
	}
}

func strOr(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
