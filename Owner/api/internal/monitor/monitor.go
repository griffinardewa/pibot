package monitor

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	coreruntime "pibot/shared/core/runtime"
)

const (
	StatusOK           = "ok"
	StatusDegraded     = "degraded"
	StatusDown         = "down"
	StatusUnconfigured = "unconfigured"

	maxHistorySamples = 40
	maxIncidents      = 50
)

// Target configures the HTTP endpoints and internal health checks to probe.
type Target struct {
	WebsiteURL         string
	APIInternalURL     string
	WAInternalURL      string
	WAInternalToken    string
	TelegramHealthURL  string
	DatabaseCheck      func(context.Context) error
	EventBusCheck      func(context.Context) error
	EventBusConfigured bool
	DatabaseConfigured bool
	Interval           time.Duration
	Timeout            time.Duration
	StartedAt          time.Time
	OnSnapshot         func(SystemSnapshot)
}

// ServiceCheck captures the latest probe result for a single dependency.
type ServiceCheck struct {
	Name       string         `json:"name"`
	URL        string         `json:"url,omitempty"`
	Status     string         `json:"status"`
	HTTPStatus int            `json:"http_status,omitempty"`
	LatencyMS  float64        `json:"latency_ms"`
	Error      string         `json:"error,omitempty"`
	CheckedAt  time.Time      `json:"checked_at"`
	Meta       map[string]any `json:"meta,omitempty"`
}

// StateChange captures a status transition for a monitored service between ticks.
type StateChange struct {
	Service string `json:"service"`
	From    string `json:"from"`
	To      string `json:"to"`
}

// Incident records a timestamped status transition across the monitored services.
type Incident struct {
	Service   string    `json:"service"`
	From      string    `json:"from"`
	To        string    `json:"to"`
	Timestamp time.Time `json:"timestamp"`
	Error     string    `json:"error,omitempty"`
}

// SystemSnapshot aggregates all monitored service checks and Owner runtime telemetry.
type SystemSnapshot struct {
	CheckedAt      time.Time            `json:"checked_at"`
	OverallStatus  string               `json:"overall_status"`
	OwnerRuntime   coreruntime.Snapshot `json:"owner_runtime"`
	Services       []ServiceCheck       `json:"services"`
	Changes        []StateChange        `json:"changes,omitempty"`
	LatencyHistory map[string][]float64 `json:"latency_history,omitempty"`
	Incidents      []Incident           `json:"incidents,omitempty"`
}

// Prober runs concurrent health probes on a fixed interval with zero blocking for readers.
type Prober struct {
	target Target
	client *http.Client

	mu         sync.RWMutex
	latest     SystemSnapshot
	prevStates map[string]string
	history    map[string][]float64
	incidents  []Incident
}

// NewProber creates a Prober configured with safe defaults.
func NewProber(target Target) *Prober {
	if target.Interval <= 0 {
		target.Interval = 3 * time.Second
	}
	if target.Timeout <= 0 {
		target.Timeout = 2 * time.Second
	}
	if target.StartedAt.IsZero() {
		target.StartedAt = time.Now().UTC()
	}
	target.WebsiteURL = strings.TrimRight(strings.TrimSpace(target.WebsiteURL), "/")
	target.APIInternalURL = strings.TrimRight(strings.TrimSpace(target.APIInternalURL), "/")
	target.WAInternalURL = strings.TrimRight(strings.TrimSpace(target.WAInternalURL), "/")
	target.TelegramHealthURL = strings.TrimRight(strings.TrimSpace(target.TelegramHealthURL), "/")

	return &Prober{
		target: target,
		client: &http.Client{
			Timeout: target.Timeout,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
		prevStates: make(map[string]string),
		history:    make(map[string][]float64),
		incidents:  make([]Incident, 0, maxIncidents),
	}
}

// Latest returns the most recently collected snapshot.
func (p *Prober) Latest() SystemSnapshot {
	p.mu.RLock()
	snap := p.latest
	p.mu.RUnlock()
	if snap.CheckedAt.IsZero() {
		return p.emptySnapshot()
	}
	return snap
}

// Start runs an immediate probe and continues probing every Interval until ctx is canceled.
func (p *Prober) Start(ctx context.Context) {
	p.ProbeOnce(ctx)
	ticker := time.NewTicker(p.target.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			p.ProbeOnce(ctx)
		}
	}
}

// ProbeOnce executes all service probes concurrently and stores the resulting snapshot.
func (p *Prober) ProbeOnce(ctx context.Context) SystemSnapshot {
	checks := make([]ServiceCheck, 6)
	var wg sync.WaitGroup

	run := func(idx int, fn func() ServiceCheck) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			checks[idx] = fn()
		}()
	}

	run(0, func() ServiceCheck {
		return p.probeHTTP(ctx, "website", p.target.WebsiteURL, "/healthz", "")
	})
	run(1, func() ServiceCheck {
		return p.probeHTTP(ctx, "api", p.target.APIInternalURL, "/api/system/health?shallow=1", "")
	})
	run(2, func() ServiceCheck {
		return p.probeHTTP(ctx, "whatsapp", p.target.WAInternalURL, "/internal/readyz", p.target.WAInternalToken)
	})
	run(3, func() ServiceCheck {
		return p.probeHTTP(ctx, "telegram", p.target.TelegramHealthURL, "/readyz", "")
	})
	run(4, func() ServiceCheck {
		return p.probeFn(ctx, "database", p.target.DatabaseConfigured, p.target.DatabaseCheck)
	})
	run(5, func() ServiceCheck {
		return p.probeFn(ctx, "event_bus", p.target.EventBusConfigured, p.target.EventBusCheck)
	})

	wg.Wait()

	now := time.Now().UTC()
	overall := computeOverall(checks)

	p.mu.Lock()
	var changes []StateChange
	for _, c := range checks {
		if prev, ok := p.prevStates[c.Name]; ok && prev != c.Status {
			changes = append(changes, StateChange{
				Service: c.Name,
				From:    prev,
				To:      c.Status,
			})
			inc := Incident{
				Service:   c.Name,
				From:      prev,
				To:        c.Status,
				Timestamp: now,
				Error:     c.Error,
			}
			p.incidents = append([]Incident{inc}, p.incidents...)
			if len(p.incidents) > maxIncidents {
				p.incidents = p.incidents[:maxIncidents]
			}
		}
		p.prevStates[c.Name] = c.Status

		if c.Status != StatusUnconfigured {
			samples := append(p.history[c.Name], c.LatencyMS)
			if len(samples) > maxHistorySamples {
				samples = samples[len(samples)-maxHistorySamples:]
			}
			p.history[c.Name] = samples
		}
	}

	histCopy := make(map[string][]float64, len(p.history))
	for k, v := range p.history {
		dup := make([]float64, len(v))
		copy(dup, v)
		histCopy[k] = dup
	}
	incCopy := make([]Incident, len(p.incidents))
	copy(incCopy, p.incidents)

	snap := SystemSnapshot{
		CheckedAt:      now,
		OverallStatus:  overall,
		OwnerRuntime:   coreruntime.CollectSnapshot("owner-panel", p.target.StartedAt, nil),
		Services:       checks,
		Changes:        changes,
		LatencyHistory: histCopy,
		Incidents:      incCopy,
	}
	p.latest = snap
	p.mu.Unlock()

	if p.target.OnSnapshot != nil {
		p.target.OnSnapshot(snap)
	}
	return snap
}

func (p *Prober) emptySnapshot() SystemSnapshot {
	return SystemSnapshot{
		CheckedAt:     time.Now().UTC(),
		OverallStatus: StatusUnconfigured,
		OwnerRuntime:  coreruntime.CollectSnapshot("owner-panel", p.target.StartedAt, nil),
		Services:      []ServiceCheck{},
	}
}

func (p *Prober) probeHTTP(ctx context.Context, name, baseURL, path, token string) ServiceCheck {
	now := time.Now().UTC()
	if baseURL == "" {
		return ServiceCheck{Name: name, Status: StatusUnconfigured, CheckedAt: now}
	}
	targetURL := baseURL + path
	probeCtx, cancel := context.WithTimeout(ctx, p.target.Timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet, targetURL, nil)
	if err != nil {
		return ServiceCheck{
			Name:      name,
			URL:       targetURL,
			Status:    StatusDown,
			Error:     err.Error(),
			CheckedAt: now,
		}
	}
	if token != "" {
		req.Header.Set("X-Internal-Token", token)
	}

	start := time.Now()
	resp, err := p.client.Do(req)
	latencyMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		return ServiceCheck{
			Name:      name,
			URL:       targetURL,
			Status:    StatusDown,
			LatencyMS: latencyMS,
			Error:     err.Error(),
			CheckedAt: now,
		}
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16*1024))
	check := ServiceCheck{
		Name:       name,
		URL:        targetURL,
		HTTPStatus: resp.StatusCode,
		LatencyMS:  latencyMS,
		CheckedAt:  now,
	}

	if resp.StatusCode >= 200 && resp.StatusCode < 400 {
		check.Status = StatusOK
	} else {
		check.Status = StatusDown
		check.Error = fmt.Sprintf("HTTP %d", resp.StatusCode)
	}

	// Extract lightweight telemetry when the service returns a JSON runtime snapshot.
	if len(body) > 0 && strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "application/json") {
		var payload map[string]any
		if err := json.Unmarshal(body, &payload); err == nil {
			if statusStr, ok := payload["status"].(string); ok && strings.EqualFold(statusStr, "degraded") && check.Status == StatusOK {
				check.Status = StatusDegraded
			}
			meta := extractMeta(payload)
			if len(meta) > 0 {
				check.Meta = meta
			}
		}
	}

	return check
}

func (p *Prober) probeFn(ctx context.Context, name string, configured bool, check func(context.Context) error) ServiceCheck {
	now := time.Now().UTC()
	if !configured || check == nil {
		return ServiceCheck{Name: name, Status: StatusUnconfigured, CheckedAt: now}
	}
	probeCtx, cancel := context.WithTimeout(ctx, p.target.Timeout)
	defer cancel()

	start := time.Now()
	err := check(probeCtx)
	latencyMS := float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		return ServiceCheck{
			Name:      name,
			Status:    StatusDown,
			LatencyMS: latencyMS,
			Error:     err.Error(),
			CheckedAt: now,
		}
	}
	return ServiceCheck{
		Name:      name,
		Status:    StatusOK,
		LatencyMS: latencyMS,
		CheckedAt: now,
	}
}

func extractMeta(payload map[string]any) map[string]any {
	keys := []string{"uptime_sec", "goroutines", "alloc_mb", "sys_mb", "num_gc", "status", "extra", "settings_loaded_at", "activeSessions", "capacity", "telegram", "database", "eventBus"}
	meta := make(map[string]any)
	for _, k := range keys {
		if v, ok := payload[k]; ok {
			meta[k] = v
		}
	}
	if extra, ok := payload["extra"].(map[string]any); ok {
		if loaded, exists := extra["settings_loaded_at"]; exists {
			meta["settings_loaded_at"] = loaded
		}
	}
	return meta
}

func computeOverall(checks []ServiceCheck) string {
	hasOK := false
	hasDegraded := false
	hasDown := false
	for _, c := range checks {
		switch c.Status {
		case StatusOK:
			hasOK = true
		case StatusDegraded:
			hasDegraded = true
		case StatusDown:
			hasDown = true
		}
	}
	switch {
	case !hasOK && hasDown:
		return StatusDown
	case hasDown || hasDegraded:
		return StatusDegraded
	case hasOK:
		return StatusOK
	default:
		return StatusUnconfigured
	}
}
