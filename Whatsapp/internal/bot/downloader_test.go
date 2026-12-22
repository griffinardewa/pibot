package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"pibot/shared/core/control"
)

func TestDownloadGuardIsolationAndLimits(t *testing.T) {
	guard := newDownloadGuard(2, 2, 5*time.Minute)
	t0 := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)

	// 1) First download for sender A succeeds.
	relA1, _, err := guard.acquire(context.Background(), "628111@s.whatsapp.net", t0)
	if err != nil {
		t.Fatalf("first acquire for A failed: %v", err)
	}

	// 2) Concurrent second download for sender A must be rejected while first is active.
	if _, _, err := guard.acquire(context.Background(), "628111@s.whatsapp.net", t0.Add(time.Second)); !errors.Is(err, errDownloadBusy) {
		t.Fatalf("concurrent acquire for A = %v, want errDownloadBusy", err)
	}

	// 3) Sender B is isolated from sender A and can acquire concurrently.
	relB1, _, err := guard.acquire(context.Background(), "628222@s.whatsapp.net", t0.Add(time.Second))
	if err != nil {
		t.Fatalf("acquire for B failed: %v", err)
	}

	// 4) Third sender C sees worker pool full when context expires.
	waitCtx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, _, err := guard.acquire(waitCtx, "628333@s.whatsapp.net", t0.Add(2*time.Second)); !errors.Is(err, errDownloadQueueFull) {
		t.Fatalf("acquire for C when full = %v, want errDownloadQueueFull", err)
	}

	relA1()
	relB1()

	// 5) Second download for A within window succeeds (rateMax = 2).
	relA2, _, err := guard.acquire(context.Background(), "628111@s.whatsapp.net", t0.Add(10*time.Second))
	if err != nil {
		t.Fatalf("second acquire for A failed: %v", err)
	}
	relA2()

	// 6) Third download for A within window hits rate limit.
	if _, wait, err := guard.acquire(context.Background(), "628111@s.whatsapp.net", t0.Add(20*time.Second)); !errors.Is(err, errDownloadRateLimited) || wait <= 0 {
		t.Fatalf("third acquire for A = (%v, %v), want errDownloadRateLimited with wait > 0", err, wait)
	}

	// 7) After window expires, A can download again.
	relA3, _, err := guard.acquire(context.Background(), "628111@s.whatsapp.net", t0.Add(6*time.Minute))
	if err != nil {
		t.Fatalf("acquire after rate window failed: %v", err)
	}
	relA3()
}

func TestDownloadGuardConcurrencyPool(t *testing.T) {
	guard := newDownloadGuard(2, 20, time.Minute)
	var active atomic.Int32
	var peak atomic.Int32
	var wg sync.WaitGroup

	for i := range 6 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sender := fmt.Sprintf("62800%d@s.whatsapp.net", idx)
			rel, _, err := guard.acquire(context.Background(), sender, time.Now())
			if err != nil {
				t.Errorf("acquire(%s) failed: %v", sender, err)
				return
			}
			cur := active.Add(1)
			for {
				p := peak.Load()
				if cur <= p || peak.CompareAndSwap(p, cur) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			active.Add(-1)
			rel()
		}(i)
	}
	wg.Wait()

	if peak.Load() > 2 {
		t.Fatalf("peak concurrent downloads = %d, want <= 2", peak.Load())
	}
}

func TestClassifyDownloadSize(t *testing.T) {
	tests := []struct {
		name    string
		size    int64
		kind    downloadMediaKind
		wantDoc bool
		wantErr bool
	}{
		{name: "empty file", size: 0, kind: mediaKindVideo, wantErr: true},
		{name: "image ok", size: maxWAImageBytes, kind: mediaKindImage, wantDoc: false},
		{name: "image too big", size: maxWAImageBytes + 1, kind: mediaKindImage, wantErr: true},
		{name: "audio ok", size: maxWAAudioBytes, kind: mediaKindAudio, wantDoc: false},
		{name: "audio too big", size: maxWAAudioBytes + 1, kind: mediaKindAudio, wantErr: true},
		{name: "video inline ok", size: maxWAVideoInlineBytes, kind: mediaKindVideo, wantDoc: false},
		{name: "video fallback document", size: maxWAVideoInlineBytes + 1024, kind: mediaKindVideo, wantDoc: true},
		{name: "video max doc ok", size: maxWADocumentBytes, kind: mediaKindVideo, wantDoc: true},
		{name: "video over 50mb rejected", size: maxWADocumentBytes + 1, kind: mediaKindVideo, wantErr: true},
		{name: "document ok", size: 10 << 20, kind: mediaKindDocument, wantDoc: true},
		{name: "document over 50mb rejected", size: maxWADocumentBytes + 1, kind: mediaKindDocument, wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			asDoc, err := classifyDownloadSize(tc.size, tc.kind)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil")
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if asDoc != tc.wantDoc {
				t.Fatalf("asDoc = %v, want %v", asDoc, tc.wantDoc)
			}
		})
	}
}

func TestExtractAllowedURLAndSSRF(t *testing.T) {
	tests := []struct {
		name    string
		arg     string
		wantOK  bool
		wantURL string
	}{
		{
			name:    "valid x.com url",
			arg:     "https://x.com/user/status/12345",
			wantOK:  true,
			wantURL: "https://x.com/user/status/12345",
		},
		{
			name:    "url inside text",
			arg:     "cek ini https://mobile.twitter.com/user/status/999?s=20 mantap",
			wantOK:  true,
			wantURL: "https://mobile.twitter.com/user/status/999?s=20",
		},
		{
			name:   "disallowed domain",
			arg:    "https://evil.com/x.com/status/1",
			wantOK: false,
		},
		{
			name:   "localhost blocked",
			arg:    "http://localhost:8080/status/1",
			wantOK: false,
		},
		{
			name:   "ip literal blocked",
			arg:    "http://127.0.0.1/status/1",
			wantOK: false,
		},
		{
			name:   "userinfo blocked",
			arg:    "https://user:pass@x.com/user/status/1",
			wantOK: false,
		},
		{
			name:   "non http scheme",
			arg:    "file:///etc/passwd",
			wantOK: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			u, err := extractAllowedURL(tc.arg, twitterAllowedHosts)
			if tc.wantOK {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if u.String() != tc.wantURL {
					t.Fatalf("got %q, want %q", u.String(), tc.wantURL)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected error for %q, got %v", tc.arg, u)
			}
		})
	}

	blocked := []string{"127.0.0.1", "10.0.0.1", "172.16.0.5", "192.168.1.1", "169.254.169.254", "::1", "fc00::1"}
	for _, raw := range blocked {
		if !isBlockedIP(net.ParseIP(raw)) {
			t.Fatalf("isBlockedIP(%s) = false, want true", raw)
		}
	}
	if isBlockedIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("isBlockedIP(8.8.8.8) = true, want false")
	}
}

func TestReadBoundedBody(t *testing.T) {
	okBytes, err := readBoundedBody(bytes.NewReader([]byte("hello")), 5)
	if err != nil || string(okBytes) != "hello" {
		t.Fatalf("exact limit failed: got (%q, %v)", string(okBytes), err)
	}
	if _, err := readBoundedBody(bytes.NewReader([]byte("hello!")), 5); err == nil {
		t.Fatal("expected error when body exceeds maxBytes")
	}
}

func TestTwitterDownloaderMockVideoAndPhotos(t *testing.T) {
	videoPayload := bytes.Repeat([]byte("MP4DATA"), 100)
	photoPayload := []byte("\x89PNG\r\n\x1a\nmockpng")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/alice/status/111":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"code": 200,
				"tweet": {
					"text": "Video uji coba Pibot",
					"author": {"screen_name": "alice"},
					"media": {
						"all": [{
							"type": "video",
							"variants": [
								{"bitrate": 256000, "content_type": "video/mp4", "url": "%s/media/small.mp4"},
								{"bitrate": 2176000, "content_type": "video/mp4", "url": "%s/media/big.mp4"}
							]
						}]
					}
				}
			}`, srv.URL, srv.URL)
		case "/media/big.mp4":
			// Simulate huge file > 50MB via Content-Length on HEAD.
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", maxWADocumentBytes+1024))
			w.WriteHeader(http.StatusOK)
		case "/media/small.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(videoPayload)))
			if r.Method != http.MethodHead {
				_, _ = w.Write(videoPayload)
			}
		case "/bob/status/222":
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{
				"code": 200,
				"tweet": {
					"text": "Album foto",
					"author": {"screen_name": "bob"},
					"media": {
						"all": [
							{"type": "photo", "url": "%s/media/p1.png"},
							{"type": "photo", "url": "%s/media/p2.png"},
							{"type": "photo", "url": "%s/media/p3.png"},
							{"type": "photo", "url": "%s/media/p4.png"},
							{"type": "photo", "url": "%s/media/p5.png"}
						]
					}
				}
			}`, srv.URL, srv.URL, srv.URL, srv.URL, srv.URL)
		case "/media/p1.png", "/media/p2.png", "/media/p3.png", "/media/p4.png", "/media/p5.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(photoPayload)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Video tweet picks the smaller variant that fits WhatsApp inline limit instead of the >50MB one.
	uVideo, _ := url.Parse("https://x.com/alice/status/111")
	arts, err := downloadTwitterMedia(context.Background(), srv.Client(), srv.URL, uVideo, false)
	if err != nil {
		t.Fatalf("downloadTwitterMedia(video) failed: %v", err)
	}
	if len(arts) != 1 || arts[0].Kind != mediaKindVideo || !bytes.Equal(arts[0].Data, videoPayload) {
		t.Fatalf("unexpected video artifacts: %+v", arts)
	}
	if !strings.Contains(arts[0].Caption, "@alice") {
		t.Fatalf("expected @alice in caption, got %q", arts[0].Caption)
	}

	// Photo tweet caps at 4 photos.
	uPhoto, _ := url.Parse("https://twitter.com/bob/status/222")
	photoArts, err := downloadTwitterMedia(context.Background(), srv.Client(), srv.URL, uPhoto, false)
	if err != nil {
		t.Fatalf("downloadTwitterMedia(photo) failed: %v", err)
	}
	if len(photoArts) != maxTwitterPhotos {
		t.Fatalf("got %d photos, want %d", len(photoArts), maxTwitterPhotos)
	}
}

func TestTikTokDownloaderMockVideoPhotosAndAudio(t *testing.T) {
	videoSD := bytes.Repeat([]byte("TTSD"), 100)
	audioMP3 := bytes.Repeat([]byte("ID3MP3"), 60)
	photoBytes := []byte("\xff\xd8\xff\xe0mockjpeg")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/":
			target := r.URL.Query().Get("url")
			w.Header().Set("Content-Type", "application/json")
			switch {
			case strings.Contains(target, "video1"):
				_, _ = fmt.Fprintf(w, `{
					"code": 0,
					"data": {
						"id": "video1",
						"title": "Joget santai",
						"hdplay": "%s/media/hd.mp4",
						"play": "%s/media/sd.mp4",
						"music": "%s/media/sound.mp3",
						"author": {"unique_id": "kreator1"}
					}
				}`, srv.URL, srv.URL, srv.URL)
			case strings.Contains(target, "slide1"):
				_, _ = fmt.Fprintf(w, `{
					"code": 0,
					"data": {
						"id": "slide1",
						"title": "Album foto",
						"images": ["%s/media/1.jpg", "%s/media/2.jpg"],
						"author": {"unique_id": "kreator2"}
					}
				}`, srv.URL, srv.URL)
			default:
				_, _ = w.Write([]byte(`{"code": -1, "msg": "not found"}`))
			}
		case "/media/hd.mp4":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", maxWAVideoInlineBytes+512))
			w.WriteHeader(http.StatusOK)
		case "/media/sd.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(videoSD)
		case "/media/sound.mp3":
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(audioMP3)
		case "/media/1.jpg", "/media/2.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write(photoBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	uVid, _ := url.Parse("https://www.tiktok.com/@kreator1/video/video1")
	arts, err := downloadTikTokMedia(context.Background(), srv.Client(), srv.URL+"/api/", uVid, false, false)
	if err != nil {
		t.Fatalf("downloadTikTokMedia(video) failed: %v", err)
	}
	if len(arts) != 1 || arts[0].Kind != mediaKindVideo || !bytes.Equal(arts[0].Data, videoSD) {
		t.Fatalf("unexpected TikTok video artifact: %+v", arts)
	}
	if !strings.Contains(arts[0].Caption, "@kreator1") {
		t.Fatalf("expected @kreator1 in caption, got %q", arts[0].Caption)
	}

	audioArts, err := downloadTikTokMedia(context.Background(), srv.Client(), srv.URL+"/api/", uVid, true, false)
	if err != nil {
		t.Fatalf("downloadTikTokMedia(audio) failed: %v", err)
	}
	if len(audioArts) != 1 || audioArts[0].Kind != mediaKindAudio || !bytes.Equal(audioArts[0].Data, audioMP3) {
		t.Fatalf("unexpected TikTok audio artifact: %+v", audioArts)
	}

	uSlide, _ := url.Parse("https://vt.tiktok.com/slide1")
	slideArts, err := downloadTikTokMedia(context.Background(), srv.Client(), srv.URL+"/api/", uSlide, false, false)
	if err != nil {
		t.Fatalf("downloadTikTokMedia(slide) failed: %v", err)
	}
	if len(slideArts) != 2 || slideArts[0].Kind != mediaKindImage {
		t.Fatalf("unexpected TikTok slide artifacts: %+v", slideArts)
	}
}

func TestYouTubeDownloaderOptionsAndOEmbed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"title":"Lagu Keren","author_name":"Pibot Studio"}`))
	}))
	defer srv.Close()

	uYT, _ := url.Parse("https://youtu.be/dQw4w9WgXcQ")
	var capturedOpts ytDlpOptions
	mockRunner := func(_ context.Context, rawURL string, opts ytDlpOptions) ([]downloadedArtifact, error) {
		capturedOpts = opts
		if rawURL != uYT.String() {
			t.Fatalf("unexpected url: %s", rawURL)
		}
		kind := mediaKindVideo
		if opts.ExtractAudio {
			kind = mediaKindAudio
		}
		return []downloadedArtifact{{Kind: kind, FileName: "test", Data: []byte("OK")}}, nil
	}

	arts, err := downloadYouTubeMedia(context.Background(), srv.Client(), srv.URL, uYT, false, mockRunner)
	if err != nil {
		t.Fatalf("downloadYouTubeMedia(video) failed: %v", err)
	}
	if capturedOpts.ExtractAudio || capturedOpts.MaxSizeMB != int(maxWADocumentBytes>>20) {
		t.Fatalf("unexpected video opts: %+v", capturedOpts)
	}
	if !strings.Contains(arts[0].Caption, "Lagu Keren") || !strings.Contains(arts[0].Caption, "Pibot Studio") {
		t.Fatalf("unexpected YouTube caption: %q", arts[0].Caption)
	}

	_, err = downloadYouTubeMedia(context.Background(), srv.Client(), srv.URL, uYT, true, mockRunner)
	if err != nil {
		t.Fatalf("downloadYouTubeMedia(audio) failed: %v", err)
	}
	if !capturedOpts.ExtractAudio || capturedOpts.AudioFormat != "mp3" || capturedOpts.MaxSizeMB != int(maxWAAudioBytes>>20) {
		t.Fatalf("unexpected audio opts: %+v", capturedOpts)
	}
}

func TestMetaThreadsAndFacebookOGFallback(t *testing.T) {
	videoData := bytes.Repeat([]byte("FBVID"), 50)
	imgData := []byte("\x89PNG\r\n\x1a\nthreadsimg")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/threads-photo":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprintf(w, `<html><head>
				<meta property="og:title" content="Postingan Threads Keren" />
				<meta property="og:image" content="%s/media/th.png?v=1&amp;fmt=png" />
			</head></html>`, srv.URL)
		case "/fb-video":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprintf(w, `<html><head>
				<meta property="og:title" content="Reels Facebook" />
				<meta property="og:video:secure_url" content="%s/media/fb.mp4" />
			</head></html>`, srv.URL)
		case "/media/th.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(imgData)
		case "/media/fb.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(videoData)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	// Simulate yt-dlp returning error so OG fallback handles Threads photo & FB video.
	failingRunner := func(context.Context, string, ytDlpOptions) ([]downloadedArtifact, error) {
		return nil, errors.New("no video")
	}

	uTh, _ := url.Parse(srv.URL + "/threads-photo")
	thArts, err := downloadMetaPlatformMedia(context.Background(), srv.Client(), uTh, "Threads Downloader", failingRunner)
	if err != nil {
		t.Fatalf("downloadMetaPlatformMedia(threads) failed: %v", err)
	}
	if len(thArts) != 1 || thArts[0].Kind != mediaKindImage || !bytes.Equal(thArts[0].Data, imgData) {
		t.Fatalf("unexpected Threads artifact: %+v", thArts)
	}
	if thArts[0].Caption != "Postingan Threads Keren" {
		t.Fatalf("unexpected Threads caption: %q", thArts[0].Caption)
	}

	uFb, _ := url.Parse(srv.URL + "/fb-video")
	fbArts, err := downloadMetaPlatformMedia(context.Background(), srv.Client(), uFb, "Facebook Downloader", failingRunner)
	if err != nil {
		t.Fatalf("downloadMetaPlatformMedia(fb) failed: %v", err)
	}
	if len(fbArts) != 1 || fbArts[0].Kind != mediaKindVideo || !bytes.Equal(fbArts[0].Data, videoData) {
		t.Fatalf("unexpected Facebook artifact: %+v", fbArts)
	}

	uIg, _ := url.Parse(srv.URL + "/fb-video")
	igArts, err := downloadMetaPlatformMedia(context.Background(), srv.Client(), uIg, "Instagram Downloader", failingRunner)
	if err != nil {
		t.Fatalf("downloadMetaPlatformMedia(instagram) failed: %v", err)
	}
	if len(igArts) != 1 || igArts[0].Kind != mediaKindVideo || !bytes.Equal(igArts[0].Data, videoData) {
		t.Fatalf("unexpected Instagram artifact: %+v", igArts)
	}
	if _, err := extractAllowedURL("https://www.instagram.com/reel/abc123/", instagramAllowedHosts); err != nil {
		t.Fatalf("expected instagram.com URL to be allowed: %v", err)
	}
	if _, err := extractAllowedURL("https://instagr.am/p/abc123/", instagramAllowedHosts); err != nil {
		t.Fatalf("expected instagr.am URL to be allowed: %v", err)
	}

	// Verify crawler UA fallback + embedded JSON unescaping when Chrome UA gets login shell.
	var srv2 *httptest.Server
	srv2 = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ig-crawler-only":
			w.Header().Set("Content-Type", "text/html")
			if strings.Contains(r.UserAgent(), "facebookexternalhit") {
				_, _ = fmt.Fprintf(w, `<html><head>
					<meta property="og:title" content="IG Reel Publik" />
					<meta property="og:video:secure_url" content="%s/media/ig.mp4" />
				</head></html>`, srv2.URL)
				return
			}
			_, _ = fmt.Fprint(w, `<html><body>Login required</body></html>`)
		case "/fb-json-only":
			w.Header().Set("Content-Type", "text/html")
			escaped := strings.ReplaceAll(srv2.URL, "/", `\/`)
			_, _ = fmt.Fprintf(w, `<html><script>{"playable_url_quality_hd":"%s\/media\/ig.mp4?a=1\u0026b=2"}</script></html>`, escaped)
		case "/media/ig.mp4":
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(videoData)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv2.Close()

	uCrawler, _ := url.Parse(srv2.URL + "/ig-crawler-only")
	crawlerArts, err := downloadMetaPlatformMedia(context.Background(), srv2.Client(), uCrawler, "Instagram Downloader", failingRunner)
	if err != nil {
		t.Fatalf("crawler UA fallback failed: %v", err)
	}
	if len(crawlerArts) != 1 || crawlerArts[0].Kind != mediaKindVideo || !bytes.Equal(crawlerArts[0].Data, videoData) {
		t.Fatalf("unexpected crawler fallback artifact: %+v", crawlerArts)
	}

	uJSON, _ := url.Parse(srv2.URL + "/fb-json-only")
	jsonArts, err := downloadMetaPlatformMedia(context.Background(), srv2.Client(), uJSON, "Facebook Downloader", failingRunner)
	if err != nil {
		t.Fatalf("embedded JSON fallback failed: %v", err)
	}
	if len(jsonArts) != 1 || jsonArts[0].Kind != mediaKindVideo || !bytes.Equal(jsonArts[0].Data, videoData) {
		t.Fatalf("unexpected JSON fallback artifact: %+v", jsonArts)
	}

	uThCom, _ := url.Parse("https://www.threads.com/@user/post/123")
	if got := normalizeMetaURL(uThCom); got != "https://www.threads.net/@user/post/123" {
		t.Fatalf("unexpected normalized threads URL: %q", got)
	}
	uIgReel, _ := url.Parse("https://www.instagram.com/reels/XYZ123/?igsh=abc")
	if got := buildInstagramEmbedURL(uIgReel); got != "https://www.instagram.com/reel/XYZ123/embed/captioned/" {
		t.Fatalf("unexpected IG embed URL: %q", got)
	}

	// Verify EmbeddedMediaImage is preferred over og:image avatar/thumbnail.
	embedHTML := `<html><head><meta property="og:image" content="` + srv2.URL + `/s150x150/avatar.jpg" /></head>` +
		`<body><img class="EmbeddedMediaImage" src="` + srv2.URL + `/media/ig-real.png" /></body></html>`
	if got := extractInstagramEmbedImageURL(embedHTML); got != srv2.URL+"/media/ig-real.png" {
		t.Fatalf("unexpected EmbeddedMediaImage URL: %q", got)
	}
	if !isGenericMetaLogoURL("https://scontent.cdninstagram.com/v/t51.2885-19/s150x150/avatar.jpg") {
		t.Fatalf("expected s150x150 avatar URL to be filtered")
	}

	// Verify Threads video_versions & image_versions2 are preferred over cropped og:image preview card.
	threadsVideoHTML := `<html><head><meta property="og:image" content="` + srv2.URL + `/media/preview.png" /></head>` +
		`<script type="application/json" data-sjs>{"image_versions2":{"candidates":[{"height":1080,"url":"` + srv2.URL + `/media/orig.png","width":1080}]},"video_versions":[{"type":101,"url":"` + strings.ReplaceAll(srv2.URL, "/", `\/`) + `\/media\/ig.mp4"}]}</script></html>`
	thVidArt, err := extractMetaArtifactFromHTML(context.Background(), srv2.Client(), threadsVideoHTML, "Threads Downloader")
	if err != nil || thVidArt.Kind != mediaKindVideo || !bytes.Equal(thVidArt.Data, videoData) {
		t.Fatalf("expected video_versions over og:image, got err=%v art=%+v", err, thVidArt)
	}

	threadsImgHTML := `<html><head><meta property="og:image" content="` + srv2.URL + `/media/preview.png" /></head>` +
		`<script type="application/json" data-sjs>{"image_versions2":{"candidates":[{"height":1350,"url":"` + strings.ReplaceAll(srv2.URL, "/", `\/`) + `\/media\/ig.mp4?img=1","width":1080}]}}</script></html>`
	thImgArt, err := extractMetaArtifactFromHTML(context.Background(), srv2.Client(), threadsImgHTML, "Threads Downloader")
	if err != nil || thImgArt.Kind != mediaKindImage {
		t.Fatalf("expected image_versions2 over og:image, got err=%v art=%+v", err, thImgArt)
	}
}

func TestSpotifyDownloaderTrackAndPlaylistRejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/oembed":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"title":"Separuh Aku"}`))
		case "/track/123":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte(`<html><head>
				<title>Separuh Aku - song and lyrics by NOAH | Spotify</title>
				<meta property="og:description" content="NOAH · Song · 2012" />
			</head></html>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var capturedQuery string
	mockRunner := func(_ context.Context, query string, opts ytDlpOptions) ([]downloadedArtifact, error) {
		capturedQuery = query
		if !opts.ExtractAudio || opts.MaxSizeMB != int(maxWAAudioBytes>>20) {
			t.Fatalf("unexpected spotify yt-dlp opts: %+v", opts)
		}
		return []downloadedArtifact{{Kind: mediaKindAudio, FileName: "raw.mp3", Data: []byte("MP3")}}, nil
	}

	uTrack, _ := url.Parse(srv.URL + "/track/123")
	arts, err := downloadSpotifyTrack(context.Background(), srv.Client(), srv.URL+"/oembed", uTrack, mockRunner)
	if err != nil {
		t.Fatalf("downloadSpotifyTrack failed: %v", err)
	}
	if capturedQuery != "ytsearch1:NOAH - Separuh Aku audio" {
		t.Fatalf("capturedQuery = %q, want ytsearch1:NOAH - Separuh Aku audio", capturedQuery)
	}
	if !strings.Contains(arts[0].Caption, "Separuh Aku") || !strings.Contains(arts[0].Caption, "NOAH") {
		t.Fatalf("unexpected Spotify caption: %q", arts[0].Caption)
	}
	if arts[0].FileName != "NOAH_-_Separuh_Aku.mp3" {
		t.Fatalf("unexpected Spotify filename: %q", arts[0].FileName)
	}

	uPlaylist, _ := url.Parse(srv.URL + "/playlist/999")
	if _, err := downloadSpotifyTrack(context.Background(), srv.Client(), srv.URL+"/oembed", uPlaylist, mockRunner); err == nil {
		t.Fatal("expected playlist URL to be rejected")
	}
}

func TestMediaFireDownloaderAndSizeGuard(t *testing.T) {
	filePayload := []byte("PK\x03\x04mockzippayload")
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/file/abc/dokumen.zip/file":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprintf(w, `<html><body>
				<div class="dl-btn-label" title="dokumen.zip">dokumen.zip</div>
				<a id="downloadButton" href="%s/dl/dokumen.zip">Download</a>
			</body></html>`, srv.URL)
		case "/file/huge/big.zip/file":
			w.Header().Set("Content-Type", "text/html")
			_, _ = fmt.Fprintf(w, `<html><body>
				<a id="downloadButton" href="%s/dl/big.zip">Download</a>
			</body></html>`, srv.URL)
		case "/dl/dokumen.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(filePayload)))
			if r.Method != http.MethodHead {
				_, _ = w.Write(filePayload)
			}
		case "/dl/big.zip":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", maxWADocumentBytes+100))
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	uOK, _ := url.Parse(srv.URL + "/file/abc/dokumen.zip/file")
	arts, err := downloadMediaFireFile(context.Background(), srv.Client(), uOK)
	if err != nil {
		t.Fatalf("downloadMediaFireFile(ok) failed: %v", err)
	}
	if len(arts) != 1 || arts[0].Kind != mediaKindDocument || arts[0].FileName != "dokumen.zip" || !bytes.Equal(arts[0].Data, filePayload) {
		t.Fatalf("unexpected MediaFire artifact: %+v", arts)
	}

	uHuge, _ := url.Parse(srv.URL + "/file/huge/big.zip/file")
	if _, err := downloadMediaFireFile(context.Background(), srv.Client(), uHuge); err == nil {
		t.Fatal("expected oversized MediaFire file (> 50MB) to be rejected")
	}

	uFolder, _ := url.Parse("https://www.mediafire.com/folder/xyz/myfolder")
	if _, err := downloadMediaFireFile(context.Background(), srv.Client(), uFolder); err == nil {
		t.Fatal("expected MediaFire folder URL to be rejected")
	}
}

func TestDownloaderRegistryAndCatalogParity(t *testing.T) {
	var svc Service
	specs := svc.commandSpecs()

	for _, tc := range []struct {
		cmd string
		key string
	}{
		{cmd: ".x", key: "twitter"},
		{cmd: ".tt", key: "tiktok"},
		{cmd: ".yt", key: "youtube"},
		{cmd: ".th", key: "threads"},
		{cmd: ".fb", key: "facebook"},
		{cmd: ".ig", key: "instagram"},
		{cmd: ".spoti", key: "spotify"},
		{cmd: ".mf", key: "mediafire"},
	} {
		spec, ok := findCommandSpec(tc.cmd, specs)
		if !ok {
			t.Fatalf("%s must be registered in commandSpecs", tc.cmd)
		}
		if spec.Category != "Downloader" || spec.FeatureKey != tc.key || spec.Cooldown < 5*time.Second {
			t.Fatalf("unexpected %s spec: %+v", tc.cmd, spec)
		}
		if norm, ok := control.NormalizeFeatureKey(spec.FeatureKey); !ok || norm != tc.key {
			t.Fatalf("featureKey %q missing from control.CatalogFeatures", spec.FeatureKey)
		}
	}
	menu := buildMenuFromSpecs(specs)
	if !strings.Contains(menu, "*Downloader*") {
		t.Fatalf("expected Downloader section in menu:\n%s", menu)
	}
	for _, cmd := range []string{".x", ".tt", ".yt", ".th", ".fb", ".ig", ".spoti", ".mf"} {
		if !strings.Contains(menu, cmd) {
			t.Fatalf("expected %s in menu:\n%s", cmd, menu)
		}
	}

	seen := make(map[string]string)
	for _, spec := range specs {
		for _, tok := range append([]string{spec.Name}, spec.Aliases...) {
			low := strings.ToLower(strings.TrimSpace(tok))
			if prev, dup := seen[low]; dup {
				t.Fatalf("duplicate command/alias %q between %s and %s", low, prev, spec.Name)
			}
			seen[low] = spec.Name
		}
	}
}

func TestEnsureWhatsAppCompatibleVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg tidak tersedia")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe tidak tersedia")
	}

	tmpDir := t.TempDir()
	inPath := filepath.Join(tmpDir, "src.mp4")
	// Generate a 1-second yuv444p H.264 video (incompatible with mobile WhatsApp players).
	cmd := exec.Command("ffmpeg",
		"-y",
		"-f", "lavfi", "-i", "color=c=blue:s=160x120:d=1",
		"-c:v", "libx264", "-pix_fmt", "yuv444p",
		inPath,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("gagal membuat video uji: %v\n%s", err, string(out))
	}
	raw, err := os.ReadFile(inPath)
	if err != nil {
		t.Fatalf("read src video: %v", err)
	}

	fixed := ensureWhatsAppCompatibleVideo(context.Background(), downloadedArtifact{
		Kind:     mediaKindVideo,
		FileName: "ig_test.webm",
		MimeType: "video/webm",
		Data:     raw,
	})
	if fixed.MimeType != "video/mp4" || filepath.Ext(fixed.FileName) != ".mp4" {
		t.Fatalf("unexpected output metadata: mime=%q file=%q", fixed.MimeType, fixed.FileName)
	}

	outPath := filepath.Join(tmpDir, "fixed.mp4")
	if err := os.WriteFile(outPath, fixed.Data, 0o600); err != nil {
		t.Fatalf("write fixed video: %v", err)
	}
	vCodec, pixFmt, _ := probeVideoStreams(context.Background(), outPath)
	if vCodec != "h264" || pixFmt != "yuv420p" {
		t.Fatalf("expected h264/yuv420p for mobile WhatsApp, got codec=%q pix_fmt=%q", vCodec, pixFmt)
	}
}
