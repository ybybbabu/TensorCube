package main

import (
	"net/http"
	"strings"

	"voice-agent-system/internal/app"
)

// corsMiddleware handles browser preflight before authentication. The ACP
// transport also emits these headers for normal responses, but auth must not
// reject OPTIONS requests before the transport can do so.
func corsMiddleware(next http.Handler, configuredOrigins []string) http.Handler {
	allowedOrigins := make(map[string]struct{}, len(configuredOrigins))
	allowAllOrigins := false
	for _, configuredOrigin := range configuredOrigins {
		origin := strings.TrimSpace(configuredOrigin)
		if origin == "*" {
			allowAllOrigins = true
			continue
		}
		if origin != "" {
			allowedOrigins[origin] = struct{}{}
		}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		_, originAllowed := allowedOrigins[origin]
		if allowAllOrigins {
			originAllowed = origin != ""
		}
		if originAllowed {
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Acp-Connection-Id, Acp-Session-Id")
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Expose-Headers", "Acp-Connection-Id, Acp-Session-Id")
		}
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func authMiddleware(application *app.App, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := bearerToken(r.Header.Get("Authorization"))
		ctx, err := application.ResolveAuthContext(r.Context(), token)
		if err != nil {
			if application.AuthEnabled {
				if token == "" {
					http.Error(w, "missing bearer token", http.StatusUnauthorized)
				} else {
					http.Error(w, "invalid bearer token", http.StatusUnauthorized)
				}
			} else {
				http.Error(w, "default user is not configured", http.StatusInternalServerError)
			}
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func agentWebSocketAuth(application *app.App, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.URL.Query().Get("access_token")
		if token == "" {
			token = bearerToken(r.Header.Get("Authorization"))
		}
		ctx, err := application.ResolveAuthContext(r.Context(), token)
		if err != nil {
			if application.AuthEnabled {
				if token == "" {
					http.Error(w, "missing bearer token", http.StatusUnauthorized)
				} else {
					http.Error(w, "invalid bearer token", http.StatusUnauthorized)
				}
			} else {
				http.Error(w, "default user is not configured", http.StatusInternalServerError)
			}
			return
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func bearerToken(header string) string {
	const prefix = "Bearer "
	if len(header) > len(prefix) && strings.HasPrefix(header, prefix) {
		return strings.TrimSpace(strings.TrimPrefix(header, prefix))
	}
	return ""
}
