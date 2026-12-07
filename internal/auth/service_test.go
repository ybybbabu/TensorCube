package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestServiceRegisterLoginAndVerify(t *testing.T) {
	store := NewMemoryUserStore()
	svc := NewService(store, []byte("test-secret"), time.Hour)

	user, err := svc.Register(context.Background(), "person@example.com", "correct horse battery staple")
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if user.Email != "person@example.com" {
		t.Fatalf("account = %q", user.Email)
	}

	tokens, err := svc.Login(context.Background(), "person@example.com", "correct horse battery staple")
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}

	claims, err := svc.VerifyAccessToken(context.Background(), tokens.AccessToken)
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if claims.UserID != user.ID {
		t.Fatalf("claims user = %q, want %q", claims.UserID, user.ID)
	}
}

func TestServiceRegisterLoginAndVerifyWithNonEmailAccount(t *testing.T) {
	store := NewMemoryUserStore()
	svc := NewService(store, []byte("test-secret"), time.Hour)

	user, err := svc.Register(context.Background(), " Admin ", "password-123456")
	if err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if user.Email != "admin" {
		t.Fatalf("account = %q, want admin", user.Email)
	}

	tokens, err := svc.Login(context.Background(), "ADMIN", "password-123456")
	if err != nil {
		t.Fatalf("login failed: %v", err)
	}

	claims, err := svc.VerifyAccessToken(context.Background(), tokens.AccessToken)
	if err != nil {
		t.Fatalf("verify failed: %v", err)
	}
	if claims.UserID != user.ID {
		t.Fatalf("claims user = %q, want %q", claims.UserID, user.ID)
	}
}

func TestMiddlewareInjectsAuthContext(t *testing.T) {
	store := NewMemoryUserStore()
	svc := NewService(store, []byte("test-secret"), time.Hour)
	_, _ = svc.Register(context.Background(), "person@example.com", "password-123456")
	tokens, _ := svc.Login(context.Background(), "person@example.com", "password-123456")

	var gotUserID string
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUserID = FromContext(r.Context()).UserID
		w.WriteHeader(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodGet, "/private", nil)
	req.Header.Set("Authorization", "Bearer "+tokens.AccessToken)
	res := httptest.NewRecorder()

	Middleware(svc)(next).ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("status = %d", res.Code)
	}
	if gotUserID == "" {
		t.Fatal("expected middleware to inject user id")
	}
}

func TestResolveContextUsesConfiguredDefaultUserWhenAuthenticationIsDisabled(t *testing.T) {
	ctx, err := ResolveContext(context.Background(), nil, false, "local-user", "")
	if err != nil {
		t.Fatalf("resolve disabled auth context: %v", err)
	}
	if got := FromContext(ctx).UserID; got != "local-user" {
		t.Fatalf("user id = %q, want local-user", got)
	}
}

func TestResolveContextRejectsDisabledAuthenticationWithoutDefaultUser(t *testing.T) {
	if _, err := ResolveContext(context.Background(), nil, false, "", ""); !errors.Is(err, ErrMissingIdentity) {
		t.Fatalf("resolve without default user error = %v, want %v", err, ErrMissingIdentity)
	}
}

func TestVerifyAccessTokenRejectsRefreshToken(t *testing.T) {
	store := NewMemoryUserStore()
	svc := NewService(store, []byte("test-secret"), time.Hour)
	_, _ = svc.Register(context.Background(), "person@example.com", "password-123456")
	tokens, _ := svc.Login(context.Background(), "person@example.com", "password-123456")

	if _, err := svc.VerifyAccessToken(context.Background(), tokens.RefreshToken); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("verify refresh token error = %v, want %v", err, ErrInvalidCredentials)
	}
}

func TestRegisterDuplicateAccountFails(t *testing.T) {
	store := NewMemoryUserStore()
	svc := NewService(store, []byte("test-secret"), time.Hour)

	if _, err := svc.Register(context.Background(), "person@example.com", "password-123456"); err != nil {
		t.Fatalf("register failed: %v", err)
	}
	if _, err := svc.Register(context.Background(), " PERSON@example.com ", "password-abcdef"); !errors.Is(err, ErrUserExists) {
		t.Fatalf("duplicate register error = %v, want %v", err, ErrUserExists)
	}
}

func TestRegisterRejectsInvalidAccount(t *testing.T) {
	store := NewMemoryUserStore()
	svc := NewService(store, []byte("test-secret"), time.Hour)

	for _, account := range []string{"", "ab", "person name", "person/ops"} {
		t.Run(account, func(t *testing.T) {
			if _, err := svc.Register(context.Background(), account, "password-123456"); !errors.Is(err, ErrInvalidCredentials) {
				t.Fatalf("register error = %v, want %v", err, ErrInvalidCredentials)
			}
		})
	}
}

func TestRegisterRejectsWeakPassword(t *testing.T) {
	store := NewMemoryUserStore()
	svc := NewService(store, []byte("test-secret"), time.Hour)

	if _, err := svc.Register(context.Background(), "person@example.com", "short"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("register error = %v, want %v", err, ErrInvalidCredentials)
	}
}
