package billing

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestWebhookSignatureAndIdempotency(t *testing.T) {
	secret := "top-secret-key"
	appliedCount := 0
	proc := NewWebhookProcessor(secret, func(_ context.Context, _ WebhookEvent) error {
		appliedCount++
		return nil
	})

	payload := []byte(`{"event_id":"evt-1","tenant_id":"ten-1","plan":"paid","status":"paid"}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	sig := hex.EncodeToString(mac.Sum(nil))

	if !proc.VerifySignature(payload, sig) {
		t.Fatal("expected valid signature to verify")
	}
	if proc.VerifySignature(payload, "deadbeef") {
		t.Fatal("expected invalid signature to fail")
	}

	res1, err := proc.Process(context.Background(), WebhookEvent{
		EventID:  "evt-1",
		TenantID: "ten-1",
		Plan:     "paid",
		Status:   "paid",
	})
	if err != nil || !res1.Applied || res1.Duplicate {
		t.Fatalf("first Process = (%+v, %v), want applied=true duplicate=false", res1, err)
	}

	res2, err := proc.Process(context.Background(), WebhookEvent{
		EventID:  "evt-1",
		TenantID: "ten-1",
		Plan:     "paid",
		Status:   "paid",
	})
	if err != nil || res2.Applied || !res2.Duplicate {
		t.Fatalf("second Process = (%+v, %v), want applied=false duplicate=true", res2, err)
	}
	if appliedCount != 1 {
		t.Fatalf("appliedCount = %d, want 1", appliedCount)
	}
}
