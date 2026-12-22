package bot

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	defaultMaxDownloadWorkers = 2
	defaultDownloadRateMax    = 5
	defaultDownloadRateWindow = 5 * time.Minute
	downloadRateMaxTracked    = 2000

	// WhatsApp upload limits and server memory caps.
	maxWAImageBytes       int64 = 5 << 20  // 5 MB
	maxWAAudioBytes       int64 = 16 << 20 // 16 MB
	maxWAVideoInlineBytes int64 = 16 << 20 // 16 MB inline VideoMessage
	maxWADocumentBytes    int64 = 50 << 20 // 50 MB DocumentMessage cap (also prevents server OOM)
)

type downloadMediaKind string

const (
	mediaKindImage    downloadMediaKind = "image"
	mediaKindVideo    downloadMediaKind = "video"
	mediaKindAudio    downloadMediaKind = "audio"
	mediaKindDocument downloadMediaKind = "document"
)

var (
	errDownloadBusy        = errors.New("unduhan lain milik kamu masih diproses")
	errDownloadQueueFull   = errors.New("antrean downloader sedang penuh")
	errDownloadRateLimited = errors.New("batas unduhan sementara tercapai")
)

// downloadGuard isolates downloader jobs from light commands by enforcing:
// 1) a bounded instance-wide concurrency semaphore,
// 2) a single active download job per sender JID,
// 3) a sliding-window per-sender rate limit across all downloader commands.
type downloadGuard struct {
	sem        chan struct{}
	global     chan struct{}
	rateMax    int
	rateWindow time.Duration

	mu            sync.Mutex
	activeSenders map[string]bool
	rateHits      map[string][]time.Time
	nextCleanup   time.Time
}

func newDownloadGuard(maxWorkers, rateMax int, rateWindow time.Duration) *downloadGuard {
	if maxWorkers <= 0 {
		maxWorkers = defaultMaxDownloadWorkers
	}
	if rateMax <= 0 {
		rateMax = defaultDownloadRateMax
	}
	if rateWindow <= 0 {
		rateWindow = defaultDownloadRateWindow
	}
	return &downloadGuard{
		sem:           make(chan struct{}, maxWorkers),
		rateMax:       rateMax,
		rateWindow:    rateWindow,
		activeSenders: make(map[string]bool),
		rateHits:      make(map[string][]time.Time),
	}
}

func (s *Service) getDownloadGuard() *downloadGuard {
	s.downloadGuardMu.Lock()
	defer s.downloadGuardMu.Unlock()
	if s.downloadGuard == nil {
		s.downloadGuard = newDownloadGuard(defaultMaxDownloadWorkers, defaultDownloadRateMax, defaultDownloadRateWindow)
		if s.work != nil {
			s.downloadGuard.global = s.work.downloads
		}
	}
	return s.downloadGuard
}

// acquire reserves both the sender slot (rate + single-flight) and a worker semaphore slot.
// The returned release func must always be called once.
func (g *downloadGuard) acquire(ctx context.Context, senderJID string, now time.Time) (func(), time.Duration, error) {
	key := strings.TrimSpace(senderJID)
	if key == "" {
		key = "anonymous"
	}

	g.mu.Lock()
	if g.activeSenders[key] {
		g.mu.Unlock()
		return nil, 0, errDownloadBusy
	}

	cutoff := now.Add(-g.rateWindow)
	hits := pruneTimestamps(g.rateHits[key], cutoff)
	if len(hits) >= g.rateMax {
		g.rateHits[key] = hits
		wait := hits[0].Add(g.rateWindow).Sub(now)
		if wait < time.Second {
			wait = time.Second
		}
		g.mu.Unlock()
		return nil, wait, errDownloadRateLimited
	}

	// Keep tracked sender map bounded to prevent unbounded memory growth.
	if len(g.rateHits) >= downloadRateMaxTracked && !now.Before(g.nextCleanup) {
		g.nextCleanup = now.Add(g.rateWindow / 2)
		for k, v := range g.rateHits {
			kept := pruneTimestamps(v, cutoff)
			if len(kept) == 0 {
				delete(g.rateHits, k)
			} else {
				g.rateHits[k] = kept
			}
		}
	}

	g.activeSenders[key] = true
	g.mu.Unlock()

	if takeSlot(ctx, g.sem) {
		if g.global != nil && !takeSlot(ctx, g.global) {
			<-g.sem
			g.mu.Lock()
			delete(g.activeSenders, key)
			g.mu.Unlock()
			return nil, 0, fmt.Errorf("%w: %v", errDownloadQueueFull, ctx.Err())
		}
		g.mu.Lock()
		g.rateHits[key] = append(pruneTimestamps(g.rateHits[key], now.Add(-g.rateWindow)), now)
		g.mu.Unlock()

		var once sync.Once
		release := func() {
			once.Do(func() {
				g.mu.Lock()
				delete(g.activeSenders, key)
				g.mu.Unlock()
				select {
				case <-g.sem:
				default:
				}
				if g.global != nil {
					<-g.global
				}
			})
		}
		return release, 0, nil
	}
	g.mu.Lock()
	delete(g.activeSenders, key)
	g.mu.Unlock()
	return nil, 0, fmt.Errorf("%w: %v", errDownloadQueueFull, ctx.Err())
}

func pruneTimestamps(list []time.Time, cutoff time.Time) []time.Time {
	if len(list) == 0 {
		return nil
	}
	kept := list[:0]
	for _, ts := range list {
		if !ts.Before(cutoff) {
			kept = append(kept, ts)
		}
	}
	if len(kept) == 0 {
		return nil
	}
	return kept
}

// classifyDownloadSize verifies WhatsApp upload limits and signals whether oversized video
// should be sent as a DocumentMessage instead of inline VideoMessage.
func classifyDownloadSize(size int64, kind downloadMediaKind) (asDocument bool, err error) {
	if size <= 0 {
		return false, errors.New("file hasil unduhan kosong")
	}
	switch kind {
	case mediaKindImage:
		if size > maxWAImageBytes {
			return false, fmt.Errorf("ukuran gambar (%s) melebihi batas maksimal %d MB WhatsApp", formatBytesMB(size), maxWAImageBytes>>20)
		}
		return false, nil
	case mediaKindAudio:
		if size > maxWAAudioBytes {
			return false, fmt.Errorf("ukuran audio (%s) melebihi batas maksimal %d MB WhatsApp", formatBytesMB(size), maxWAAudioBytes>>20)
		}
		return false, nil
	case mediaKindVideo:
		if size > maxWADocumentBytes {
			return false, fmt.Errorf("ukuran video (%s) melebihi batas maksimal %d MB", formatBytesMB(size), maxWADocumentBytes>>20)
		}
		if size > maxWAVideoInlineBytes {
			return true, nil
		}
		return false, nil
	case mediaKindDocument:
		if size > maxWADocumentBytes {
			return false, fmt.Errorf("ukuran dokumen (%s) melebihi batas maksimal %d MB", formatBytesMB(size), maxWADocumentBytes>>20)
		}
		return true, nil
	default:
		if size > maxWADocumentBytes {
			return false, fmt.Errorf("ukuran file (%s) melebihi batas maksimal %d MB", formatBytesMB(size), maxWADocumentBytes>>20)
		}
		return true, nil
	}
}

func formatBytesMB(size int64) string {
	return fmt.Sprintf("%.1f MB", float64(size)/(1024*1024))
}

// extractAllowedURL finds the first HTTP(S) URL token in rawArg and validates it against allowedHosts.
func extractAllowedURL(rawArg string, allowedHosts []string) (*url.URL, error) {
	fields := strings.Fields(strings.TrimSpace(rawArg))
	for _, token := range fields {
		candidate := strings.Trim(token, "<>\"'()[]{}")
		if !strings.HasPrefix(strings.ToLower(candidate), "http://") && !strings.HasPrefix(strings.ToLower(candidate), "https://") {
			continue
		}
		parsed, err := url.Parse(candidate)
		if err != nil || parsed.Host == "" {
			return nil, errors.New("URL tidak valid")
		}
		if parsed.User != nil {
			return nil, errors.New("URL tidak boleh mengandung kredensial")
		}
		host := strings.ToLower(parsed.Hostname())
		if host == "" || host == "localhost" || net.ParseIP(host) != nil {
			return nil, errors.New("host URL tidak diizinkan")
		}
		if !isAllowedHost(host, allowedHosts) {
			return nil, fmt.Errorf("domain `%s` tidak didukung untuk perintah ini", host)
		}
		return parsed, nil
	}
	return nil, errors.New("tautan tidak ditemukan")
}

func isAllowedHost(host string, allowedHosts []string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	for _, allowed := range allowedHosts {
		a := strings.ToLower(strings.TrimSpace(allowed))
		if a == "" {
			continue
		}
		if h == a || strings.HasSuffix(h, "."+a) {
			return true
		}
	}
	return false
}

func isBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	return ip.IsLoopback() ||
		ip.IsPrivate() ||
		ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() ||
		ip.IsUnspecified()
}

var safeDownloadTransport = buildSafeDownloadTransport()

func buildSafeDownloadTransport() *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	return &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
			if err != nil {
				return nil, err
			}
			for _, ipAddr := range ips {
				if isBlockedIP(ipAddr.IP) {
					return nil, fmt.Errorf("koneksi ke alamat internal (%s) ditolak", ipAddr.IP.String())
				}
			}
			for _, ipAddr := range ips {
				conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipAddr.IP.String(), port))
				if dialErr == nil {
					return conn, nil
				}
				err = dialErr
			}
			if err != nil {
				return nil, err
			}
			return nil, errors.New("gagal terhubung ke host tujuan")
		},
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   4,
		ForceAttemptHTTP2:     true,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ResponseHeaderTimeout: 20 * time.Second,
	}
}

// newSafeDownloadHTTPClient shares validated, reusable connections while keeping request-specific timeouts.
func newSafeDownloadHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout:   timeout,
		Transport: safeDownloadTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 {
				return errors.New("terlalu banyak pengalihan URL")
			}
			scheme := strings.ToLower(req.URL.Scheme)
			if scheme != "http" && scheme != "https" {
				return errors.New("skema redirect tidak diizinkan")
			}
			host := strings.ToLower(req.URL.Hostname())
			if host == "" || host == "localhost" {
				return errors.New("tujuan redirect tidak diizinkan")
			}
			if ip := net.ParseIP(host); ip != nil && isBlockedIP(ip) {
				return errors.New("tujuan redirect ke IP internal ditolak")
			}
			return nil
		},
	}
}

func readBoundedBody(r io.Reader, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		return nil, errors.New("batas ukuran baca tidak valid")
	}
	limited := io.LimitReader(r, maxBytes+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("ukuran file melebihi batas maksimal %d MB", maxBytes>>20)
	}
	if len(data) == 0 {
		return nil, errors.New("respons file kosong")
	}
	return data, nil
}
