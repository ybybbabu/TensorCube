package acp

// Go CLI 使用的轻量 ACP Client。浏览器和桌面端使用官方 TypeScript SDK，
// 三者共用同一套 ACP 会话和事件契约。

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"

	"nhooyr.io/websocket"
)

type Client struct {
	transport         clientTransport
	nextID            atomic.Int64
	permissionHandler func(context.Context, string, string) (bool, error)
}

// SetPermissionHandler 设置收到 Agent 工具审批请求时的人工处理函数。
// 返回 false 或未设置处理器都会拒绝本次工具调用。
func (c *Client) SetPermissionHandler(handler func(context.Context, string, string) (bool, error)) {
	c.permissionHandler = handler
}

type clientTransport interface {
	Send(context.Context, message) error
	Receive(context.Context) (message, error)
	Close() error
}

type ClientOptions struct {
	Command string
	Args    []string
	CWD     string
	Env     []string
}

func NewStdioClient(ctx context.Context, options ClientOptions) (*Client, error) {
	if strings.TrimSpace(options.Command) == "" {
		return nil, errors.New("ACP stdio command is required")
	}
	cmd := exec.CommandContext(ctx, options.Command, options.Args...)
	cmd.Dir = options.CWD
	cmd.Stderr = os.Stderr
	if len(options.Env) > 0 {
		cmd.Env = append(os.Environ(), options.Env...)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Client{transport: &stdioClientTransport{cmd: cmd, in: stdin, out: bufio.NewReader(stdout)}}, nil
}

func NewWebSocketClient(ctx context.Context, endpoint string) (*Client, error) {
	conn, _, err := websocket.Dial(ctx, endpoint, nil)
	if err != nil {
		return nil, err
	}
	return &Client{transport: &websocketClientTransport{conn: conn}}, nil
}

func NewHTTPClient(endpoint string, headers http.Header) (*Client, error) {
	if strings.TrimSpace(endpoint) == "" {
		return nil, errors.New("ACP HTTP endpoint is required")
	}
	return &Client{transport: &httpClientTransport{endpoint: strings.TrimRight(endpoint, "/"), client: &http.Client{}, headers: headers.Clone()}}, nil
}

func (c *Client) Initialize(ctx context.Context) error {
	_, err := c.request(ctx, Initialize, initializeParams{ProtocolVersion: ProtocolVersion}, nil)
	return err
}

func (c *Client) NewSession(ctx context.Context, cwd, systemPrompt string) (string, error) {
	params := sessionNewParams{CWD: cwd}
	if strings.TrimSpace(systemPrompt) != "" {
		params.Meta = map[string]any{"systemPrompt": systemPrompt}
	}
	result, err := c.request(ctx, SessionNew, params, nil)
	if err != nil {
		return "", err
	}
	var session sessionNewResult
	if err := json.Unmarshal(result, &session); err != nil {
		return "", err
	}
	return session.SessionID, nil
}

func (c *Client) Prompt(ctx context.Context, sessionID, text string, onText func(string)) error {
	params := promptParams{SessionID: sessionID, Prompt: []contentBlock{{Type: "text", Text: text}}}
	_, err := c.request(ctx, SessionPrompt, params, func(msg message) {
		if msg.Method != SessionUpdate {
			return
		}
		var update sessionUpdateParams
		if json.Unmarshal(msg.Params, &update) == nil && update.Update.SessionUpdate == "agent_message_chunk" && update.Update.Content.Type == "text" && onText != nil {
			onText(update.Update.Content.Text)
		}
	})
	return err
}

func (c *Client) Cancel(ctx context.Context, sessionID string) error {
	_, err := c.request(ctx, SessionCancel, sessionIDParams{SessionID: sessionID}, nil)
	return err
}

func (c *Client) Close() error { return c.transport.Close() }

func (c *Client) request(ctx context.Context, method string, params any, onNotification func(message)) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	request := message{JSONRPC: "2.0", ID: json.RawMessage(fmt.Sprintf("%d", id)), Method: method, Params: mustRaw(params)}
	if err := c.transport.Send(ctx, request); err != nil {
		return nil, err
	}
	for {
		msg, err := c.transport.Receive(ctx)
		if err != nil {
			return nil, err
		}
		if msg.Method != "" {
			if msg.Method == SessionRequestPermission {
				if err := c.handlePermissionRequest(ctx, msg); err != nil {
					return nil, err
				}
				continue
			}
			if onNotification != nil {
				onNotification(msg)
			}
			continue
		}
		if string(msg.ID) != fmt.Sprintf("%d", id) {
			continue
		}
		if msg.Error != nil {
			return nil, errors.New(msg.Error.Message)
		}
		result, err := json.Marshal(msg.Result)
		if err != nil {
			return nil, err
		}
		return result, nil
	}
}

func (c *Client) handlePermissionRequest(ctx context.Context, request message) error {
	var params requestPermissionParams
	if err := json.Unmarshal(request.Params, &params); err != nil {
		return err
	}
	allow := false
	var err error
	if c.permissionHandler != nil {
		allow, err = c.permissionHandler(ctx, params.SessionID, params.ToolCall.Title)
		if err != nil {
			return err
		}
	}
	optionID := "reject_once"
	if allow {
		optionID = "allow_once"
	}
	return c.transport.Send(ctx, message{JSONRPC: "2.0", ID: request.ID, Result: requestPermissionResponse{Outcome: permissionOutcome{Outcome: "selected", OptionID: optionID}}})
}

type stdioClientTransport struct {
	cmd *exec.Cmd
	in  io.WriteCloser
	out *bufio.Reader
	mu  sync.Mutex
}

func (t *stdioClientTransport) Send(_ context.Context, msg message) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	return writeJSONLine(t.in, msg)
}
func (t *stdioClientTransport) Receive(ctx context.Context) (message, error) {
	type result struct {
		msg message
		err error
	}
	ch := make(chan result, 1)
	go func() {
		line, err := t.out.ReadBytes('\n')
		if err != nil {
			ch <- result{err: err}
			return
		}
		var msg message
		err = json.Unmarshal(line, &msg)
		ch <- result{msg: msg, err: err}
	}()
	select {
	case <-ctx.Done():
		return message{}, ctx.Err()
	case r := <-ch:
		return r.msg, r.err
	}
}
func (t *stdioClientTransport) Close() error {
	_ = t.in.Close()
	if t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
	return t.cmd.Wait()
}

type websocketClientTransport struct {
	conn *websocket.Conn
	mu   sync.Mutex
}

func (t *websocketClientTransport) Send(ctx context.Context, msg message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.conn.Write(ctx, websocket.MessageText, data)
}
func (t *websocketClientTransport) Receive(ctx context.Context) (message, error) {
	_, data, err := t.conn.Read(ctx)
	if err != nil {
		return message{}, err
	}
	var msg message
	err = json.Unmarshal(data, &msg)
	return msg, err
}
func (t *websocketClientTransport) Close() error {
	return t.conn.Close(websocket.StatusNormalClosure, "")
}

type httpClientTransport struct {
	endpoint     string
	client       *http.Client
	headers      http.Header
	connectionID string
	sessionID    string
	stream       io.ReadCloser
	reader       *bufio.Reader
	queued       []message
	mu           sync.Mutex
}

func (t *httpClientTransport) Send(ctx context.Context, msg message) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.endpoint, strings.NewReader(string(data)))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	copyHeaders(req.Header, t.headers)
	if t.connectionID != "" {
		req.Header.Set(connectionHeader, t.connectionID)
	}
	if t.sessionID != "" {
		req.Header.Set(sessionHeader, t.sessionID)
	}
	resp, err := t.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("ACP HTTP %s: %s", resp.Status, strings.TrimSpace(string(body)))
	}
	if id := resp.Header.Get(connectionHeader); id != "" {
		t.connectionID = id
	}
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return nil
	}
	var result message
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return err
	}
	// The synchronous initialize response is returned by the next Receive call.
	t.mu.Lock()
	t.queued = append(t.queued, result)
	t.mu.Unlock()
	return nil
}
func (t *httpClientTransport) Receive(ctx context.Context) (message, error) {
	t.mu.Lock()
	if len(t.queued) > 0 {
		msg := t.queued[0]
		t.queued = t.queued[1:]
		t.mu.Unlock()
		return msg, nil
	}
	reader := t.reader
	t.mu.Unlock()
	if reader == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.endpoint, nil)
		if err != nil {
			return message{}, err
		}
		req.Header.Set(connectionHeader, t.connectionID)
		if t.sessionID != "" {
			req.Header.Set(sessionHeader, t.sessionID)
		}
		copyHeaders(req.Header, t.headers)
		resp, err := t.client.Do(req)
		if err != nil {
			return message{}, err
		}
		if resp.StatusCode >= 300 {
			resp.Body.Close()
			return message{}, fmt.Errorf("ACP HTTP stream: %s", resp.Status)
		}
		t.mu.Lock()
		t.stream, t.reader = resp.Body, bufio.NewReader(resp.Body)
		reader = t.reader
		t.mu.Unlock()
	}
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return message{}, err
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "" {
			continue
		}
		var msg message
		if err := json.Unmarshal([]byte(payload), &msg); err != nil {
			return message{}, err
		}
		if msg.Method == "" && t.sessionID == "" {
			var p sessionNewResult
			result, _ := json.Marshal(msg.Result)
			if json.Unmarshal(result, &p) == nil && p.SessionID != "" {
				t.mu.Lock()
				t.sessionID = p.SessionID
				stream := t.stream
				t.stream = nil
				t.reader = nil
				t.mu.Unlock()
				if stream != nil {
					_ = stream.Close()
				}
			}
		}
		return msg, nil
	}
}
func (t *httpClientTransport) Close() error {
	if t.stream != nil {
		_ = t.stream.Close()
	}
	if t.connectionID != "" {
		req, _ := http.NewRequest(http.MethodDelete, t.endpoint, nil)
		req.Header.Set(connectionHeader, t.connectionID)
		copyHeaders(req.Header, t.headers)
		if resp, err := t.client.Do(req); err == nil {
			_ = resp.Body.Close()
		}
	}
	return nil
}

func copyHeaders(dst, src http.Header) {
	for key, values := range src {
		for _, value := range values {
			dst.Add(key, value)
		}
	}
}
