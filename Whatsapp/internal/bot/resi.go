package bot

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types/events"
)

const (
	resiCacheTTL      = 5 * time.Minute
	resiCacheMaxItems = 200
	resiHTTPTimeout   = 15 * time.Second
	resiMaxHistory    = 8
)

var courierAliases = map[string]string{
	"jne":            "jne",
	"jnt":            "jnt",
	"j&t":            "jnt",
	"jntexpress":     "jnt",
	"sicepat":        "sicepat",
	"anteraja":       "anteraja",
	"pos":            "pos",
	"posindonesia":   "pos",
	"tiki":           "tiki",
	"wahana":         "wahana",
	"ninja":          "ninja",
	"ninjaxpress":    "ninja",
	"lion":           "lion",
	"lionparcel":     "lion",
	"spx":            "spx",
	"shopee":         "spx",
	"shopeeexpress":  "spx",
	"ide":            "ide",
	"idexpress":      "ide",
	"sap":            "sap",
	"rex":            "rex",
	"rpx":            "rpx",
	"lex":            "lex",
	"lazada":         "lex",
	"jx":             "jx",
	"jdl":            "jx",
	"indah":          "indah",
	"indahcargo":     "indah",
	"first":          "first",
	"firstlogistics": "first",
	"pcp":            "pcp",
	"jet":            "jet",
	"jetexpress":     "jet",
	"dakota":         "dakota",
	"sentral":        "sentral",
}

type resiCacheEntry struct {
	formatted string
	expiresAt time.Time
}

type resiTrackCache struct {
	mu    sync.Mutex
	items map[string]resiCacheEntry
}

func (c *resiTrackCache) get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.items[key]
	if !ok {
		return "", false
	}
	if time.Now().After(entry.expiresAt) {
		delete(c.items, key)
		return "", false
	}
	return entry.formatted, true
}

func (c *resiTrackCache) set(key, value string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = make(map[string]resiCacheEntry)
	}
	now := time.Now()
	for k, v := range c.items {
		if now.After(v.expiresAt) {
			delete(c.items, k)
		}
	}
	if len(c.items) >= resiCacheMaxItems {
		for k := range c.items {
			delete(c.items, k)
			if len(c.items) < resiCacheMaxItems {
				break
			}
		}
	}
	c.items[key] = resiCacheEntry{
		formatted: value,
		expiresAt: now.Add(resiCacheTTL),
	}
}

type binderByteResponse struct {
	Status  int    `json:"status"`
	Message string `json:"message"`
	Data    struct {
		Summary struct {
			AWB     string `json:"awb"`
			Courier string `json:"courier"`
			Service string `json:"service"`
			Status  string `json:"status"`
			Date    string `json:"date"`
			Desc    string `json:"desc"`
		} `json:"summary"`
		Detail struct {
			Origin      string `json:"origin"`
			Destination string `json:"destination"`
			Shipper     string `json:"shipper"`
			Receiver    string `json:"receiver"`
		} `json:"detail"`
		History []struct {
			Date     string `json:"date"`
			Desc     string `json:"desc"`
			Location string `json:"location"`
		} `json:"history"`
	} `json:"data"`
}

func (s *Service) handleResi(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	trimmed := strings.TrimSpace(arg)
	if strings.EqualFold(trimmed, "list") || strings.EqualFold(trimmed, "kurir") {
		msg := applyPrefix(supportedCouriersText(), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	fields := strings.Fields(trimmed)
	if len(fields) < 2 {
		msg := applyPrefix("Format: .resi <kurir> <no_resi>\nContoh: .resi jne 1234567890\nKetik .kurir untuk melihat daftar ekspedisi.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	if strings.TrimSpace(s.cfg.ResiAPIKey) == "" {
		msg := applyPrefix("Fitur .resi belum aktif. Admin perlu mengisi environment variable RESI_API_KEY.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	courier := normalizeCourier(fields[0])
	awb := strings.TrimSpace(fields[1])

	cacheKey := courier + "|" + strings.ToUpper(awb)
	if cached, ok := s.resiCache.get(cacheKey); ok {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(cached, s.cfg.ReplyPrefix), qctx))
		return
	}

	reqCtx, cancel := context.WithTimeout(ctx, resiHTTPTimeout)
	defer cancel()

	formatted, err := trackResi(reqCtx, nil, s.cfg.ResiBaseURL, s.cfg.ResiAPIKey, courier, awb)
	if err != nil {
		s.log.Warnf("Track resi failed (%s %s): %v", courier, awb, err)
		msg := applyPrefix("Gagal melacak resi: "+err.Error(), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.resiCache.set(cacheKey, formatted)
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(formatted, s.cfg.ReplyPrefix), qctx)); err != nil {
		s.log.Errorf("Failed to send resi reply: %v", err)
		return
	}
	s.log.Infof("Sent resi tracking to %s (%s)", evt.Info.Chat.String(), courier)
}

func (s *Service) handleCourierList(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	msg := applyPrefix(supportedCouriersText(), s.cfg.ReplyPrefix)
	_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
}

func normalizeCourier(raw string) string {
	cleaned := strings.ToLower(strings.TrimSpace(raw))
	cleaned = strings.ReplaceAll(cleaned, "-", "")
	cleaned = strings.ReplaceAll(cleaned, "_", "")
	if mapped, ok := courierAliases[cleaned]; ok {
		return mapped
	}
	return cleaned
}

func supportedCouriersText() string {
	return "Daftar Ekspedisi (.resi <kurir> <no_resi>):\n" +
		"- jne (JNE)\n" +
		"- jnt / j&t (J&T Express)\n" +
		"- spx / shopee (Shopee Express)\n" +
		"- sicepat (SiCepat)\n" +
		"- anteraja (Anteraja)\n" +
		"- pos (Pos Indonesia)\n" +
		"- tiki (TIKI)\n" +
		"- wahana (Wahana)\n" +
		"- ninja (Ninja Xpress)\n" +
		"- lion (Lion Parcel)\n" +
		"- ide / idexpress (ID Express)\n" +
		"- sap (SAP Express)\n" +
		"- rex / rpx / lex / jx / indah / first / pcp / jet / dakota / sentral"
}

func trackResi(ctx context.Context, client *http.Client, baseURL, apiKey, courier, awb string) (string, error) {
	if client == nil {
		client = &http.Client{Timeout: resiHTTPTimeout}
	}
	if strings.TrimSpace(baseURL) == "" {
		baseURL = "https://api.binderbyte.com/v1/track"
	}

	u, err := url.Parse(baseURL)
	if err != nil {
		return "", fmt.Errorf("URL API resi tidak valid")
	}
	q := u.Query()
	q.Set("api_key", apiKey)
	q.Set("courier", courier)
	q.Set("awb", awb)
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "", fmt.Errorf("gagal membuat request")
	}

	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("tidak dapat terhubung ke layanan tracking")
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return "", fmt.Errorf("gagal membaca respons tracking")
	}

	var parsed binderByteResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("respons tracking tidak valid")
	}
	if resp.StatusCode >= 400 || parsed.Status != 200 {
		msg := strings.TrimSpace(parsed.Message)
		if msg == "" {
			msg = "resi tidak ditemukan atau kurir salah"
		}
		return "", fmt.Errorf("%s", msg)
	}

	return formatResiResult(parsed), nil
}

func formatResiResult(res binderByteResponse) string {
	s := res.Data.Summary
	d := res.Data.Detail

	var b strings.Builder
	b.WriteString("Status Paket:\n")
	if s.Courier != "" {
		fmt.Fprintf(&b, "- Kurir: %s", s.Courier)
		if s.Service != "" {
			fmt.Fprintf(&b, " (%s)", s.Service)
		}
		b.WriteByte('\n')
	}
	if s.AWB != "" {
		fmt.Fprintf(&b, "- Resi: %s\n", s.AWB)
	}
	if s.Status != "" {
		fmt.Fprintf(&b, "- Status: %s\n", s.Status)
	}
	if s.Date != "" {
		fmt.Fprintf(&b, "- Update: %s\n", s.Date)
	}
	if d.Origin != "" || d.Destination != "" {
		fmt.Fprintf(&b, "- Rute: %s -> %s\n", fallbackDash(d.Origin), fallbackDash(d.Destination))
	}
	if d.Receiver != "" {
		fmt.Fprintf(&b, "- Penerima: %s\n", d.Receiver)
	}

	if len(res.Data.History) > 0 {
		b.WriteString("\nRiwayat Terbaru:\n")
		limit := len(res.Data.History)
		if limit > resiMaxHistory {
			limit = resiMaxHistory
		}
		for i := 0; i < limit; i++ {
			h := res.Data.History[i]
			loc := ""
			if h.Location != "" {
				loc = " [" + h.Location + "]"
			}
			fmt.Fprintf(&b, "- %s: %s%s\n", h.Date, h.Desc, loc)
		}
	}

	return strings.TrimSpace(b.String())
}

func fallbackDash(v string) string {
	if strings.TrimSpace(v) == "" {
		return "-"
	}
	return v
}
