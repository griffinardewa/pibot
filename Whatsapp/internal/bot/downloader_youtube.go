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
	defaultYouTubeOEmbedURL = "https://www.youtube.com/oembed"
	maxYouTubeDurationSec   = 600 // 10 minutes cap to protect RAM, bandwidth, and WhatsApp limits
)

var youtubeAllowedHosts = []string{
	"youtube.com",
	"youtu.be",
}

type youtubeOEmbedResponse struct {
	Title      string `json:"title"`
	AuthorName string `json:"author_name"`
}

func (s *Service) handleYouTubeDownload(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	cmd, _ := parseCommand(extractText(evt.Message))
	audioOnly := strings.Contains(cmd, "mp3") || hasAudioModeFlag(arg)

	parsedURL, err := extractAllowedURL(arg, youtubeAllowedHosts)
	if err != nil {
		msg := applyPrefix("Format: .yt <link YouTube> atau .yt mp3 <link YouTube>\nContoh: .yt https://youtu.be/dQw4w9WgXcQ", s.cfg.ReplyPrefix)
		if strings.TrimSpace(arg) != "" && strings.Contains(strings.ToLower(arg), "http") {
			msg = applyPrefix("Tautan tidak valid untuk .yt: "+err.Error(), s.cfg.ReplyPrefix)
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.executeDownload(ctx, evt, "youtube", func(dlCtx context.Context) ([]downloadedArtifact, error) {
		client := newSafeDownloadHTTPClient(8 * time.Second)
		return downloadYouTubeMedia(dlCtx, client, defaultYouTubeOEmbedURL, parsedURL, audioOnly, runYtDlpDownload)
	})
}

func downloadYouTubeMedia(
	ctx context.Context,
	client *http.Client,
	oembedBaseURL string,
	targetURL *url.URL,
	audioOnly bool,
	runner func(context.Context, string, ytDlpOptions) ([]downloadedArtifact, error),
) ([]downloadedArtifact, error) {
	if targetURL == nil {
		return nil, errors.New("tautan YouTube tidak valid")
	}

	caption := fetchYouTubeOEmbedCaption(ctx, client, oembedBaseURL, targetURL.String())

	filter := fmt.Sprintf("duration <= %d & !is_live", maxYouTubeDurationSec)
	opts := ytDlpOptions{
		Format:    "bestvideo[ext=mp4][vcodec^=avc1][height<=720][filesize<=12M]+bestaudio[ext=m4a][filesize<=4M]/best[ext=mp4][filesize<=16M]/bestvideo[ext=mp4][height<=480][filesize<=40M]+bestaudio[ext=m4a][filesize<=10M]/best[ext=mp4][height<=720]/best",
		MaxSizeMB: int(maxWADocumentBytes >> 20),
		ExtraArgs: []string{"--match-filter", filter},
	}
	if audioOnly {
		opts = ytDlpOptions{
			ExtractAudio: true,
			AudioFormat:  "mp3",
			MaxSizeMB:    int(maxWAAudioBytes >> 20),
			ExtraArgs:    []string{"--match-filter", filter},
		}
	}

	artifacts, err := runner(ctx, targetURL.String(), opts)
	if err != nil {
		return nil, err
	}
	if len(artifacts) > 0 && artifacts[0].Caption == "" {
		artifacts[0].Caption = caption
	}
	return artifacts, nil
}

func fetchYouTubeOEmbedCaption(ctx context.Context, client *http.Client, oembedBaseURL, videoURL string) string {
	if client == nil || strings.TrimSpace(oembedBaseURL) == "" {
		return "YouTube Downloader"
	}
	u, err := url.Parse(oembedBaseURL)
	if err != nil {
		return "YouTube Downloader"
	}
	q := u.Query()
	q.Set("url", videoURL)
	q.Set("format", "json")
	u.RawQuery = q.Encode()

	metaCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(metaCtx, http.MethodGet, u.String(), nil)
	if err != nil {
		return "YouTube Downloader"
	}
	req.Header.Set("User-Agent", downloadHTTPUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return "YouTube Downloader"
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "YouTube Downloader"
	}

	raw, err := readBoundedBody(resp.Body, 256<<10)
	if err != nil {
		return "YouTube Downloader"
	}
	var meta youtubeOEmbedResponse
	if err := json.Unmarshal(raw, &meta); err != nil {
		return "YouTube Downloader"
	}
	title := strings.TrimSpace(meta.Title)
	author := strings.TrimSpace(meta.AuthorName)
	switch {
	case title != "" && author != "":
		return title + "\nChannel: " + author
	case title != "":
		return title
	default:
		return "YouTube Downloader"
	}
}
