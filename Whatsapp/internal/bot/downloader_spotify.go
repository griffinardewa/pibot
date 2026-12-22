package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types/events"
)

const (
	defaultSpotifyOEmbedURL = "https://open.spotify.com/oembed"
)

var (
	spotifyAllowedHosts = []string{
		"open.spotify.com",
		"spotify.link",
		"spotify.com",
	}
	htmlTitlePattern = regexp.MustCompile(`(?is)<title[^>]*>([^<]+)</title>`)
)

type spotifyOEmbedResponse struct {
	Title string `json:"title"`
}

func (s *Service) handleSpotifyDownload(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	parsedURL, err := extractAllowedURL(arg, spotifyAllowedHosts)
	if err != nil {
		msg := applyPrefix("Format: .spoti <link lagu Spotify>\nContoh: .spoti https://open.spotify.com/track/4cOdK2wGLETKBW3PvgPWqT", s.cfg.ReplyPrefix)
		if strings.TrimSpace(arg) != "" && strings.Contains(strings.ToLower(arg), "http") {
			msg = applyPrefix("Tautan tidak valid untuk .spoti: "+err.Error(), s.cfg.ReplyPrefix)
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.executeDownload(ctx, evt, "spotify", func(dlCtx context.Context) ([]downloadedArtifact, error) {
		client := newSafeDownloadHTTPClient(15 * time.Second)
		return downloadSpotifyTrack(dlCtx, client, defaultSpotifyOEmbedURL, parsedURL, runYtDlpDownload)
	})
}

func downloadSpotifyTrack(
	ctx context.Context,
	client *http.Client,
	oembedBaseURL string,
	targetURL *url.URL,
	runner func(context.Context, string, ytDlpOptions) ([]downloadedArtifact, error),
) ([]downloadedArtifact, error) {
	if targetURL == nil {
		return nil, errors.New("tautan Spotify tidak valid")
	}

	resolvedURL := targetURL.String()
	if strings.EqualFold(targetURL.Hostname(), "spotify.link") {
		finalURL, err := resolveRedirectURL(ctx, client, resolvedURL)
		if err != nil {
			return nil, fmt.Errorf("gagal membuka tautan singkat Spotify: %w", err)
		}
		resolvedURL = finalURL
	}

	uResolved, err := url.Parse(resolvedURL)
	if err != nil {
		return nil, errors.New("tautan Spotify tidak valid")
	}
	lowPath := strings.ToLower(uResolved.Path)
	if strings.Contains(lowPath, "/playlist/") || strings.Contains(lowPath, "/album/") || strings.Contains(lowPath, "/artist/") {
		return nil, errors.New("hanya mendukung tautan lagu (track) Spotify, bukan playlist/album")
	}
	if !strings.Contains(lowPath, "/track/") {
		return nil, errors.New("tautan harus berupa lagu (track) Spotify")
	}

	title, artist := resolveSpotifyTrackMetadata(ctx, client, oembedBaseURL, resolvedURL)
	if title == "" {
		return nil, errors.New("gagal membaca informasi lagu dari tautan Spotify")
	}

	searchQuery := title
	displayLabel := title
	if artist != "" {
		searchQuery = artist + " - " + title
		displayLabel = title + " — " + artist
	}

	if runner == nil {
		return nil, errors.New("engine pengunduh audio tidak tersedia")
	}
	filter := fmt.Sprintf("duration <= %d & !is_live", maxYouTubeDurationSec)
	artifacts, err := runner(ctx, "ytsearch1:"+searchQuery+" audio", ytDlpOptions{
		ExtractAudio: true,
		AudioFormat:  "mp3",
		MaxSizeMB:    int(maxWAAudioBytes >> 20),
		ExtraArgs:    []string{"--match-filter", filter},
	})
	if err != nil {
		return nil, err
	}
	if len(artifacts) > 0 {
		artifacts[0].Caption = "Spotify Downloader\n" + displayLabel
		if safeName := sanitizeDownloadFilename(searchQuery, ".mp3"); safeName != "" {
			artifacts[0].FileName = safeName
		}
	}
	return artifacts, nil
}

func resolveRedirectURL(ctx context.Context, client *http.Client, rawURL string) (string, error) {
	if client == nil {
		return "", errors.New("HTTP client tidak tersedia")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", downloadHTTPUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	if resp.Request == nil || resp.Request.URL == nil {
		return rawURL, nil
	}
	return resp.Request.URL.String(), nil
}

func resolveSpotifyTrackMetadata(ctx context.Context, client *http.Client, oembedBaseURL, trackURL string) (title, artist string) {
	if client == nil {
		return "", ""
	}

	if strings.TrimSpace(oembedBaseURL) != "" {
		if u, err := url.Parse(oembedBaseURL); err == nil {
			q := u.Query()
			q.Set("url", trackURL)
			u.RawQuery = q.Encode()
			req, reqErr := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
			if reqErr == nil {
				req.Header.Set("User-Agent", downloadHTTPUserAgent)
				if resp, doErr := client.Do(req); doErr == nil {
					if resp.StatusCode >= 200 && resp.StatusCode < 300 {
						if raw, readErr := readBoundedBody(resp.Body, 256<<10); readErr == nil {
							var oe spotifyOEmbedResponse
							if json.Unmarshal(raw, &oe) == nil {
								title = strings.TrimSpace(oe.Title)
							}
						}
					}
					_ = resp.Body.Close()
				}
			}
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, trackURL, nil)
	if err != nil {
		return title, artist
	}
	req.Header.Set("User-Agent", downloadHTTPUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return title, artist
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return title, artist
	}
	body, err := readBoundedBody(resp.Body, 1<<20)
	if err != nil {
		return title, artist
	}

	htmlStr := string(body)
	metas := parseOpenGraphTags(htmlStr)
	if title == "" {
		title = strings.TrimSpace(metas["og:title"])
	}
	if desc := strings.TrimSpace(metas["og:description"]); desc != "" {
		// Common Spotify format: "Artist · Song · 2024" or "Listen to X on Spotify. Song · Artist · 2024."
		parts := strings.Split(desc, "·")
		if len(parts) >= 2 {
			first := strings.TrimSpace(parts[0])
			second := strings.TrimSpace(parts[1])
			if strings.Contains(strings.ToLower(first), "listen to ") && second != "" {
				artist = second
			} else if first != "" && !strings.EqualFold(first, "Song") {
				artist = first
			}
		}
	}
	if artist == "" {
		if m := htmlTitlePattern.FindStringSubmatch(htmlStr); len(m) == 2 {
			pageTitle := html.UnescapeString(strings.TrimSpace(m[1]))
			if idx := strings.Index(strings.ToLower(pageTitle), " by "); idx >= 0 {
				after := pageTitle[idx+4:]
				if pipeIdx := strings.Index(after, "|"); pipeIdx >= 0 {
					after = after[:pipeIdx]
				}
				artist = strings.TrimSpace(after)
			}
		}
	}
	return title, artist
}

func sanitizeDownloadFilename(base, ext string) string {
	clean := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			return r
		case r == ' ' || r == '-' || r == '_':
			return r
		default:
			return -1
		}
	}, strings.TrimSpace(base))
	clean = strings.Join(strings.Fields(clean), "_")
	if clean == "" {
		return ""
	}
	if len(clean) > 64 {
		clean = clean[:64]
	}
	return clean + ext
}
