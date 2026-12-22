package runtime

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCollectSnapshotAndFormat(t *testing.T) {
	started := time.Now().Add(-95 * time.Second)
	snap := CollectSnapshot("whatsapp-bot", started, map[string]any{
		"media_active": 2,
	})
	if snap.Service != "whatsapp-bot" {
		t.Fatalf("Service = %q, want whatsapp-bot", snap.Service)
	}
	if snap.Status != "ok" {
		t.Fatalf("Status = %q, want ok", snap.Status)
	}
	if snap.UptimeSec < 90 {
		t.Fatalf("UptimeSec = %d, expected >= 90", snap.UptimeSec)
	}
	if snap.Goroutines <= 0 {
		t.Fatalf("Goroutines = %d, expected > 0", snap.Goroutines)
	}
	formatted := FormatDiagnostics(snap)
	if !strings.Contains(formatted, "whatsapp-bot") || !strings.Contains(formatted, "media_active") {
		t.Fatalf("FormatDiagnostics missing expected fields:\n%s", formatted)
	}
}

func TestCleanupStaleMediaOnly(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	for _, name := range []string{"pibot-dl-123", "pibot-bratvid-234", "pibot-capacity-checks-123", "pibot-dl-notmedia", "dl-123", "pibot-tovid-456"} {
		path := filepath.Join(dir, name)
		if name == "pibot-tovid-456" {
			if err := os.WriteFile(path, nil, 0600); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Mkdir(path, 0700); err != nil {
			t.Fatal(err)
		}
		if name != "pibot-bratvid-234" {
			old := now.Add(-48 * time.Hour)
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	n, err := cleanupStaleMediaAt(dir, now.Add(-24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("removed %d: %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pibot-dl-123")); !os.IsNotExist(err) {
		t.Fatal("stale media directory still present")
	}
}
