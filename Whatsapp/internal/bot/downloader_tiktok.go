package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types/events"
)

const (
	defaultTikWMBaseURL = "https://www.tikwm.com/api/"
	maxTikTokPhotos     = 8
)

var tiktokAllowedHosts = []string{
	"tiktok.com",
}

type tikWMResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data struct {
		ID     string   `json:"id"`
		Title  string   `json:"title"`
		Play   string   `json:"play"`
		HDPlay string   `json:"hdplay"`
		Music  string   `json:"music"`
		Images []string `json:"images"`
		Author struct {
			UniqueID string `json:"unique_id"`
			Nickname string `json:"nickname"`
		} `json:"author"`
	} `json:"data"`
}

func (s *Service) handleTikTokDownload(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	cmd, _ := parseCommand(extractText(evt.Message))
	audioOnly := strings.Contains(cmd, "mp3") || hasAudioModeFlag(arg)
	parsedURL, err := extractAllowedURL(arg, tiktokAllowedHosts)
	if err != nil {
		msg := applyPrefix("Format: .tt <link TikTok> atau .tt mp3 <link TikTok>\nContoh: .tt https://vt.tiktok.com/xxxxx/", s.cfg.ReplyPrefix)
		if strings.TrimSpace(arg) != "" && strings.Contains(strings.ToLower(arg), "http") {
			msg = applyPrefix("Tautan tidak valid untuk .tt: "+err.Error(), s.cfg.ReplyPrefix)
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.executeDownload(ctx, evt, "tiktok", func(dlCtx context.Context) ([]downloadedArtifact, error) {
		client := newSafeDownloadHTTPClient(35 * time.Second)
		return downloadTikTokMedia(dlCtx, client, defaultTikWMBaseURL, parsedURL, audioOnly, true)
	})
}

func hasAudioModeFlag(raw string) bool {
	for _, tok := range strings.Fields(strings.ToLower(strings.TrimSpace(raw))) {
		switch tok {
		case "mp3", "audio", "-a", "--audio":
			return true
		}
	}
	return false
}

func downloadTikTokMedia(
	ctx context.Context,
	client *http.Client,
	tikWMBaseURL string,
	targetURL *url.URL,
	audioOnly bool,
	allowYtDlpFallback bool,
) ([]downloadedArtifact, error) {
	if targetURL == nil {
		return nil, errors.New("tautan TikTok tidak valid")
	}

	if strings.TrimSpace(tikWMBaseURL) != "" {
		artifacts, err := fetchTikWMMedia(ctx, client, tikWMBaseURL, targetURL.String(), audioOnly)
		if err == nil && len(artifacts) > 0 {
			return artifacts, nil
		}
		if !allowYtDlpFallback {
			if err != nil {
				return nil, err
			}
			return nil, errors.New("media TikTok tidak ditemukan")
		}
	} else if !allowYtDlpFallback {
		return nil, errors.New("layanan TikTok tidak tersedia")
	}

	opts := ytDlpOptions{
		Format:    "best[ext=mp4][filesize<=16M]/best[ext=mp4]/best",
		MaxSizeMB: int(maxWADocumentBytes >> 20),
	}
	if audioOnly {
		opts = ytDlpOptions{
			ExtractAudio: true,
			AudioFormat:  "mp3",
			MaxSizeMB:    int(maxWAAudioBytes >> 20),
		}
	}
	artifacts, err := runYtDlpDownload(ctx, targetURL.String(), opts)
	if err != nil {
		return nil, err
	}
	if len(artifacts) > 0 && artifacts[0].Caption == "" {
		artifacts[0].Caption = "TikTok Downloader"
	}
	return artifacts, nil
}

func fetchTikWMMedia(ctx context.Context, client *http.Client, baseURL, targetURL string, audioOnly bool) ([]downloadedArtifact, error) {
	u, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	q := u.Query()
	q.Set("url", targetURL)
	q.Set("hd", "1")
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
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
		return nil, fmt.Errorf("server TikTok merespons HTTP %d", resp.StatusCode)
	}

	raw, err := readBoundedBody(resp.Body, 2<<20)
	if err != nil {
		return nil, err
	}

	var payload tikWMResponse
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, fmt.Errorf("respons TikTok tidak valid: %w", err)
	}
	if payload.Code != 0 {
		msg := strings.TrimSpace(payload.Msg)
		if msg == "" {
			msg = "postingan tidak ditemukan"
		}
		return nil, fmt.Errorf("gagal mengambil TikTok: %s", msg)
	}

	caption := buildTikTokCaption(payload.Data.Author.UniqueID, payload.Data.Title)
	id := strings.TrimSpace(payload.Data.ID)
	if id == "" {
		id = "media"
	}

	if audioOnly {
		musicURL := strings.TrimSpace(payload.Data.Music)
		if musicURL == "" {
			return nil, errors.New("audio TikTok tidak tersedia")
		}
		art, dlErr := fetchHTTPMedia(ctx, client, musicURL, mediaKindAudio, fmt.Sprintf("tt-%s.mp3", id), caption)
		if dlErr != nil {
			return nil, dlErr
		}
		return []downloadedArtifact{art}, nil
	}

	if len(payload.Data.Images) > 0 {
		limit := min(len(payload.Data.Images), maxTikTokPhotos)
		out := make([]downloadedArtifact, 0, limit)
		for i := range limit {
			imgURL := strings.TrimSpace(payload.Data.Images[i])
			if imgURL == "" {
				continue
			}
			art, dlErr := fetchHTTPMedia(ctx, client, imgURL, mediaKindImage, fmt.Sprintf("tt-%s-%d.jpg", id, i+1), caption)
			if dlErr != nil {
				return nil, dlErr
			}
			out = append(out, art)
		}
		if len(out) == 0 {
			return nil, errors.New("slide foto TikTok kosong")
		}
		return out, nil
	}

	videoURL := pickBestTikTokVideoURL(ctx, client, payload.Data.HDPlay, payload.Data.Play)
	if videoURL == "" {
		return nil, errors.New("tautan video TikTok tidak ditemukan")
	}
	art, dlErr := fetchHTTPMedia(ctx, client, videoURL, mediaKindVideo, fmt.Sprintf("tt-%s.mp4", id), caption)
	if dlErr != nil {
		return nil, dlErr
	}
	return []downloadedArtifact{art}, nil
}

func pickBestTikTokVideoURL(ctx context.Context, client *http.Client, hdURL, sdURL string) string {
	hd := strings.TrimSpace(hdURL)
	sd := strings.TrimSpace(sdURL)
	if hd != "" {
		size := probeHTTPContentLength(ctx, client, hd)
		if size > 0 && size <= maxWAVideoInlineBytes {
			return hd
		}
		if sd == "" && (size <= 0 || size <= maxWADocumentBytes) {
			return hd
		}
	}
	if sd != "" {
		return sd
	}
	return hd
}

func buildTikTokCaption(uniqueID, title string) string {
	var parts []string
	if u := strings.TrimSpace(uniqueID); u != "" {
		parts = append(parts, "@"+strings.TrimPrefix(u, "@"))
	}
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle != "" {
		runes := []rune(cleanTitle)
		if len(runes) > 160 {
			cleanTitle = strings.TrimSpace(string(runes[:160])) + "..."
		}
		parts = append(parts, cleanTitle)
	}
	if len(parts) == 0 {
		return "TikTok Downloader"
	}
	return strings.Join(parts, "\n")
}
