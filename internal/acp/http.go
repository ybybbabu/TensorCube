package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	connectionHeader = "Acp-Connection-Id"
	sessionHeader    = "Acp-Session-Id"
)

type httpTransport struct {
	server       *Server
	allowed      map[string]struct{}
	allowAll     bool
	restrictCORS bool
	mu           sync.Mutex
	connections  map[string]*httpConnection
}

type httpConnection struct {
	id       string
	ctx      context.Context
	cancel   context.CancelFunc
	mu       sync.Mutex
	general  chan []byte
	sessions map[string]chan []byte
	done     chan struct{}
	once     sync.Once
	peer     *rpcPeer
}

func newHTTPTransport(server *Server, origins []string) *httpTransport {
	transport := &httpTransport{
		server:       server,
		allowed:      make(map[string]struct{}, len(origins)),
		restrictCORS: origins != nil,
		connections:  make(map[string]*httpConnection),
	}
	for _, origin := range origins {
		origin = strings.TrimSpace(origin)
		if origin == "*" {
			transport.allowAll = true
			continue
		}
		if origin != "" {
			transport.allowed[origin] = struct{}{}
		}
	}
	return transport
}

func (h *httpTransport) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h.setHTTPHeaders(w, r)
	switch r.Method {
	case http.MethodOptions:
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPost:
		h.post(w, r)
	case http.MethodGet:
		h.events(w, r)
	case http.MethodDelete:
		h.delete(w, r)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (h *httpTransport) post(w http.ResponseWriter, r *http.Request) {
	var request message
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		h.writeError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	connectionID := r.Header.Get(connectionHeader)
	if connectionID == "" {
		if request.Method != Initialize {
			h.writeError(w, http.StatusBadRequest, "first ACP request must be initialize")
			return
		}
		connection := h.newConnection(r.Context())
		var output message
		if err := h.server.handle(r.Context(), request, func(value message) error {
			output = value
			return nil
		}); err != nil {
			h.closeConnection(connection.id)
			h.writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		w.Header().Set(connectionHeader, connection.id)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(output)
		return
	}

	connection := h.connection(connectionID)
	if connection == nil {
		h.writeError(w, http.StatusNotFound, "ACP connection not found")
		return
	}
	if request.Method == "" && hasRequestID(request.ID) && connection.peer.resolve(request) {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	sessionID := r.Header.Get(sessionHeader)
	if sessionID == "" {
		var params struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(request.Params, &params)
		sessionID = params.SessionID
	}
	go func() {
		_ = h.server.handle(withPermissionRequester(connection.ctx, connection.peer), request, func(value message) error {
			data, err := json.Marshal(value)
			if err != nil {
				return err
			}
			connection.enqueue(sessionID, data)
			return nil
		})
	}()
	w.WriteHeader(http.StatusAccepted)
}

func (h *httpTransport) events(w http.ResponseWriter, r *http.Request) {
	connection := h.connection(r.Header.Get(connectionHeader))
	if connection == nil {
		h.writeError(w, http.StatusNotFound, "ACP connection not found")
		return
	}
	sessionID := r.Header.Get(sessionHeader)
	stream := connection.general
	if sessionID != "" {
		stream = connection.sessionStream(sessionID)
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	flusher, ok := w.(http.Flusher)
	if !ok {
		h.writeError(w, http.StatusInternalServerError, "SSE unsupported")
		return
	}
	flusher.Flush()
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case data := <-stream:
			_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
		case <-heartbeat.C:
			_, _ = fmt.Fprint(w, ": heartbeat\n\n")
			flusher.Flush()
		case <-connection.done:
			return
		case <-r.Context().Done():
			return
		}
	}
}

func (h *httpTransport) delete(w http.ResponseWriter, r *http.Request) {
	id := r.Header.Get(connectionHeader)
	if id == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	h.closeConnection(id)
	w.WriteHeader(http.StatusNoContent)
}

func (h *httpTransport) newConnection(parent context.Context) *httpConnection {
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	connection := &httpConnection{
		id:       fmt.Sprintf("acp_%d", time.Now().UnixNano()),
		ctx:      ctx,
		cancel:   cancel,
		general:  make(chan []byte, 32),
		sessions: make(map[string]chan []byte),
		done:     make(chan struct{}),
	}
	connection.peer = newRPCPeer(func(value message) error {
		data, err := json.Marshal(value)
		if err != nil {
			return err
		}
		var params struct {
			SessionID string `json:"sessionId"`
		}
		_ = json.Unmarshal(value.Params, &params)
		connection.enqueue(params.SessionID, data)
		return nil
	})
	h.mu.Lock()
	h.connections[connection.id] = connection
	h.mu.Unlock()
	return connection
}

func (h *httpTransport) connection(id string) *httpConnection {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.connections[id]
}

func (h *httpTransport) closeConnection(id string) {
	h.mu.Lock()
	connection := h.connections[id]
	delete(h.connections, id)
	h.mu.Unlock()
	if connection != nil {
		connection.once.Do(func() {
			connection.cancel()
			close(connection.done)
		})
	}
}

func (c *httpConnection) sessionStream(id string) chan []byte {
	if id == "" {
		return c.general
	}
	// Session streams are created lazily. The ACP client opens this stream
	// immediately before its first session-scoped request.
	c.mu.Lock()
	defer c.mu.Unlock()
	if stream, ok := c.sessions[id]; ok {
		return stream
	}
	stream := make(chan []byte, 64)
	c.sessions[id] = stream
	return stream
}

func (c *httpConnection) enqueue(sessionID string, data []byte) {
	if sessionID == "" {
		enqueueLatest(c.general, c.done, data)
		return
	}
	stream := c.sessionStream(sessionID)
	enqueueLatest(stream, c.done, data)
}

// enqueueLatest keeps HTTP ACP event delivery best effort. A disconnected or
// slow SSE consumer must not block an Agent turn after its state has already
// been persisted. When a bounded stream is full, discard its oldest transient
// update and retain the newest state instead.
func enqueueLatest(stream chan []byte, done <-chan struct{}, data []byte) {
	select {
	case stream <- data:
		return
	case <-done:
		return
	default:
	}

	select {
	case <-stream:
	default:
	}
	select {
	case stream <- data:
	case <-done:
	default:
	}
}

func (h *httpTransport) setHTTPHeaders(w http.ResponseWriter, r *http.Request) {
	origin := r.Header.Get("Origin")
	if h.restrictCORS && !h.allowAll {
		if _, ok := h.allowed[origin]; !ok {
			return
		}
	}
	if h.restrictCORS && origin == "" {
		return
	}
	if origin == "" {
		origin = "*"
	}
	w.Header().Set("Access-Control-Allow-Credentials", "true")
	w.Header().Set("Vary", "Origin")
	w.Header().Set("Access-Control-Allow-Origin", origin)
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Acp-Connection-Id, Acp-Session-Id")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	w.Header().Set("Access-Control-Expose-Headers", "Acp-Connection-Id, Acp-Session-Id")
}

func (h *httpTransport) writeError(w http.ResponseWriter, status int, message string) {
	http.Error(w, message, status)
}
