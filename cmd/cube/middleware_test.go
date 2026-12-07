package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCorsMiddlewareHandlesPreflightBeforeAuth(t *testing.T) {
	next := http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("preflight must not reach the authenticated handler")
	})
	handler := corsMiddleware(next, []string{"http://127.0.0.1:5174"})

	request := httptest.NewRequest(http.MethodOptions, "http://127.0.0.1:8090/", nil)
	request.Header.Set("Origin", "http://127.0.0.1:5174")
	request.Header.Set("Access-Control-Request-Method", http.MethodPost)
	request.Header.Set("Access-Control-Request-Headers", "authorization,content-type")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want %d", response.Code, http.StatusNoContent)
	}
	if got := response.Header().Get("Access-Control-Allow-Origin"); got != "http://127.0.0.1:5174" {
		t.Fatalf("allow origin = %q", got)
	}
	if got := response.Header().Get("Access-Control-Allow-Headers"); got == "" {
		t.Fatal("missing allowed headers")
	}
}

func TestCorsMiddlewareAllowsWildcardOrigins(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	handler := corsMiddleware(next, []string{"*"})

	request := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8090/", nil)
	request.Header.Set("Origin", "http://localhost:5173")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	if got := response.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("allow origin = %q", got)
	}
}

func TestBearerTokenExtractsHeaderValue(t *testing.T) {
	if got := bearerToken("Bearer  tok"); got != "tok" {
		t.Fatalf("bearer = %q", got)
	}
	if got := bearerToken("Basic abc"); got != "" {
		t.Fatalf("non-bearer = %q", got)
	}
	if got := bearerToken(""); got != "" {
		t.Fatalf("empty = %q", got)
	}
}
