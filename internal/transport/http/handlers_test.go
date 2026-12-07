package httptransport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	oteltrace "go.opentelemetry.io/otel/trace"
	"nhooyr.io/websocket"

	"voice-agent-system/internal/acp"
	"voice-agent-system/internal/agent"
	"voice-agent-system/internal/agentprompt"
	"voice-agent-system/internal/app"
	"voice-agent-system/internal/auth"
	"voice-agent-system/internal/branding"
	"voice-agent-system/internal/contracts"
	"voice-agent-system/internal/conversation"
	"voice-agent-system/internal/provider"
)

func TestHTTPCreatesAgentAndStreamsTurnEvents(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)
	createUser(t, context.Background(), a, "person@example.com", "password-123456")

	loginBody := strings.NewReader(`{"email":"person@example.com","password":"password-123456"}`)
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/auth/login", loginBody)
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("login status = %d body = %s", res.Code, res.Body.String())
	}
	token := parseToken(t, res.Body.Bytes())

	agentBody := strings.NewReader(`{"name":"Coach","system_prompt":"Be brief.","system_prompt_mode":"work"}`)
	req = httptest.NewRequest(http.MethodPost, "/agents", agentBody)
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("agent status = %d body = %s", res.Code, res.Body.String())
	}
	var agentBodyJSON map[string]any
	decodeJSONBody(t, res.Body.Bytes(), &agentBodyJSON)
	agentID, _ := agentBodyJSON["id"].(string)
	if agentID == "" {
		t.Fatalf("missing id in %#v", agentBodyJSON)
	}
	if got, _ := agentBodyJSON["system_prompt"].(string); got != agentprompt.PromptForMode(agentprompt.ModeWork, nil) {
		t.Fatalf("agent system_prompt = %q, want work preset", got)
	}
	if got, _ := agentBodyJSON["system_prompt_mode"].(string); got != agentprompt.ModeWork {
		t.Fatalf("agent system_prompt_mode = %q, want %q", got, agentprompt.ModeWork)
	}
	if _, ok := agentBodyJSON["ID"]; ok {
		t.Fatalf("agent response leaked PascalCase ID: %#v", agentBodyJSON)
	}
	if _, ok := agentBodyJSON["owner_id"]; ok {
		t.Fatalf("agent response leaked owner_id: %#v", agentBodyJSON)
	}

	turnBody := bytes.NewBufferString(`{"agent_id":"` + agentID + `","audio_text":"hello over http"}`)
	req = httptest.NewRequest(http.MethodPost, "/conversations/start-turn-stream", turnBody)
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("turn status = %d body = %s", res.Code, res.Body.String())
	}
	body := res.Body.String()
	if !strings.Contains(body, "UserMessageCommitted") || !strings.Contains(body, "TTSChunk") {
		t.Fatalf("missing streaming events in %s", body)
	}
}

func TestACPRouteUsesPersistentConversationService(t *testing.T) {
	a := newTestApp()
	acpService := agent.NewPersistentService(a.Conversations, persistentHTTPRuntime{}, "local")
	handler := NewRouterWithCORSAndACP(a, []string{"http://localhost:5173"}, acpService)
	createUser(t, context.Background(), a, "acp@example.com", "password-123456")
	tokens, err := a.Auth.Login(context.Background(), "acp@example.com", "password-123456")
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(handler)
	defer server.Close()
	client, err := acp.NewHTTPClient(server.URL+"/acp", http.Header{
		"Authorization": []string{"Bearer " + tokens.AccessToken},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	ctx := context.Background()
	if err := client.Initialize(ctx); err != nil {
		t.Fatal(err)
	}
	sessionID, err := client.NewSession(ctx, "/tmp", "Be brief.")
	if err != nil {
		t.Fatal(err)
	}
	if err := client.Prompt(ctx, sessionID, "hello", nil); err != nil {
		t.Fatal(err)
	}

	claims, err := a.Auth.VerifyAccessToken(ctx, tokens.AccessToken)
	if err != nil {
		t.Fatal(err)
	}
	messages, err := a.Conversations.ListMessages(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(messages) != 2 || messages[0].Role != "user" || messages[1].Role != "assistant" {
		t.Fatalf("messages for %s = %#v, want persisted user and assistant messages", claims.UserID, messages)
	}
}

func TestHTTPLoginAcceptsAccountField(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)
	createUser(t, context.Background(), a, "admin", "password-123456")

	loginBody := strings.NewReader(`{"account":"admin","password":"password-123456"}`)
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/auth/login", loginBody)
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("login status = %d body = %s", res.Code, res.Body.String())
	}
	if token := parseToken(t, res.Body.Bytes()); token == "" {
		t.Fatal("missing access token")
	}
}

func TestAuthenticationCanBeDisabledWithoutChangingUserScopedRoutes(t *testing.T) {
	a := newTestApp()
	a.SetAuthConfig(false, "local-user")
	handler := NewRouter(a)

	configResponse := httptest.NewRecorder()
	handler.ServeHTTP(configResponse, httptest.NewRequest(http.MethodGet, "/auth/config", nil))
	if configResponse.Code != http.StatusOK || configResponse.Body.String() != `{"debug_tools":false,"enabled":false}` {
		t.Fatalf("auth config response = %d %q", configResponse.Code, configResponse.Body.String())
	}

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/v1/people", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("people status = %d body = %s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"items"`) {
		t.Fatalf("people response = %s", response.Body.String())
	}

	update := httptest.NewRecorder()
	updateRequest := httptest.NewRequest(http.MethodPatch, "/v1/preferences", strings.NewReader(`{"theme":"blue-yellow"}`))
	handler.ServeHTTP(update, updateRequest)
	if update.Code != http.StatusOK {
		t.Fatalf("anonymous preferences update status = %d body = %s", update.Code, update.Body.String())
	}

	loaded := httptest.NewRecorder()
	handler.ServeHTTP(loaded, httptest.NewRequest(http.MethodGet, "/v1/preferences", nil))
	if loaded.Code != http.StatusOK || !strings.Contains(loaded.Body.String(), `"theme":"blue-yellow"`) {
		t.Fatalf("anonymous preferences response = %d body = %s", loaded.Code, loaded.Body.String())
	}
}

func TestUserPreferencesAreAccountScoped(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)
	createUser(t, context.Background(), a, "preferences@example.com", "password-123456")
	tokens, err := a.Auth.Login(context.Background(), "preferences@example.com", "password-123456")
	if err != nil {
		t.Fatal(err)
	}

	request := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	if res := request(http.MethodPatch, "/v1/preferences", `{"theme":"blue-purple-dark"}`); res.Code != http.StatusOK {
		t.Fatalf("update preferences status = %d body = %s", res.Code, res.Body.String())
	}
	res := request(http.MethodGet, "/v1/preferences", "")
	if res.Code != http.StatusOK {
		t.Fatalf("get preferences status = %d body = %s", res.Code, res.Body.String())
	}
	var body struct {
		Theme string `json:"theme"`
	}
	decodeJSONBody(t, res.Body.Bytes(), &body)
	if body.Theme != "blue-purple-dark" {
		t.Fatalf("theme = %q, want blue-purple-dark", body.Theme)
	}
}

func TestHTTPSkillAPIReadsCurrentUsersSkillDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	skillDir := filepath.Join(home, ".agents", "skills", "review")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: review\ndescription: Review code\n---\n\nReview carefully."), 0o644); err != nil {
		t.Fatal(err)
	}

	a := newTestApp()
	handler := NewRouter(a)
	createUser(t, context.Background(), a, "skills@example.com", "password-123456")
	tokens, err := a.Auth.Login(context.Background(), "skills@example.com", "password-123456")
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/skills", nil)
	req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("list skills status = %d body = %s", res.Code, res.Body.String())
	}
	var list struct {
		Items []struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"items"`
	}
	decodeJSONBody(t, res.Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].Name != "review" || list.Items[0].Description != "Review code" {
		t.Fatalf("skills = %#v", list.Items)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/skills/review", nil)
	req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), "Review carefully.") {
		t.Fatalf("read skill status = %d body = %s", res.Code, res.Body.String())
	}
}

func TestConversationAPIListsHistoryAndPersistsPin(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)
	token, agentID := createUserAndAgentOverHTTP(t, a, handler, "conversation-api@example.com")
	conversationID := postTurnStreamAndConversationID(t, handler, token, map[string]any{
		"agent_id":   agentID,
		"audio_text": "persistent conversation",
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/conversations", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("list status = %d body = %s", res.Code, res.Body.String())
	}
	var list struct {
		Items []conversationResponse `json:"items"`
	}
	decodeJSONBody(t, res.Body.Bytes(), &list)
	if len(list.Items) != 1 || list.Items[0].ID != conversationID {
		t.Fatalf("conversations = %#v", list.Items)
	}

	patch := strings.NewReader(`{"title":"Renamed remote conversation","pinned":true,"version":1}`)
	req = httptest.NewRequest(http.MethodPatch, "/v1/conversations/"+conversationID, patch)
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("patch status = %d body = %s", res.Code, res.Body.String())
	}
	var updated conversationResponse
	decodeJSONBody(t, res.Body.Bytes(), &updated)
	if updated.Title != "Renamed remote conversation" || !updated.Pinned || updated.Version != 2 {
		t.Fatalf("updated conversation = %#v", updated)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/conversations/"+conversationID, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("get after rename status = %d body = %s", res.Code, res.Body.String())
	}
	var reloaded conversationResponse
	decodeJSONBody(t, res.Body.Bytes(), &reloaded)
	if reloaded.Title != "Renamed remote conversation" || reloaded.Version != 2 {
		t.Fatalf("reloaded conversation = %#v", reloaded)
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/conversations/"+conversationID+"/messages", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("messages status = %d body = %s", res.Code, res.Body.String())
	}
	var history struct {
		Items []messageResponse `json:"items"`
	}
	decodeJSONBody(t, res.Body.Bytes(), &history)
	if len(history.Items) != 2 || history.Items[0].Role != "user" || history.Items[1].Role != "assistant" {
		t.Fatalf("messages = %#v", history.Items)
	}
}

func TestWorkspacePreviewResolvesAbsoluteAndRelativePaths(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)
	token, agentID := createUserAndAgentOverHTTP(t, a, handler, "workspace-preview@example.com")
	root := t.TempDir()
	file := filepath.Join(root, "bubble_sort.py")
	const content = "print(1)\n"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]string{"agent_id": agentID, "title": "Workspace preview", "primary_working_dir": root})
	if err != nil {
		t.Fatal(err)
	}
	create := httptest.NewRequest(http.MethodPost, "/v1/conversations", bytes.NewReader(body))
	create.Header.Set("Authorization", "Bearer "+token)
	created := httptest.NewRecorder()
	handler.ServeHTTP(created, create)
	if created.Code != http.StatusCreated {
		t.Fatalf("create conversation: %d %s", created.Code, created.Body.String())
	}
	var conversation conversationResponse
	decodeJSONBody(t, created.Body.Bytes(), &conversation)
	for _, path := range []string{"bubble_sort.py", file} {
		req := httptest.NewRequest(http.MethodGet, "/v1/conversations/"+conversation.ID+"/files/content?path="+url.QueryEscape(path), nil)
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("preview %q: %d %s", path, res.Code, res.Body.String())
		}
		var preview workspaceFileContentResponse
		decodeJSONBody(t, res.Body.Bytes(), &preview)
		if preview.Content != content {
			t.Fatalf("preview %q: unexpected content %q", path, preview.Content)
		}
	}
}

func TestConversationAttachmentUploadStaysOutsideWorkspace(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	a := newTestApp()
	handler := NewRouter(a)
	token, agentID := createUserAndAgentOverHTTP(t, a, handler, "attachment-owner@example.com")
	workspace := t.TempDir()
	create, err := json.Marshal(map[string]string{"agent_id": agentID, "title": "Attachment", "primary_working_dir": workspace})
	if err != nil {
		t.Fatal(err)
	}
	send := func(method, path string, data []byte, contentType string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", contentType)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		return res
	}
	response := send(http.MethodPost, "/v1/conversations", create, "application/json")
	if response.Code != http.StatusCreated {
		t.Fatalf("create conversation: %d %s", response.Code, response.Body.String())
	}
	var conv conversationResponse
	decodeJSONBody(t, response.Body.Bytes(), &conv)
	prefix := "/v1/conversations/" + conv.ID

	var request bytes.Buffer
	writer := multipart.NewWriter(&request)
	part, err := writer.CreateFormFile("files", "notes.txt")
	if err != nil {
		t.Fatal(err)
	}
	const content = "uploaded notes"
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	response = send(http.MethodPost, prefix+"/attachments", request.Bytes(), writer.FormDataContentType())
	if response.Code != http.StatusCreated {
		t.Fatalf("upload: %d %s", response.Code, response.Body.String())
	}
	var upload struct {
		Items []conversationAttachmentResponse `json:"items"`
	}
	decodeJSONBody(t, response.Body.Bytes(), &upload)
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(upload.Items) != 1 || !workspaceContains(filepath.Join(realHome, branding.HomeDirectory(), "attachments"), filepath.FromSlash(upload.Items[0].Path)) {
		t.Fatalf("unexpected attachment path: %#v", upload.Items)
	}
	entries, err := os.ReadDir(workspace)
	if err != nil || len(entries) != 0 {
		t.Fatalf("upload changed workspace: %v, %v", entries, err)
	}
	response = send(http.MethodGet, prefix+"/files/content?path="+url.QueryEscape(upload.Items[0].Path), nil, "")
	if response.Code != http.StatusOK {
		t.Fatalf("preview attachment: %d %s", response.Code, response.Body.String())
	}
	var preview workspaceFileContentResponse
	decodeJSONBody(t, response.Body.Bytes(), &preview)
	if preview.Content != content {
		t.Fatalf("preview = %q, want %q", preview.Content, content)
	}
}

func TestConversationAPIDeletesConversation(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)
	token, agentID := createUserAndAgentOverHTTP(t, a, handler, "delete-conversation@example.com")
	conversationID := postTurnStreamAndConversationID(t, handler, token, map[string]any{
		"agent_id":   agentID,
		"audio_text": "delete this conversation",
	})

	req := httptest.NewRequest(http.MethodDelete, "/v1/conversations/"+conversationID+"?version=1", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d body = %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/conversations", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	var list struct {
		Items []conversationResponse `json:"items"`
	}
	decodeJSONBody(t, res.Body.Bytes(), &list)
	if len(list.Items) != 0 {
		t.Fatalf("deleted conversation still listed: %#v", list.Items)
	}
}

func TestAgentAPIListsSavedConfiguration(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)
	token, agentID := createUserAndAgentOverHTTP(t, a, handler, "list-agent@example.com")

	req := httptest.NewRequest(http.MethodGet, "/agents", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("list agents status = %d body = %s", res.Code, res.Body.String())
	}
	var body struct {
		Items []agentResponse `json:"items"`
	}
	decodeJSONBody(t, res.Body.Bytes(), &body)
	if len(body.Items) != 1 || body.Items[0].ID != agentID || body.Items[0].SystemPromptMode != agentprompt.ModeCode || body.Items[0].SystemPrompt != agentprompt.PromptForMode(agentprompt.ModeCode, nil) {
		t.Fatalf("agents = %#v", body.Items)
	}
}

func TestHTTPStartTurnStreamReusesConversation(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)

	token, agentID := createUserAndAgentOverHTTP(t, a, handler, "person@example.com")

	firstConversationID := postTurnStreamAndConversationID(t, handler, token, map[string]any{
		"agent_id":   agentID,
		"audio_text": "first turn",
	})
	secondConversationID := postTurnStreamAndConversationID(t, handler, token, map[string]any{
		"agent_id":        agentID,
		"conversation_id": firstConversationID,
		"audio_text":      "second turn",
	})

	if secondConversationID != firstConversationID {
		t.Fatalf("conversation id = %q, want reused %q", secondConversationID, firstConversationID)
	}
}

func TestHTTPRejectsMalformedJSON(t *testing.T) {
	handler := NewRouter(newTestApp())

	req := httptest.NewRequest(http.MethodPost, "/auth/login", strings.NewReader(`{"email":`))
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusBadRequest {
		t.Fatalf("login status = %d body = %s, want 400", res.Code, res.Body.String())
	}
}

func TestHTTPDoesNotMountRegisterRoute(t *testing.T) {
	handler := NewRouter(newTestApp())

	req := httptest.NewRequest(http.MethodPost, "/auth/register", strings.NewReader(`{"email":"person@example.com","password":"password-123456"}`))
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusNotFound {
		t.Fatalf("register status = %d body = %s, want 404", res.Code, res.Body.String())
	}
}

func TestHTTPHealthz(t *testing.T) {
	handler := NewRouter(newTestApp())

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusOK {
		t.Fatalf("healthz status = %d body = %s, want 200", res.Code, res.Body.String())
	}
	if body := res.Body.String(); body != "ok" {
		t.Fatalf("healthz body = %q, want %q", body, "ok")
	}
}

func TestHTTPAddsOpenTelemetryTraceIDHeader(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.TraceContext{})
	handler := NewRouter(newTestApp())

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	traceID := res.Header().Get("X-Trace-ID")
	if _, err := oteltrace.TraceIDFromHex(traceID); err != nil {
		t.Fatalf("response trace id = %q, want valid OpenTelemetry trace id: %v", traceID, err)
	}
	if len(recorder.Ended()) == 0 {
		t.Fatal("expected HTTP request span to be recorded")
	}
}

func TestHTTPCORSAllowsViteOriginPreflight(t *testing.T) {
	handler := NewRouter(newTestApp())

	req := httptest.NewRequest(http.MethodOptions, "/auth/login", nil)
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "PATCH")
	req.Header.Set("Access-Control-Request-Headers", "content-type")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d body = %s, want 204", res.Code, res.Body.String())
	}
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("allow origin = %q, want localhost vite origin", got)
	}
	if got := res.Header().Get("Access-Control-Allow-Headers"); !strings.Contains(got, "Authorization") || !strings.Contains(got, "Content-Type") {
		t.Fatalf("allow headers = %q, want Authorization and Content-Type", got)
	}
	if got := res.Header().Get("Access-Control-Allow-Methods"); !strings.Contains(got, "PUT") || !strings.Contains(got, "PATCH") || !strings.Contains(got, "DELETE") {
		t.Fatalf("allow methods = %q, want PATCH and DELETE", got)
	}
}

func TestHTTPCORSWildcardEchoesElectronOrigin(t *testing.T) {
	handler := NewRouterWithCORS(newTestApp(), []string{"*"})

	req := httptest.NewRequest(http.MethodOptions, "/auth/login", nil)
	req.Header.Set("Origin", "file://")
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)

	if res.Code != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", res.Code)
	}
	if got := res.Header().Get("Access-Control-Allow-Origin"); got != "file://" {
		t.Fatalf("allow origin = %q, want file://", got)
	}
}

func TestRouterMountedWebSocketStreamsTurnEvents(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, agent := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewRouter(a))
	defer server.Close()

	conn, _, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+"/ws?token="+tokens.AccessToken, nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")

	command := map[string]any{
		"id":   "router_ws_cmd",
		"type": "StartTurn",
		"payload": map[string]any{
			"agent_id":   agent.ID,
			"audio_text": "hello through router",
		},
	}
	data, err := json.Marshal(command)
	if err != nil {
		t.Fatalf("marshal command: %v", err)
	}
	if err := conn.Write(ctx, websocket.MessageText, data); err != nil {
		t.Fatalf("write command: %v", err)
	}

	for {
		event := readWebSocketEvent(t, ctx, conn)
		if event.CorrelationID != "router_ws_cmd" {
			t.Fatalf("event correlation_id = %q, want router_ws_cmd", event.CorrelationID)
		}
		if event.Type == contracts.EventTurnCompleted {
			return
		}
	}
}

func TestRouterMountedWebSocketAllowsConfiguredViteOrigin(t *testing.T) {
	a := newTestApp()
	ctx := context.Background()
	tokens, _ := createUserTokenAndAgent(t, ctx, a)

	server := httptest.NewServer(NewRouter(a))
	defer server.Close()

	conn, _, err := websocket.Dial(
		ctx,
		"ws"+strings.TrimPrefix(server.URL, "http")+"/ws?token="+tokens.AccessToken,
		&websocket.DialOptions{HTTPHeader: http.Header{"Origin": []string{"http://localhost:5173"}}},
	)
	if err != nil {
		t.Fatalf("dial websocket with vite origin: %v", err)
	}
	defer conn.Close(websocket.StatusNormalClosure, "")
}

func newTestApp() *app.App {
	repo := conversation.NewMemoryRepository()
	application := app.NewWithDependencies(auth.NewMemoryUserStore(), repo, []byte("test-secret"), fakeASR{}, fakeLLM{}, fakeTTS{})
	application.DefaultSystemPrompt = "Be brief."
	return application
}

type fakeASR struct{}

func (fakeASR) Transcribe(ctx context.Context, audio provider.AudioStream) ([]provider.ASREvent, error) {
	text := strings.TrimSpace(string(bytes.Join(audio.Chunks, []byte(" "))))
	if text == "" {
		text = "test transcript"
	}
	parts := strings.Fields(text)
	partial := text
	if len(parts) > 0 {
		partial = parts[0]
	}
	return []provider.ASREvent{
		{Type: "partial", Text: partial, Stability: 0.6},
		{Type: "final", Text: text, Stability: 1},
	}, nil
}

type fakeLLM struct{}

func (fakeLLM) Generate(ctx context.Context, req provider.LLMRequest) ([]provider.LLMEvent, error) {
	return []provider.LLMEvent{{Delta: "Test response to: " + req.Prompt}, {Done: true}}, nil
}

type fakeTTS struct{}

func (fakeTTS) Synthesize(ctx context.Context, req provider.TTSRequest) ([]provider.TTSEvent, error) {
	return []provider.TTSEvent{{Sequence: 1, Codec: "pcm", Audio: []byte("audio"), Done: true}}, nil
}

type persistentHTTPRuntime struct{}

func (persistentHTTPRuntime) Run(_ context.Context, req provider.AgentRequest) (<-chan provider.AgentEvent, error) {
	events := make(chan provider.AgentEvent, 2)
	events <- provider.AgentEvent{Delta: "persistent response to: " + req.Prompt}
	events <- provider.AgentEvent{Done: true}
	close(events)
	return events, nil
}

func TestWriteSSEReturnsWriteError(t *testing.T) {
	err := WriteSSE(failingResponseWriter{}, []contracts.Event{{Type: contracts.EventASRFinal}})
	if err == nil {
		t.Fatal("expected write error")
	}
}

func parseToken(t *testing.T, body []byte) string {
	t.Helper()
	var response struct {
		AccessToken string `json:"access_token"`
	}
	decodeJSONBody(t, body, &response)
	if response.AccessToken == "" {
		t.Fatalf("missing access_token in %s", body)
	}
	return response.AccessToken
}

func TestRuntimeConfigIgnoresLegacyFullHistoryMode(t *testing.T) {
	a := newTestApp()
	handler := NewRouter(a)
	token, _ := createUserAndAgentOverHTTP(t, a, handler, "history-mode@example.com")

	checkMode := func(method, payload string) {
		t.Helper()
		req := httptest.NewRequest(method, "/v1/runtime-config", strings.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		res := httptest.NewRecorder()
		handler.ServeHTTP(res, req)
		if res.Code != http.StatusOK {
			t.Fatalf("%s status = %d, body = %s", method, res.Code, res.Body)
		}
		var settings agentResponse
		decodeJSONBody(t, res.Body.Bytes(), &settings)
		if settings.HistoryMode != provider.HistoryModeFinalResponseOnly {
			t.Fatalf("%s history mode = %q", method, settings.HistoryMode)
		}
	}
	checkMode(http.MethodGet, "")
	checkMode(http.MethodPut, `{"system_prompt_mode":"code","history_mode":"full"}`)
	checkMode(http.MethodGet, "")
}

func TestPatchDefaultModelDoesNotStartMCP(t *testing.T) {
	a := newTestApp()
	t.Cleanup(func() { _ = a.Close() })
	handler := NewRouter(a)
	token, _ := createUserAndAgentOverHTTP(t, a, handler, "default-model@example.com")

	req := httptest.NewRequest(http.MethodPut, "/v1/runtime-config", strings.NewReader(`{
		"system_prompt_mode":"code",
		"shell_network":"none",
		"mcp_servers":[{
			"name":"fixture",
			"enabled":true,
			"transport":"stdio",
			"command":"command-that-must-not-start"
		}]
	}`))
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("runtime config status = %d body = %s", res.Code, res.Body.String())
	}

	req = httptest.NewRequest(http.MethodPatch, "/v1/runtime-config/default-model", strings.NewReader(`{
		"default_provider_id":"provider_1",
		"default_model_id":"model_1",
		"reasoning_effort":"high"
	}`))
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("default model status = %d body = %s", res.Code, res.Body.String())
	}
	var saved agentResponse
	decodeJSONBody(t, res.Body.Bytes(), &saved)
	if saved.DefaultProviderID != "provider_1" || saved.DefaultModelID != "model_1" || saved.ReasoningEffort != "high" {
		t.Fatalf("saved default model = %#v", saved)
	}
}

func createUserAndAgentOverHTTP(t *testing.T, a *app.App, handler http.Handler, email string) (string, string) {
	t.Helper()
	createUser(t, context.Background(), a, email, "password-123456")
	loginBody := strings.NewReader(`{"email":"` + email + `","password":"password-123456"}`)
	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/auth/login", loginBody)
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("login status = %d body = %s", res.Code, res.Body.String())
	}
	token := parseToken(t, res.Body.Bytes())

	agentBody := strings.NewReader(`{"name":"Coach","system_prompt":"Be brief.","system_prompt_mode":"code"}`)
	req = httptest.NewRequest(http.MethodPost, "/agents", agentBody)
	req.Header.Set("Authorization", "Bearer "+token)
	res = httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("agent status = %d body = %s", res.Code, res.Body.String())
	}
	var agentBodyJSON map[string]any
	decodeJSONBody(t, res.Body.Bytes(), &agentBodyJSON)
	agentID, _ := agentBodyJSON["id"].(string)
	if agentID == "" {
		t.Fatalf("missing id in %#v", agentBodyJSON)
	}
	return token, agentID
}

func postTurnStreamAndConversationID(t *testing.T, handler http.Handler, token string, body map[string]any) string {
	t.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal turn body: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/conversations/start-turn-stream", bytes.NewReader(data))
	req.Header.Set("Authorization", "Bearer "+token)
	res := httptest.NewRecorder()
	handler.ServeHTTP(res, req)
	if res.Code != http.StatusOK {
		t.Fatalf("turn status = %d body = %s", res.Code, res.Body.String())
	}
	for _, line := range strings.Split(res.Body.String(), "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event contracts.Event
		decodeJSONBody(t, []byte(strings.TrimPrefix(line, "data: ")), &event)
		if event.ConversationID != "" {
			return event.ConversationID
		}
	}
	t.Fatalf("missing conversation id in SSE body: %s", res.Body.String())
	return ""
}

func decodeJSONBody(t *testing.T, body []byte, value any) {
	t.Helper()
	if err := json.Unmarshal(body, value); err != nil {
		t.Fatalf("decode JSON %s: %v", body, err)
	}
}

func createUserTokenAndAgent(t *testing.T, ctx context.Context, a *app.App) (tokens struct {
	AccessToken  string
	RefreshToken string
}, agent conversation.Agent) {
	t.Helper()
	createUser(t, ctx, a, "ws-person@example.com", "password-123456")
	authTokens, err := a.Auth.Login(ctx, "ws-person@example.com", "password-123456")
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	claims, err := a.Auth.VerifyAccessToken(ctx, authTokens.AccessToken)
	if err != nil {
		t.Fatalf("verify access token: %v", err)
	}
	agent, err = a.Conversations.CreateAgent(ctx, claims.UserID, conversation.CreateAgentInput{Name: "Coach", SystemPrompt: "Be brief."})
	if err != nil {
		t.Fatalf("create agent: %v", err)
	}
	return struct {
		AccessToken  string
		RefreshToken string
	}(authTokens), agent
}

func createUser(t *testing.T, ctx context.Context, a *app.App, email string, password string) {
	t.Helper()
	if _, err := a.Auth.Register(ctx, email, password); err != nil {
		t.Fatalf("register user fixture: %v", err)
	}
}

func readWebSocketEvent(t *testing.T, ctx context.Context, conn *websocket.Conn) contracts.Event {
	t.Helper()
	// Binary frames carry TTS audio; text frames carry the JSON events this
	// helper decodes, so skip binaries when they arrive first.
	for {
		readCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		typ, data, err := conn.Read(readCtx)
		cancel()
		if err != nil {
			t.Fatalf("read event: %v", err)
		}
		if typ != websocket.MessageText {
			continue
		}
		var event contracts.Event
		if err := json.Unmarshal(data, &event); err != nil {
			t.Fatalf("decode event %s: %v", data, err)
		}
		return event
	}
}

type failingResponseWriter struct{}

func (failingResponseWriter) Header() http.Header {
	return http.Header{}
}

func (failingResponseWriter) Write([]byte) (int, error) {
	return 0, errors.New("write failed")
}

func (failingResponseWriter) WriteHeader(int) {}
