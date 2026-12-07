package terminal

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"runtime"
	"strings"
	"sync"

	"github.com/creack/pty/v2"
	"nhooyr.io/websocket"

	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/branding"
)

const (
	defaultTerminalRows = 24
	defaultTerminalCols = 120
)

// Handler exposes a terminal session scoped to a persisted conversation
// workspace. The websocket carries raw terminal input/output as JSON messages.
type Handler struct {
	app             *app.App
	allowedOrigins  map[string]struct{}
	allowAllOrigins bool
}

type message struct {
	Type string `json:"type"`
	Data string `json:"data,omitempty"`
	Rows uint16 `json:"rows,omitempty"`
	Cols uint16 `json:"cols,omitempty"`
}

// NewHandler creates an authenticated terminal websocket handler.
func NewHandler(a *app.App, origins []string) http.Handler {
	allowed := make(map[string]struct{}, len(origins))
	allowAll := false
	for _, origin := range origins {
		origin = strings.TrimSpace(origin)
		if origin == "*" {
			allowAll = true
			continue
		}
		if origin != "" {
			allowed[origin] = struct{}{}
		}
	}
	return &Handler{app: a, allowedOrigins: allowed, allowAllOrigins: allowAll}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	token := strings.TrimSpace(r.URL.Query().Get("access_token"))
	if token == "" {
		token = strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	}
	authCtx, err := h.app.ResolveAuthContext(r.Context(), token)
	if err != nil {
		if h.app.AuthEnabled {
			http.Error(w, "invalid access token", http.StatusUnauthorized)
		} else {
			http.Error(w, "default user is not configured", http.StatusInternalServerError)
		}
		return
	}
	conversationID := path.Base(path.Dir(r.URL.Path))
	identity := auth.FromContext(authCtx)
	conv, err := h.app.Conversations.GetConversation(authCtx, identity.UserID, conversationID)
	if err != nil {
		http.Error(w, "conversation is unavailable", http.StatusNotFound)
		return
	}
	workingDir := strings.TrimSpace(conv.PrimaryWorkingDir)
	info, err := os.Stat(workingDir)
	if err != nil || !info.IsDir() {
		http.Error(w, "conversation workspace is unavailable", http.StatusBadRequest)
		return
	}

	acceptOptions := &websocket.AcceptOptions{OriginPatterns: h.originPatterns(r)}
	if h.allowAllOrigins {
		acceptOptions.InsecureSkipVerify = true
	}
	conn, err := websocket.Accept(w, r, acceptOptions)
	if err != nil {
		return
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	ctx, cancel := context.WithCancel(authCtx)
	defer cancel()
	command, err := shellCommand(ctx, workingDir)
	if err != nil {
		_ = writeMessage(ctx, conn, message{Type: "error", Data: err.Error()})
		return
	}
	terminal, err := pty.StartWithSize(command, &pty.Winsize{Rows: defaultTerminalRows, Cols: defaultTerminalCols})
	if err != nil {
		_ = writeMessage(ctx, conn, message{Type: "error", Data: "start terminal: " + err.Error()})
		return
	}
	defer terminal.Close()

	var writeMu sync.Mutex
	send := func(value message) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return writeMessage(ctx, conn, value)
	}
	if err := send(message{Type: "ready", Data: workingDir}); err != nil {
		cancel()
		return
	}

	outputDone := make(chan error, 1)
	go func() {
		buffer := make([]byte, 32*1024)
		for {
			n, readErr := terminal.Read(buffer)
			if n > 0 {
				if sendErr := send(message{Type: "output", Data: string(buffer[:n])}); sendErr != nil {
					outputDone <- sendErr
					return
				}
			}
			if readErr != nil {
				outputDone <- readErr
				return
			}
		}
	}()

	for {
		kind, data, readErr := conn.Read(ctx)
		if readErr != nil {
			cancel()
			_ = terminal.Close()
			<-outputDone
			return
		}
		if kind != websocket.MessageText && kind != websocket.MessageBinary {
			continue
		}
		var input message
		if err := json.Unmarshal(data, &input); err != nil {
			_ = send(message{Type: "error", Data: "invalid terminal message"})
			continue
		}
		switch input.Type {
		case "input":
			if _, err := terminal.Write([]byte(input.Data)); err != nil {
				_ = send(message{Type: "error", Data: "write terminal input: " + err.Error()})
			}
		case "resize":
			if input.Rows == 0 || input.Cols == 0 {
				continue
			}
			if err := pty.Setsize(terminal, &pty.Winsize{Rows: input.Rows, Cols: input.Cols}); err != nil {
				_ = send(message{Type: "error", Data: "resize terminal: " + err.Error()})
			}
		case "close":
			cancel()
			_ = terminal.Close()
			<-outputDone
			return
		}
	}
}

func shellCommand(ctx context.Context, workingDir string) (*exec.Cmd, error) {
	var command *exec.Cmd
	if runtime.GOOS == "windows" {
		shell := os.Getenv("COMSPEC")
		if shell == "" {
			shell = "cmd.exe"
		}
		command = exec.CommandContext(ctx, shell)
	} else {
		shell := os.Getenv("SHELL")
		if shell == "" {
			shell = "/bin/sh"
		}
		command = exec.CommandContext(ctx, shell, "-i")
	}
	command.Dir = workingDir
	command.Env = append(os.Environ(),
		"TERM=xterm-256color",
		"TERM_PROGRAM="+branding.ID(),
		"COLORTERM=truecolor",
	)
	return command, nil
}

func writeMessage(ctx context.Context, conn *websocket.Conn, value message) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return conn.Write(ctx, websocket.MessageText, data)
}

func (h *Handler) originPatterns(r *http.Request) []string {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return nil
	}
	if _, ok := h.allowedOrigins[origin]; !ok {
		return nil
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return nil
	}
	return []string{parsed.Host}
}
