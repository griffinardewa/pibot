package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestLoginRoleEnforcementAndLogout(t *testing.T) {
	hash, err := bcrypt.GenerateFromPassword([]byte("super-secret"), bcrypt.MinCost)
	if err != nil {
		t.Fatalf("bcrypt: %v", err)
	}

	mgr := NewManager(Options{
		SessionTTL: time.Hour,
		Lookup: func(_ context.Context, email string) (CredentialRecord, error) {
			switch email {
			case "owner@pibot.id":
				return CredentialRecord{
					Identity:     Identity{ID: "u1", Name: "Boss", Email: email, Role: "owner"},
					PasswordHash: string(hash),
				}, nil
			case "user@pibot.id":
				return CredentialRecord{
					Identity:     Identity{ID: "u2", Name: "Regular", Email: email, Role: "user"},
					PasswordHash: string(hash),
				}, nil
			default:
				return CredentialRecord{}, errors.New("not found")
			}
		},
	})

	// Non-owner role must be rejected even with the correct password.
	if _, _, err := mgr.Login(context.Background(), "127.0.0.1", "user@pibot.id", "super-secret"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected non-owner rejection, got %v", err)
	}

	// Owner with valid password succeeds.
	ident, token, err := mgr.Login(context.Background(), "127.0.0.1", "owner@pibot.id", "super-secret")
	if err != nil {
		t.Fatalf("expected owner login success, got %v", err)
	}
	if ident.Role != "owner" || token == "" {
		t.Fatalf("unexpected login result: %+v tokenLen=%d", ident, len(token))
	}

	req := httptest.NewRequest(http.MethodGet, "/api/owner/health", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
	if _, ok := mgr.Authenticate(req); !ok {
		t.Fatal("expected valid session")
	}

	mgr.Logout(req)
	if _, ok := mgr.Authenticate(req); ok {
		t.Fatal("expected invalidated session after logout")
	}
}

func TestLoginRateLimit(t *testing.T) {
	mgr := NewManager(Options{})
	for i := 0; i < rateLimitMax; i++ {
		if _, _, err := mgr.Login(context.Background(), "10.0.0.1", "x@y.com", "wrong"); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: expected invalid credentials, got %v", i, err)
		}
	}
	if _, _, err := mgr.Login(context.Background(), "10.0.0.1", "x@y.com", "wrong"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("expected rate limit error, got %v", err)
	}
}
