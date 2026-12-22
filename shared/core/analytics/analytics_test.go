package analytics

import (
	"testing"
	"time"
)

func TestTrackerRecordAndSummary(t *testing.T) {
	tr := NewTracker()
	tr.Record("whatsapp", "brat", true, 120*time.Millisecond)
	tr.Record("whatsapp", "brat", true, 80*time.Millisecond)
	tr.Record("whatsapp", "tt", false, 200*time.Millisecond)
	tr.Record("telegram", "status", true, 10*time.Millisecond)

	sum := tr.Summary()
	if sum.TotalHits != 4 || sum.SuccessHits != 3 || sum.ErrorHits != 1 {
		t.Fatalf("unexpected totals: %+v", sum)
	}
	if len(sum.Features) != 3 {
		t.Fatalf("expected 3 feature buckets, got %d", len(sum.Features))
	}
	if sum.Features[0].Feature != "brat" || sum.Features[0].TotalHits != 2 {
		t.Fatalf("expected top feature brat with 2 hits, got %+v", sum.Features[0])
	}
}
