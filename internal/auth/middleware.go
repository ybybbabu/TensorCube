package auth

import (
	"context"
	"net/http"
	"strings"
)

// TokenVerifier 定义访问令牌校验能力。
type TokenVerifier interface {
	// VerifyAccessToken 校验访问令牌并返回令牌声明。
	VerifyAccessToken(ctx context.Context, tokenText string) (Claims, error)
}

// Middleware 为标准 HTTP handler 注入 Bearer Token 认证。
func Middleware(verifier TokenVerifier) func(http.Handler) http.Handler {
	return MiddlewareWithConfig(verifier, true, "")
}

// MiddlewareWithConfig injects either the verified token identity or the
// configured default user identity into the request context.
func MiddlewareWithConfig(verifier TokenVerifier, enabled bool, defaultUserID string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := ""
			header := r.Header.Get("Authorization")
			if strings.HasPrefix(header, "Bearer ") {
				token = strings.TrimPrefix(header, "Bearer ")
			}
			ctx, err := ResolveContext(r.Context(), verifier, enabled, defaultUserID, token)
			if err != nil {
				if !enabled {
					http.Error(w, "default user is not configured", http.StatusInternalServerError)
				} else if token == "" {
					http.Error(w, "missing bearer token", http.StatusUnauthorized)
				} else {
					http.Error(w, "invalid bearer token", http.StatusUnauthorized)
				}
				return
			}
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}
