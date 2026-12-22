package runtime

import (
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"sort"
	"strings"
	"time"
)

// Snapshot captures live process health and memory telemetry for diagnostics across services.
type Snapshot struct {
	Service    string         `json:"service"`
	Status     string         `json:"status"`
	UptimeSec  int64          `json:"uptime_sec"`
	StartedAt  time.Time      `json:"started_at"`
	GoVersion  string         `json:"go_version"`
	NumCPU     int            `json:"num_cpu"`
	Goroutines int            `json:"goroutines"`
	AllocMB    float64        `json:"alloc_mb"`
	SysMB      float64        `json:"sys_mb"`
	NumGC      uint32         `json:"num_gc"`
	Extra      map[string]any `json:"extra,omitempty"`
}

// CollectSnapshot gathers current runtime metrics for the named service.
func CollectSnapshot(serviceName string, startedAt time.Time, extra map[string]any) Snapshot {
	if startedAt.IsZero() {
		startedAt = time.Now().UTC()
	}
	var m goruntime.MemStats
	goruntime.ReadMemStats(&m)

	uptime := int64(time.Since(startedAt).Seconds())
	if uptime < 0 {
		uptime = 0
	}

	return Snapshot{
		Service:    serviceName,
		Status:     "ok",
		UptimeSec:  uptime,
		StartedAt:  startedAt.UTC(),
		GoVersion:  goruntime.Version(),
		NumCPU:     goruntime.NumCPU(),
		Goroutines: goruntime.NumGoroutine(),
		AllocMB:    float64(m.Alloc) / (1024 * 1024),
		SysMB:      float64(m.Sys) / (1024 * 1024),
		NumGC:      m.NumGC,
		Extra:      extra,
	}
}

// FormatDiagnostics renders a concise human-readable diagnostics report for chat commands.
func FormatDiagnostics(s Snapshot) string {
	var b strings.Builder
	fmt.Fprintf(&b, "*Status Sistem (%s)*\n", s.Service)
	fmt.Fprintf(&b, "Status: `%s`\n", s.Status)
	fmt.Fprintf(&b, "Uptime: `%s`\n", formatUptime(time.Duration(s.UptimeSec)*time.Second))
	fmt.Fprintf(&b, "Memori: `%.1f MB` (Sys `%.1f MB`)\n", s.AllocMB, s.SysMB)
	fmt.Fprintf(&b, "Goroutines: `%d` | GC: `%d` | CPU: `%d`", s.Goroutines, s.NumGC, s.NumCPU)

	if len(s.Extra) > 0 {
		keys := make([]string, 0, len(s.Extra))
		for k := range s.Extra {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			fmt.Fprintf(&b, "\n%s: `%v`", k, s.Extra[k])
		}
	}
	return b.String()
}

func formatUptime(d time.Duration) string {
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	hours := int(d.Hours())
	mins := int(d.Minutes()) % 60
	secs := int(d.Seconds()) % 60
	if hours >= 24 {
		days := hours / 24
		hours = hours % 24
		return fmt.Sprintf("%dd %dh %dm", days, hours, mins)
	}
	if hours > 0 {
		return fmt.Sprintf("%dh %dm %ds", hours, mins, secs)
	}
	return fmt.Sprintf("%dm %ds", mins, secs)
}

// CleanupStaleMediaDirs only handles old WhatsApp media workspaces made by
// os.MkdirTemp. Other services and active jobs may share the system temp dir.
func CleanupStaleMediaDirs() (int, error) {
	return cleanupStaleMediaAt(os.TempDir(), time.Now().Add(-24*time.Hour))
}

func cleanupStaleMediaAt(baseDir string, cutoff time.Time) (int, error) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		name := entry.Name()
		prefix, suffix, ok := strings.Cut(strings.TrimPrefix(name, "pibot-"), "-")
		if !strings.HasPrefix(name, "pibot-") || !ok || suffix == "" || strings.Trim(suffix, "0123456789") != "" {
			continue
		}
		switch prefix {
		case "addaudio", "bratvid", "dl", "vidfix", "toaudio", "tovid", "saudio":
		default:
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.ModTime().Before(cutoff) {
			continue
		}
		if err := os.RemoveAll(filepath.Join(baseDir, name)); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
