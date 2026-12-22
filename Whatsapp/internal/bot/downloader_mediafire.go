package bot

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/types/events"
)

var (
	mediafireAllowedHosts = []string{
		"mediafire.com",
	}
	mfDownloadBtnPattern  = regexp.MustCompile(`(?is)<a[^>]+id=["']downloadButton["'][^>]*>`)
	mfHrefPattern         = regexp.MustCompile(`(?is)\bhref=["']([^"']+)["']`)
	mfScrambledURLPattern = regexp.MustCompile(`(?is)\bdata-scrambled-url=["']([^"']+)["']`)
	mfDirectURLPattern    = regexp.MustCompile(`(?i)https?://download[0-9a-z.-]*\.mediafire\.com/[^"'\s<>]+`)
	mfFileTitlePattern    = regexp.MustCompile(`(?is)<div[^>]+class=["'][^"']*dl-btn-label[^"']*["'][^>]+title=["']([^"']+)["']`)
)

func (s *Service) handleMediaFireDownload(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	parsedURL, err := extractAllowedURL(arg, mediafireAllowedHosts)
	if err != nil {
		msg := applyPrefix("Format: .mf <link MediaFire>\nContoh: .mf https://www.mediafire.com/file/xxxxxx/namafile.zip/file", s.cfg.ReplyPrefix)
		if strings.TrimSpace(arg) != "" && strings.Contains(strings.ToLower(arg), "http") {
			msg = applyPrefix("Tautan tidak valid untuk .mf: "+err.Error(), s.cfg.ReplyPrefix)
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.executeDownload(ctx, evt, "mediafire", func(dlCtx context.Context) ([]downloadedArtifact, error) {
		client := newSafeDownloadHTTPClient(60 * time.Second)
		return downloadMediaFireFile(dlCtx, client, parsedURL)
	})
}

func downloadMediaFireFile(ctx context.Context, client *http.Client, targetURL *url.URL) ([]downloadedArtifact, error) {
	if targetURL == nil {
		return nil, errors.New("tautan MediaFire tidak valid")
	}
	if strings.Contains(strings.ToLower(targetURL.Path), "/folder/") {
		return nil, errors.New("hanya mendukung tautan file MediaFire, bukan folder")
	}
	if client == nil {
		return nil, errors.New("HTTP client tidak tersedia")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", downloadHTTPUserAgent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gagal membuka halaman MediaFire: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("halaman MediaFire merespons HTTP %d", resp.StatusCode)
	}

	body, err := readBoundedBody(resp.Body, 2<<20)
	if err != nil {
		return nil, err
	}

	htmlStr := string(body)
	if strings.Contains(strings.ToLower(htmlStr), "enter password") && strings.Contains(strings.ToLower(htmlStr), "download_password") {
		return nil, errors.New("file MediaFire dilindungi password")
	}

	directURL, fileName := parseMediaFirePage(htmlStr)
	if directURL == "" {
		return nil, errors.New("tautan unduhan langsung MediaFire tidak ditemukan (file mungkin dihapus)")
	}

	if fileName == "" {
		if uDirect, parseErr := url.Parse(directURL); parseErr == nil {
			base := path.Base(uDirect.Path)
			if decoded, decErr := url.PathUnescape(base); decErr == nil && decoded != "" && decoded != "/" && decoded != "." {
				fileName = decoded
			}
		}
	}
	if fileName == "" {
		fileName = "mediafire-file"
	}

	// Pre-check file size via HEAD before streaming the payload into memory.
	if probedSize := probeHTTPContentLength(ctx, client, directURL); probedSize > 0 {
		if _, sizeErr := classifyDownloadSize(probedSize, mediaKindDocument); sizeErr != nil {
			return nil, sizeErr
		}
	}

	caption := fmt.Sprintf("MediaFire Downloader\nFile: %s", fileName)
	art, err := fetchHTTPMedia(ctx, client, directURL, mediaKindDocument, fileName, caption)
	if err != nil {
		return nil, err
	}
	art.Caption = fmt.Sprintf("MediaFire Downloader\nFile: %s (%s)", art.FileName, formatBytesMB(int64(len(art.Data))))
	return []downloadedArtifact{art}, nil
}

func parseMediaFirePage(rawHTML string) (directURL, fileName string) {
	if m := mfFileTitlePattern.FindStringSubmatch(rawHTML); len(m) == 2 {
		fileName = html.UnescapeString(strings.TrimSpace(m[1]))
	}

	if btn := mfDownloadBtnPattern.FindString(rawHTML); btn != "" {
		if hm := mfHrefPattern.FindStringSubmatch(btn); len(hm) == 2 {
			cand := html.UnescapeString(strings.TrimSpace(hm[1]))
			if isValidRemoteMediaURL(cand) {
				directURL = cand
			}
		}
		if directURL == "" {
			if sm := mfScrambledURLPattern.FindStringSubmatch(btn); len(sm) == 2 {
				if decoded, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sm[1])); err == nil {
					cand := strings.TrimSpace(string(decoded))
					if isValidRemoteMediaURL(cand) {
						directURL = cand
					}
				}
			}
		}
	}

	if directURL == "" {
		if cand := mfDirectURLPattern.FindString(rawHTML); cand != "" {
			directURL = html.UnescapeString(strings.TrimSpace(cand))
		}
	}

	return directURL, fileName
}
