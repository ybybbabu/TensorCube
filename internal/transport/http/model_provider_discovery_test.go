package httptransport

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"voice-agent-system/internal/conversation"
)

func TestDiscoverModelsUsesProviderCredentialsAndParsesCatalog(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("path = %q, want /v1/models", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer provider-key" {
			t.Fatalf("authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"model-a","display_name":"Model A"},{"id":"model-b","name":"Model B"}]}`))
	}))
	defer server.Close()

	models, err := discoverModels(context.Background(), conversation.ModelProvider{
		Protocol: "openai-chat",
		BaseURL:  server.URL + "/v1",
		APIKey:   "provider-key",
	})
	if err != nil {
		t.Fatalf("discover models: %v", err)
	}
	if len(models) != 2 || models[0].ID != "model-a" || models[0].Name != "Model A" || models[1].Name != "Model B" {
		t.Fatalf("models = %#v", models)
	}
}
