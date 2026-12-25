package business

import "testing"

func TestNormalizeFollowupTrigger(t *testing.T) {
	if got := NormalizeFollowupTrigger("completed_order"); got != "completed_order" {
		t.Fatalf("expected completed_order, got %q", got)
	}
	if got := NormalizeFollowupTrigger("unknown"); got != "unpaid_order" {
		t.Fatalf("expected fallback unpaid_order, got %q", got)
	}
}
