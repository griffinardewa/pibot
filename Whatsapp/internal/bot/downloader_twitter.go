package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types/events"
)

const (
	defaultFxTwitterBaseURL = "https://api.fxtwitter.com"
	maxTwitterPhotos        = 4
)

var (
	twitterAllowedHosts = []string{
		"x.com",
		"twitter.com",
		"mobile.twitter.com",
		"vxtwitter.com",
		"fxtwitter.com",
		"t.co",
	}
	twitterStatusPattern = regexp.MustCompile(`^/([^/]+)/status/(\d+)`)
)

type fxTwitterResponse struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Tweet   struct {
		Text   string `json:"text"`
		Author struct {
			Name       string `json:"name"`
			ScreenName string `json:"screen_name"`
		} `json:"author"`
		Media struct {
			All    []fxTwitterMediaItem `json:"all"`
			Photos []fxTwitterMediaItem `json:"photos"`
			Videos []fxTwitterMediaItem `json:"videos"`
		} `json:"media"`
	} `json:"tweet"`
}

type fxTwitterMediaItem struct {
	Type     string             `json:"type"`
	URL      string             `json:"url"`
	Format   string             `json:"format"`
	Variants []fxTwitterVariant `json:"variants"`
}

type fxTwitterVariant struct {
	Bitrate     int    `json:"bitrate"`
	ContentType string `json:"content_type"`
	URL         string `json:"url"`
}

func (s *Service) handleTwitterDownload(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	parsedURL, err := extractAllowedURL(arg, twitterAllowedHosts)
	if err != nil {
		msg := applyPrefix("Format: .x <link X/Twitter>\nContoh: .x https://x.com/user/status/123456789", s.cfg.ReplyPrefix)
		if strings.TrimSpace(arg) != "" && strings.Contains(strings.ToLower(arg), "http") {
			msg = applyPrefix("Tautan tidak valid untuk .x: "+err.Error(), s.cfg.ReplyPrefix)
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.executeDownload(ctx, evt, "twitter", func(dlCtx context.Context) ([]downloadedArtifact, error) {
		client := newSafeDownloadHTTPClient(30 * time.Second)
		return downloadTwitterMedia(dlCtx, client, defaultFxTwitterBaseURL, parsedURL, true)
	})
}

func parseTwitterStatusPath(u *url.URL) (user, statusID string, ok bool) {
	if u == nil {
		return "", "", false
	}
	m := twitterStatusPattern.FindStringSubmatch(u.Path)
	if len(m) != 3 {
		return "", "", false
	}
	return m[1], m[2], true
}

func downloadTwitterMedia(
	ctx context.Context,
	client *http.Client,
	fxBaseURL string,
	targetURL *url.URL,
	allowYtDlpFallback bool,
) ([]downloadedArtifact, error) {
	if user, statusID, ok := parseTwitterStatusPath(targetURL); ok {
		artifacts, err := fetchFxTwitterMedia(ctx, client, fxBaseURL, user, statusID)
		if err == nil && len(artifacts) > 0 {
			return artifacts, nil
		}
		if !allowYtDlpFallback {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("media tidak ditemukan pada postingan X")
		}
	} else if !allowYtDlpFallback {
		return nil, errors.New("tautan status X/Twitter tidak valid")
	}

	// Fallback to yt-dlp for t.co shortlinks or when FxTwitter is unavailable.
	artifacts, err := runYtDlpDownload(ctx, targetURL.String(), ytDlpOptions{
		Format:    "best[ext=mp4][filesize<=16M]/best[ext=mp4]/best",
		MaxSizeMB: int(maxWADocumentBytes >> 20),
	})
	if err != nil {
		return nil, err
	}
	if len(artifacts) > 0 && artifacts[0].Caption == "" {
		artifacts[0].Caption = "X / Twitter Downloader"
	}
	return artifacts, nil
}

func fetchFxTwitterMedia(ctx context.Context, client *http.Client, fxBaseURL, user, statusID string) ([]downloadedArtifact, error) {
	apiURL := fmt.Sprintf("%s/%s/status/%s", strings.TrimRight(fxBaseURL, "/"), url.PathEscape(user), url.PathEscape(statusID))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", downloadHTTPUserAgent)
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("status API X HTTP %d", resp.StatusCode)
	}

	raw, err := readBoundedBody(resp.Body, 2<<20)
	if err != nil {
		return nil, err
	}

	var payload fxTwitterResponse
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("respons API X tidak valid: %w", err)
	}
	if payload.Code != 200 && payload.Code != 0 {
		return nil, fmt.Errorf("postingan X tidak tersedia (%s)", payload.Message)
	}

	items := payload.Tweet.Media.All
	if len(items) == 0 {
		items = append(items, payload.Tweet.Media.Videos...)
		items = append(items, payload.Tweet.Media.Photos...)
	}
	if len(items) == 0 {
		return nil, errors.New("postingan X tidak memiliki foto atau video")
	}

	caption := buildTwitterCaption(payload.Tweet.Author.ScreenName, payload.Tweet.Text)
	var out []downloadedArtifact
	photoCount := 0

	for _, item := range items {
		mediaType := strings.ToLower(strings.TrimSpace(item.Type))
		switch mediaType {
		case "video", "gif":
			videoURL := pickBestTwitterVideoURL(ctx, client, item)
			if videoURL == "" {
				continue
			}
			art, dlErr := fetchHTTPMedia(ctx, client, videoURL, mediaKindVideo, fmt.Sprintf("x-%s.mp4", statusID), caption)
			if dlErr != nil {
				return nil, dlErr
			}
			out = append(out, art)
		case "photo", "image":
			if photoCount >= maxTwitterPhotos || strings.TrimSpace(item.URL) == "" {
				continue
			}
			art, dlErr := fetchHTTPMedia(ctx, client, item.URL, mediaKindImage, fmt.Sprintf("x-%s-%d.jpg", statusID, photoCount+1), caption)
			if dlErr != nil {
				return nil, dlErr
			}
			out = append(out, art)
			photoCount++
		}
	}

	if len(out) == 0 {
		return nil, errors.New("tidak ada media yang dapat diunduh dari postingan X")
	}
	return out, nil
}

func pickBestTwitterVideoURL(ctx context.Context, client *http.Client, item fxTwitterMediaItem) string {
	type candidate struct {
		url     string
		bitrate int
	}
	var mp4s []candidate
	for _, v := range item.Variants {
		if strings.TrimSpace(v.URL) == "" {
			continue
		}
		if v.ContentType == "" || strings.Contains(strings.ToLower(v.ContentType), "mp4") {
			mp4s = append(mp4s, candidate{url: v.URL, bitrate: v.Bitrate})
		}
	}
	// Sort descending by bitrate (simple selection is tiny here, usually <= 4 variants).
	for i := 0; i < len(mp4s); i++ {
		for j := i + 1; j < len(mp4s); j++ {
			if mp4s[j].bitrate > mp4s[i].bitrate {
				mp4s[i], mp4s[j] = mp4s[j], mp4s[i]
			}
		}
	}

	// Prefer highest-bitrate variant that fits inline video (<= 16 MB).
	var docFallback string
	for _, c := range mp4s {
		size := probeHTTPContentLength(ctx, client, c.url)
		if size > 0 && size <= maxWAVideoInlineBytes {
			return c.url
		}
		if docFallback == "" && (size <= 0 || size <= maxWADocumentBytes) {
			docFallback = c.url
		}
	}
	if docFallback != "" {
		return docFallback
	}
	if len(mp4s) > 0 {
		return mp4s[0].url
	}
	return strings.TrimSpace(item.URL)
}

func probeHTTPContentLength(ctx context.Context, client *http.Client, rawURL string) int64 {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return -1
	}
	req.Header.Set("User-Agent", downloadHTTPUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return -1
	}
	_ = resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return -1
	}
	return resp.ContentLength
}

func buildTwitterCaption(screenName, text string) string {
	var parts []string
	if sn := strings.TrimSpace(screenName); sn != "" {
		parts = append(parts, "@"+sn)
	}
	cleanText := strings.TrimSpace(text)
	if cleanText != "" {
		runes := []rune(cleanText)
		if len(runes) > 160 {
			cleanText = strings.TrimSpace(string(runes[:160])) + "..."
		}
		parts = append(parts, cleanText)
	}
	if len(parts) == 0 {
		return "X / Twitter Downloader"
	}
	return strings.Join(parts, "\n")
}
