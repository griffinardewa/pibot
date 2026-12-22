package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionCookieName is intentionally distinct from Website's pibot_session cookie.
	SessionCookieName = "pibot_owner_session"

	rateLimitWindow = 5 * time.Minute
	rateLimitMax    = 10
)

var (
	ErrInvalidCredentials = errors.New("email atau password owner tidak valid")
	ErrRateLimited        = errors.New("terlalu banyak percobaan login, coba lagi nanti")
)

// Identity represents the authenticated Owner principal.
type Identity struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// CredentialRecord holds the stored hash and metadata needed to verify an owner login.
type CredentialRecord struct {
	Identity     Identity
	PasswordHash string
}

// LookupFunc loads an owner credential record by normalized lowercase email.
type LookupFunc func(ctx context.Context, email string) (CredentialRecord, error)

type sessionEntry struct {
	credentialHash string
	identity       Identity
	expiresAt      time.Time
}

type attemptBucket struct {
	count   int
	resetAt time.Time
}

// Options configures the Owner authentication manager.
type Options struct {
	Lookup       LookupFunc
	EnvEmail     string
	EnvHash      string
	SessionTTL   time.Duration
	CookieSecure bool
}

// Manager provides isolated session storage, bcrypt verification, and login rate limiting.
type Manager struct {
	lookup       LookupFunc
	envEmail     string
	envHash      string
	sessionTTL   time.Duration
	cookieSecure bool

	sessMu   sync.RWMutex
	sessions map[string]sessionEntry

	rateMu   sync.Mutex
	attempts map[string]attemptBucket
}

// NewManager creates a new Owner auth Manager.
func NewManager(opts Options) *Manager {
	if opts.SessionTTL <= 0 {
		opts.SessionTTL = 12 * time.Hour
	}
	return &Manager{
		lookup:       opts.Lookup,
		envEmail:     strings.ToLower(strings.TrimSpace(opts.EnvEmail)),
		envHash:      strings.TrimSpace(opts.EnvHash),
		sessionTTL:   opts.SessionTTL,
		cookieSecure: opts.CookieSecure,
		sessions:     make(map[string]sessionEntry),
		attempts:     make(map[string]attemptBucket),
	}
}

// Login verifies owner credentials (strictly requiring role="owner") and returns a session token.
func (m *Manager) Login(ctx context.Context, remoteIP, email, password string) (Identity, string, error) {
	if !m.allowAttempt(remoteIP) {
		return Identity{}, "", ErrRateLimited
	}

	normEmail := strings.ToLower(strings.TrimSpace(email))
	if normEmail == "" || password == "" {
		return Identity{}, "", ErrInvalidCredentials
	}

	var rec CredentialRecord
	var found bool

	if m.envEmail != "" && m.envHash != "" && normEmail == m.envEmail {
		rec = CredentialRecord{
			Identity: Identity{
				ID:    "env-owner",
				Name:  "Owner",
				Email: m.envEmail,
				Role:  "owner",
			},
			PasswordHash: m.envHash,
		}
		found = true
	}

	if !found && m.lookup != nil {
		loaded, err := m.lookup(ctx, normEmail)
		if err == nil && strings.EqualFold(strings.TrimSpace(loaded.Identity.Role), "owner") {
			rec = loaded
			found = true
		}
	}

	if !found || rec.PasswordHash == "" {
		return Identity{}, "", ErrInvalidCredentials
	}
	if err := bcrypt.CompareHashAndPassword([]byte(rec.PasswordHash), []byte(password)); err != nil {
		return Identity{}, "", ErrInvalidCredentials
	}

	token := randomToken()
	hash := hashToken(token)
	m.sessMu.Lock()
	m.sessions[hash] = sessionEntry{
		identity:       rec.Identity,
		credentialHash: rec.PasswordHash,
		expiresAt:      time.Now().Add(m.sessionTTL),
	}
	m.sessMu.Unlock()
	m.resetAttempts(remoteIP)

	return rec.Identity, token, nil
}

// SetSessionCookie writes the isolated HttpOnly SameSite=Strict owner session cookie.
func (m *Manager) SetSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   int(m.sessionTTL.Seconds()),
	})
}

// ClearSessionCookie removes the owner session cookie from the browser.
func (m *Manager) ClearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   m.cookieSecure,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
}

// Logout invalidates the session associated with the current request cookie.
func (m *Manager) Logout(r *http.Request) {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		return
	}
	hash := hashToken(c.Value)
	m.sessMu.Lock()
	delete(m.sessions, hash)
	m.sessMu.Unlock()
}

// Authenticate extracts and validates the owner session from the request cookie.
func (m *Manager) Authenticate(r *http.Request) (Identity, bool) {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || strings.TrimSpace(c.Value) == "" {
		return Identity{}, false
	}
	hash := hashToken(c.Value)
	m.sessMu.RLock()
	entry, ok := m.sessions[hash]
	m.sessMu.RUnlock()
	if !ok {
		return Identity{}, false
	}
	if time.Now().After(entry.expiresAt) {
		m.sessMu.Lock()
		delete(m.sessions, hash)
		m.sessMu.Unlock()
		return Identity{}, false
	}
	if entry.identity.ID != "env-owner" && m.lookup != nil {
		current, err := m.lookup(r.Context(), entry.identity.Email)
		if err != nil || current.Identity.ID != entry.identity.ID || !strings.EqualFold(current.Identity.Role, "owner") || current.PasswordHash != entry.credentialHash {
			m.sessMu.Lock()
			delete(m.sessions, hash)
			m.sessMu.Unlock()
			return Identity{}, false
		}
		return current.Identity, true
	}
	return entry.identity, true
}

type ownerContextKey struct{}

// OwnerFromContext returns the authenticated owner identity stored by RequireOwner.
func OwnerFromContext(r *http.Request) (Identity, bool) {
	if r == nil {
		return Identity{}, false
	}
	ident, ok := r.Context().Value(ownerContextKey{}).(Identity)
	return ident, ok
}

// RequireOwner wraps an HTTP handler to enforce an active owner session.
func (m *Manager) RequireOwner(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ident, ok := m.Authenticate(r)
		if !ok {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"unauthorized"}`))
			return
		}
		ctx := context.WithValue(r.Context(), ownerContextKey{}, ident)
		next(w, r.WithContext(ctx))
	}
}

// ClientIP extracts a normalized host IP from RemoteAddr.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}

func (m *Manager) allowAttempt(ip string) bool {
	if ip == "" {
		ip = "unknown"
	}
	now := time.Now()
	m.rateMu.Lock()
	defer m.rateMu.Unlock()
	b, ok := m.attempts[ip]
	if !ok || now.After(b.resetAt) {
		m.attempts[ip] = attemptBucket{count: 1, resetAt: now.Add(rateLimitWindow)}
		return true
	}
	if b.count >= rateLimitMax {
		return false
	}
	b.count++
	m.attempts[ip] = b
	return true
}

func (m *Manager) resetAttempts(ip string) {
	if ip == "" {
		return
	}
	m.rateMu.Lock()
	delete(m.attempts, ip)
	m.rateMu.Unlock()
}

func randomToken() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}
