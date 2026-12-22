package bot

import (
	"context"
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

var (
	threadsAllowedHosts = []string{
		"threads.net",
		"threads.com",
	}
	facebookAllowedHosts = []string{
		"facebook.com",
		"fb.watch",
		"fb.com",
	}
	instagramAllowedHosts = []string{
		"instagram.com",
		"instagr.am",
	}
	ogMetaTagPattern          = regexp.MustCompile(`(?is)<meta[^>]+(?:property|name)=["']([^"']+)["'][^>]+content=["']([^"']+)["']|<meta[^>]+content=["']([^"']+)["'][^>]+(?:property|name)=["']([^"']+)["']`)
	metaJSONVideoPattern      = regexp.MustCompile(`"(?:playable_url_quality_hd|playable_url|browser_native_hd_url|browser_native_sd_url|video_url)"\s*:\s*"((?:\\.|[^"\\])+)"`)
	metaVideoVersionsPattern  = regexp.MustCompile(`"video_versions"\s*:\s*\[\s*\{[^}\]]*?"url"\s*:\s*"((?:\\.|[^"\\])+)"`)
	metaImageVersionsPattern  = regexp.MustCompile(`"image_versions2"\s*:\s*\{\s*"candidates"\s*:\s*\[\s*\{[^}\]]*?"url"\s*:\s*"((?:\\.|[^"\\])+)"`)
	metaJSONImagePattern      = regexp.MustCompile(`"(?:display_url)"\s*:\s*"((?:\\.|[^"\\])+)"`)
	igEmbedImagePattern       = regexp.MustCompile(`(?is)<img[^>]+class=["'][^"']*EmbeddedMediaImage[^"']*["'][^>]+src=["']([^"']+)["']|<img[^>]+src=["']([^"']+)["'][^>]+class=["'][^"']*EmbeddedMediaImage[^"']*["']`)
	instagramPostPattern      = regexp.MustCompile(`(?i)^/(?:[^/]+/)?(p|reel|reels|tv)/([A-Za-z0-9_-]+)`)

	metaCrawlerUserAgents = []string{
		"facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)",
		"WhatsApp/2.23.20.0 A",
		downloadHTTPUserAgent,
	}
)

func (s *Service) handleThreadsDownload(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	parsedURL, err := extractAllowedURL(arg, threadsAllowedHosts)
	if err != nil {
		msg := applyPrefix("Format: .th <link Threads>\nContoh: .th https://www.threads.net/@user/post/xxxxxx", s.cfg.ReplyPrefix)
		if strings.TrimSpace(arg) != "" && strings.Contains(strings.ToLower(arg), "http") {
			msg = applyPrefix("Tautan tidak valid untuk .th: "+err.Error(), s.cfg.ReplyPrefix)
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.executeDownload(ctx, evt, "threads", func(dlCtx context.Context) ([]downloadedArtifact, error) {
		client := newSafeDownloadHTTPClient(25 * time.Second)
		return downloadMetaPlatformMedia(dlCtx, client, parsedURL, "Threads Downloader", runYtDlpDownload)
	})
}

func (s *Service) handleFacebookDownload(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	parsedURL, err := extractAllowedURL(arg, facebookAllowedHosts)
	if err != nil {
		msg := applyPrefix("Format: .fb <link Facebook>\nContoh: .fb https://www.facebook.com/watch/?v=123456", s.cfg.ReplyPrefix)
		if strings.TrimSpace(arg) != "" && strings.Contains(strings.ToLower(arg), "http") {
			msg = applyPrefix("Tautan tidak valid untuk .fb: "+err.Error(), s.cfg.ReplyPrefix)
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.executeDownload(ctx, evt, "facebook", func(dlCtx context.Context) ([]downloadedArtifact, error) {
		client := newSafeDownloadHTTPClient(25 * time.Second)
		return downloadMetaPlatformMedia(dlCtx, client, parsedURL, "Facebook Downloader", runYtDlpDownload)
	})
}

func (s *Service) handleInstagramDownload(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	parsedURL, err := extractAllowedURL(arg, instagramAllowedHosts)
	if err != nil {
		msg := applyPrefix("Format: .ig <link Instagram>\nContoh: .ig https://www.instagram.com/reel/xxxxxx/", s.cfg.ReplyPrefix)
		if strings.TrimSpace(arg) != "" && strings.Contains(strings.ToLower(arg), "http") {
			msg = applyPrefix("Tautan tidak valid untuk .ig: "+err.Error(), s.cfg.ReplyPrefix)
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	s.executeDownload(ctx, evt, "instagram", func(dlCtx context.Context) ([]downloadedArtifact, error) {
		client := newSafeDownloadHTTPClient(25 * time.Second)
		return downloadMetaPlatformMedia(dlCtx, client, parsedURL, "Instagram Downloader", runYtDlpDownload)
	})
}

func normalizeMetaURL(targetURL *url.URL) string {
	if targetURL == nil {
		return ""
	}
	u := *targetURL
	host := strings.ToLower(u.Hostname())
	if host == "threads.com" || host == "www.threads.com" {
		u.Host = "www.threads.net"
	}
	if strings.Contains(host, "instagram.com") {
		q := u.Query()
		q.Del("igsh")
		q.Del("igshid")
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func downloadMetaPlatformMedia(
	ctx context.Context,
	client *http.Client,
	targetURL *url.URL,
	defaultCaption string,
	runner func(context.Context, string, ytDlpOptions) ([]downloadedArtifact, error),
) ([]downloadedArtifact, error) {
	if targetURL == nil {
		return nil, errors.New("tautan tidak valid")
	}

	normURL := normalizeMetaURL(targetURL)
	var ytErr error
	if runner != nil {
		baseOpts := ytDlpOptions{
			Format:    "bv*[vcodec^=avc][ext=mp4][filesize<=50M]+ba[acodec^=mp4a][ext=m4a]/bv*[ext=mp4][filesize<=50M]+ba[ext=m4a]/b[ext=mp4][filesize<=50M]/bv*+ba/b",
			MaxSizeMB: int(maxWADocumentBytes >> 20),
		}
		artifacts, err := runner(ctx, normURL, baseOpts)
		if err != nil && ctx.Err() == nil {
			impOpts := baseOpts
			impOpts.ExtraArgs = []string{"--impersonate", "chrome"}
			if impArts, impErr := runner(ctx, normURL, impOpts); impErr == nil && len(impArts) > 0 {
				artifacts, err = impArts, nil
			}
		}
		if err == nil && len(artifacts) > 0 {
			if artifacts[0].Caption == "" {
				artifacts[0].Caption = defaultCaption
			}
			return artifacts, nil
		}
		ytErr = err
	}

	// For Instagram posts/reels, prefer the dedicated /embed/captioned/ endpoint before generic page og:image,
	// because main-page og:image under crawler UAs can return an avatar or stale preview.
	if embedURL := buildInstagramEmbedURL(targetURL); embedURL != "" {
		if embedArts, embedErr := fetchOpenGraphMedia(ctx, client, embedURL, defaultCaption); embedErr == nil && len(embedArts) > 0 {
			return embedArts, nil
		}
	}

	// Fallback: OpenGraph & embedded JSON extraction using social crawler User-Agents.
	ogArtifacts, ogErr := fetchOpenGraphMedia(ctx, client, normURL, defaultCaption)
	if ogErr == nil && len(ogArtifacts) > 0 {
		return ogArtifacts, nil
	}

	if ytErr != nil {
		return nil, ytErr
	}
	return nil, ogErr
}

func buildInstagramEmbedURL(u *url.URL) string {
	if u == nil {
		return ""
	}
	host := strings.ToLower(u.Hostname())
	if !strings.Contains(host, "instagram.com") {
		return ""
	}
	m := instagramPostPattern.FindStringSubmatch(u.Path)
	if len(m) != 3 {
		return ""
	}
	kind := strings.ToLower(m[1])
	if kind == "reels" {
		kind = "reel"
	}
	return fmt.Sprintf("https://www.instagram.com/%s/%s/embed/captioned/", kind, m[2])
}

func crawlerUserAgentsForURL(rawURL string) []string {
	low := strings.ToLower(rawURL)
	if strings.Contains(low, "threads.net") || strings.Contains(low, "threads.com") {
		// Threads serves full post JSON (video_versions / image_versions2) to browser UA,
		// whereas facebookexternalhit often receives only a cropped og:image preview card.
		return []string{
			downloadHTTPUserAgent,
			"facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)",
			"WhatsApp/2.23.20.0 A",
		}
	}
	return metaCrawlerUserAgents
}

func fetchOpenGraphMedia(ctx context.Context, client *http.Client, pageURL, defaultCaption string) ([]downloadedArtifact, error) {
	if client == nil {
		return nil, errors.New("HTTP client tidak tersedia")
	}

	var lastErr error
	for _, ua := range crawlerUserAgentsForURL(pageURL) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", ua)
		req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
		req.Header.Set("Accept-Language", "en-US,en;q=0.9,id;q=0.8")

		resp, err := client.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("gagal membuka halaman: %w", err)
			continue
		}
		body, readErr := readBoundedBody(resp.Body, 6<<20)
		_ = resp.Body.Close()

		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = fmt.Errorf("halaman merespons HTTP %d", resp.StatusCode)
			continue
		}
		if readErr != nil {
			lastErr = readErr
			continue
		}

		art, extractErr := extractMetaArtifactFromHTML(ctx, client, string(body), defaultCaption)
		if extractErr == nil {
			return []downloadedArtifact{art}, nil
		}
		lastErr = extractErr
	}

	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errors.New("media publik tidak ditemukan (postingan mungkin privat atau butuh login)")
}

func extractMetaArtifactFromHTML(ctx context.Context, client *http.Client, rawHTML, defaultCaption string) (downloadedArtifact, error) {
	metas := parseOpenGraphTags(rawHTML)
	caption := strings.TrimSpace(metas["og:title"])
	if desc := strings.TrimSpace(metas["og:description"]); desc != "" && caption == "" {
		caption = desc
	}
	if caption == "" {
		caption = defaultCaption
	}

	for _, key := range []string{"og:video:secure_url", "og:video", "og:video:url"} {
		if mediaURL := strings.TrimSpace(metas[key]); isValidRemoteMediaURL(mediaURL) {
			return fetchHTTPMedia(ctx, client, mediaURL, mediaKindVideo, "", caption)
		}
	}

	for _, mediaURL := range extractJSONMediaURLs(rawHTML, metaJSONVideoPattern) {
		if isValidRemoteMediaURL(mediaURL) {
			return fetchHTTPMedia(ctx, client, mediaURL, mediaKindVideo, "", caption)
		}
	}

	for _, mediaURL := range extractJSONMediaURLs(rawHTML, metaVideoVersionsPattern) {
		if isValidRemoteMediaURL(mediaURL) {
			return fetchHTTPMedia(ctx, client, mediaURL, mediaKindVideo, "", caption)
		}
	}

	if embedImg := extractInstagramEmbedImageURL(rawHTML); isValidRemoteMediaURL(embedImg) && !isGenericMetaLogoURL(embedImg) {
		return fetchHTTPMedia(ctx, client, embedImg, mediaKindImage, "", caption)
	}

	for _, mediaURL := range extractJSONMediaURLs(rawHTML, metaImageVersionsPattern) {
		if isValidRemoteMediaURL(mediaURL) && !isGenericMetaLogoURL(mediaURL) {
			return fetchHTTPMedia(ctx, client, mediaURL, mediaKindImage, "", caption)
		}
	}

	for _, mediaURL := range extractJSONMediaURLs(rawHTML, metaJSONImagePattern) {
		if isValidRemoteMediaURL(mediaURL) && !isGenericMetaLogoURL(mediaURL) {
			return fetchHTTPMedia(ctx, client, mediaURL, mediaKindImage, "", caption)
		}
	}

	for _, key := range []string{"og:image:secure_url", "og:image"} {
		if mediaURL := strings.TrimSpace(metas[key]); isValidRemoteMediaURL(mediaURL) && !isGenericMetaLogoURL(mediaURL) {
			return fetchHTTPMedia(ctx, client, mediaURL, mediaKindImage, "", caption)
		}
	}

	return downloadedArtifact{}, errors.New("media publik tidak ditemukan (postingan mungkin privat atau butuh login)")
}

func extractInstagramEmbedImageURL(rawHTML string) string {
	m := igEmbedImagePattern.FindStringSubmatch(rawHTML)
	if len(m) < 3 {
		return ""
	}
	raw := m[1]
	if raw == "" {
		raw = m[2]
	}
	return strings.TrimSpace(html.UnescapeString(raw))
}

func extractJSONMediaURLs(rawHTML string, pattern *regexp.Regexp) []string {
	matches := pattern.FindAllStringSubmatch(rawHTML, 8)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	urls := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		u := unescapeMetaJSONURL(m[1])
		if u == "" || seen[u] {
			continue
		}
		seen[u] = true
		urls = append(urls, u)
	}
	return urls
}

func unescapeMetaJSONURL(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, `\/`, `/`)
	s = strings.ReplaceAll(s, `\u0026`, `&`)
	s = strings.ReplaceAll(s, `\u003d`, `=`)
	s = strings.ReplaceAll(s, `\u0025`, `%`)
	s = html.UnescapeString(s)
	return s
}

func parseOpenGraphTags(rawHTML string) map[string]string {
	tags := make(map[string]string)
	matches := ogMetaTagPattern.FindAllStringSubmatch(rawHTML, -1)
	for _, m := range matches {
		var key, val string
		if m[1] != "" {
			key = strings.ToLower(strings.TrimSpace(m[1]))
			val = html.UnescapeString(strings.TrimSpace(m[2]))
		} else {
			key = strings.ToLower(strings.TrimSpace(m[4]))
			val = html.UnescapeString(strings.TrimSpace(m[3]))
		}
		if key != "" && val != "" {
			if _, exists := tags[key]; !exists {
				tags[key] = val
			}
		}
	}
	return tags
}

func isValidRemoteMediaURL(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(low, "https://") || strings.HasPrefix(low, "http://")
}

func isGenericMetaLogoURL(raw string) bool {
	low := strings.ToLower(raw)
	return strings.Contains(low, "/rsrc.php") ||
		strings.Contains(low, "threads-logo") ||
		strings.Contains(low, "fb_icon") ||
		strings.Contains(low, "static.cdninstagram.com") ||
		strings.Contains(low, "/s150x150/") ||
		strings.Contains(low, "/s100x100/") ||
		strings.Contains(low, "dst-jpg_s150x150") ||
		strings.Contains(low, "dst-jpg_s100x100")
}
