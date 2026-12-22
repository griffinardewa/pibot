package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	coreguard "pibot/shared/core/guard"
)

var (
	ErrInvalidSignature = errors.New("invalid webhook signature")
	ErrInvalidPayload   = errors.New("invalid billing webhook payload")
)

// WebhookEvent represents a normalized payment gateway notification.
type WebhookEvent struct {
	EventID  string `json:"event_id"`
	TenantID string `json:"tenant_id"`
	Plan     string `json:"plan"`
	Status   string `json:"status"`
}

// ProcessResult reports whether an idempotent webhook event was newly applied or deduplicated.
type ProcessResult struct {
	EventID   string `json:"event_id"`
	Applied   bool   `json:"applied"`
	Duplicate bool   `json:"duplicate"`
	TenantID  string `json:"tenant_id"`
	Plan      string `json:"plan"`
}

// WebhookProcessor verifies signed payment webhooks and guarantees idempotent processing.
type WebhookProcessor struct {
	secret  string
	dedup   *coreguard.Deduplicator
	onApply func(ctx context.Context, evt WebhookEvent) error
}

// NewWebhookProcessor creates a WebhookProcessor with a 24h idempotency window.
func NewWebhookProcessor(secret string, onApply func(ctx context.Context, evt WebhookEvent) error) *WebhookProcessor {
	return &WebhookProcessor{
		secret:  strings.TrimSpace(secret),
		dedup:   coreguard.NewDeduplicator(24*time.Hour, 10000),
		onApply: onApply,
	}
}

// VerifySignature checks an HMAC-SHA256 hex signature against the raw payload.
// If no secret is configured, verification is skipped (useful for local/dev mode).
func (p *WebhookProcessor) VerifySignature(payload []byte, signatureHex string) bool {
	if p.secret == "" {
		return true
	}
	sigBytes, err := hex.DecodeString(strings.TrimSpace(signatureHex))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(p.secret))
	mac.Write(payload)
	expected := mac.Sum(nil)
	return hmac.Equal(sigBytes, expected)
}

// Process handles a verified webhook event idempotently by EventID.
func (p *WebhookProcessor) Process(ctx context.Context, evt WebhookEvent) (ProcessResult, error) {
	evt.EventID = strings.TrimSpace(evt.EventID)
	evt.TenantID = strings.TrimSpace(evt.TenantID)
	evt.Plan = strings.ToLower(strings.TrimSpace(evt.Plan))
	evt.Status = strings.ToLower(strings.TrimSpace(evt.Status))

	if evt.EventID == "" || evt.TenantID == "" {
		return ProcessResult{}, ErrInvalidPayload
	}
	if p.dedup.SeenOrMark(evt.EventID) {
		return ProcessResult{
			EventID:   evt.EventID,
			Applied:   false,
			Duplicate: true,
			TenantID:  evt.TenantID,
			Plan:      evt.Plan,
		}, nil
	}

	if evt.Status == "paid" || evt.Status == "settled" || evt.Status == "success" {
		if p.onApply != nil {
			if err := p.onApply(ctx, evt); err != nil {
				return ProcessResult{}, err
			}
		}
		return ProcessResult{
			EventID:  evt.EventID,
			Applied:  true,
			TenantID: evt.TenantID,
			Plan:     evt.Plan,
		}, nil
	}

	return ProcessResult{
		EventID:  evt.EventID,
		Applied:  false,
		TenantID: evt.TenantID,
		Plan:     evt.Plan,
	}, nil
}
