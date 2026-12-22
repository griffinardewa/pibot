package bot

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const (
	downloadTimeout       = 90 * time.Second
	downloadHTTPUserAgent = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
)

type downloadedArtifact struct {
	Kind     downloadMediaKind
	FileName string
	MimeType string
	Data     []byte
	Caption  string
}

type ytDlpOptions struct {
	Format       string
	ExtractAudio bool
	AudioFormat  string
	MaxSizeMB    int
	ExtraArgs    []string
}

func (s *Service) executeDownload(ctx context.Context, evt *events.Message, featureKey string, fn func(context.Context) ([]downloadedArtifact, error)) {
	qctx := quoteContext(evt)
	guard := s.getDownloadGuard()

	queueCtx, cancelQueue := context.WithTimeout(ctx, 5*time.Second)
	release, waitDur, err := guard.acquire(queueCtx, evt.Info.Sender.ToNonAD().String(), time.Now())
	cancelQueue()
	if err != nil {
		markCommandFailed(ctx)
		var msg string
		switch {
		case errors.Is(err, errDownloadBusy):
			msg = "Unduhan kamu sebelumnya masih diproses. Tunggu sampai selesai dulu ya."
		case errors.Is(err, errDownloadRateLimited):
			secs := max(1, int((waitDur+time.Second-1)/time.Second))
			msg = fmt.Sprintf("Batas sementara downloader tercapai (maks %d unduhan / %d menit). Coba lagi dalam %d detik.", guard.rateMax, int(guard.rateWindow.Minutes()), secs)
		default:
			msg = "Antrean downloader sedang penuh. Silakan coba beberapa saat lagi."
		}
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(msg, s.cfg.ReplyPrefix), qctx))
		return
	}
	defer release()

	dlCtx, cancel := context.WithTimeout(ctx, downloadTimeout)
	defer cancel()

	var artifacts []downloadedArtifact
	var runErr error
	func() {
		defer func() {
			if r := recover(); r != nil {
				runErr = fmt.Errorf("kesalahan internal downloader")
				s.log.Errorf("Panic in downloader %s: %v", featureKey, r)
			}
		}()
		artifacts, runErr = fn(dlCtx)
	}()

	if runErr != nil {
		markCommandFailed(ctx)
		s.log.Warnf("Downloader %s failed: %v", featureKey, runErr)
		msg := applyPrefix("Gagal mengunduh media: "+runErr.Error(), s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send downloader error reply: %v", sendErr)
		}
		return
	}

	if len(artifacts) == 0 {
		markCommandFailed(ctx)
		msg := applyPrefix("Media tidak ditemukan atau postingan bersifat privat.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	if err := s.sendDownloadedArtifacts(ctx, evt, artifacts); err != nil {
		markCommandFailed(ctx)
		s.log.Warnf("Downloader %s send failed: %v", featureKey, err)
		msg := applyPrefix("Gagal mengirim media: "+err.Error(), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
	}
}

func (s *Service) sendDownloadedArtifacts(ctx context.Context, evt *events.Message, artifacts []downloadedArtifact) error {
	for i, item := range artifacts {
		if item.Kind == mediaKindVideo {
			_ = s.withMediaSlot(ctx, func(mCtx context.Context) error {
				item = ensureWhatsAppCompatibleVideo(mCtx, item)
				return nil
			})
		}
		asDoc, err := classifyDownloadSize(int64(len(item.Data)), item.Kind)
		if err != nil {
			return err
		}

		caption := strings.TrimSpace(item.Caption)
		if caption != "" && i == 0 {
			caption = applyPrefix(caption, s.cfg.ReplyPrefix)
		} else {
			caption = ""
		}

		if asDoc {
			fileName := strings.TrimSpace(item.FileName)
			if fileName == "" {
				fileName = "media.bin"
			}
			if item.Kind == mediaKindVideo {
				note := fmt.Sprintf("Ukuran video %s (> %d MB), dikirim sebagai dokumen agar tetap terkirim di WhatsApp.", formatBytesMB(int64(len(item.Data))), maxWAVideoInlineBytes>>20)
				if caption != "" {
					caption = caption + "\n\n" + note
				} else {
					caption = applyPrefix(note, s.cfg.ReplyPrefix)
				}
			}
			if err := s.sendDocumentReply(ctx, evt, item.Data, item.MimeType, fileName, caption); err != nil {
				return err
			}
			continue
		}

		switch item.Kind {
		case mediaKindImage:
			mimeType := item.MimeType
			if mimeType == "" {
				mimeType = http.DetectContentType(item.Data)
			}
			if err := s.sendImageReply(ctx, evt, item.Data, mimeType, caption); err != nil {
				return err
			}
		case mediaKindVideo:
			mimeType := item.MimeType
			if mimeType == "" {
				mimeType = "video/mp4"
			}
			if err := s.sendVideoReply(ctx, evt, item.Data, mimeType, caption); err != nil {
				return err
			}
		case mediaKindAudio:
			mimeType := item.MimeType
			if mimeType == "" {
				mimeType = "audio/mpeg"
			}
			if caption != "" {
				_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(caption, quoteContext(evt)))
			}
			if err := s.sendAudioReply(ctx, evt, item.Data, mimeType, false); err != nil {
				return err
			}
		default:
			if err := s.sendDocumentReply(ctx, evt, item.Data, item.MimeType, item.FileName, caption); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) sendVideoReply(ctx context.Context, evt *events.Message, videoBytes []byte, mimetype, caption string) error {
	resp, err := s.uploadMedia(ctx, videoBytes, whatsmeow.MediaVideo)
	if err != nil {
		return err
	}
	videoMsg := &waE2E.VideoMessage{
		Caption:       proto.String(caption),
		Mimetype:      proto.String(mimetype),
		ContextInfo:   quoteContext(evt),
		URL:           &resp.URL,
		DirectPath:    &resp.DirectPath,
		MediaKey:      resp.MediaKey,
		FileEncSHA256: resp.FileEncSHA256,
		FileSHA256:    resp.FileSHA256,
		FileLength:    &resp.FileLength,
	}
	_, err = s.sendMessage(ctx, evt.Info.Chat, &waE2E.Message{VideoMessage: videoMsg})
	return err
}

func (s *Service) sendAudioReply(ctx context.Context, evt *events.Message, audioBytes []byte, mimetype string, ptt bool) error {
	resp, err := s.uploadMedia(ctx, audioBytes, whatsmeow.MediaAudio)
	if err != nil {
		return err
	}
	audioMsg := &waE2E.AudioMessage{
		Mimetype:      proto.String(mimetype),
		PTT:           proto.Bool(ptt),
		ContextInfo:   quoteContext(evt),
		URL:           &resp.URL,
		DirectPath:    &resp.DirectPath,
		MediaKey:      resp.MediaKey,
		FileEncSHA256: resp.FileEncSHA256,
		FileSHA256:    resp.FileSHA256,
		FileLength:    &resp.FileLength,
	}
	_, err = s.sendMessage(ctx, evt.Info.Chat, &waE2E.Message{AudioMessage: audioMsg})
	return err
}

func (s *Service) sendDocumentReply(ctx context.Context, evt *events.Message, docBytes []byte, mimetype, fileName, caption string) error {
	if strings.TrimSpace(mimetype) == "" {
		mimetype = "application/octet-stream"
	}
	if strings.TrimSpace(fileName) == "" {
		fileName = "file"
	}
	resp, err := s.uploadMedia(ctx, docBytes, whatsmeow.MediaDocument)
	if err != nil {
		return err
	}
	docMsg := &waE2E.DocumentMessage{
		Title:         proto.String(fileName),
		FileName:      proto.String(fileName),
		Caption:       proto.String(caption),
		Mimetype:      proto.String(mimetype),
		ContextInfo:   quoteContext(evt),
		URL:           &resp.URL,
		DirectPath:    &resp.DirectPath,
		MediaKey:      resp.MediaKey,
		FileEncSHA256: resp.FileEncSHA256,
		FileSHA256:    resp.FileSHA256,
		FileLength:    &resp.FileLength,
	}
	_, err = s.sendMessage(ctx, evt.Info.Chat, &waE2E.Message{DocumentMessage: docMsg})
	return err
}

func maxBytesForKind(kind downloadMediaKind) int64 {
	switch kind {
	case mediaKindImage:
		return maxWAImageBytes
	case mediaKindAudio:
		return maxWAAudioBytes
	case mediaKindVideo, mediaKindDocument:
		return maxWADocumentBytes
	default:
		return maxWADocumentBytes
	}
}

func fetchHTTPMedia(ctx context.Context, client *http.Client, rawURL string, kind downloadMediaKind, fileName, caption string) (downloadedArtifact, error) {
	maxBytes := maxBytesForKind(kind)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return downloadedArtifact{}, fmt.Errorf("URL media tidak valid: %w", err)
	}
	req.Header.Set("User-Agent", downloadHTTPUserAgent)

	resp, err := client.Do(req)
	if err != nil {
		return downloadedArtifact{}, fmt.Errorf("gagal mengambil media: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return downloadedArtifact{}, fmt.Errorf("server media merespons HTTP %d", resp.StatusCode)
	}

	if resp.ContentLength > 0 {
		if _, err := classifyDownloadSize(resp.ContentLength, kind); err != nil {
			return downloadedArtifact{}, err
		}
	}

	data, err := readBoundedBody(resp.Body, maxBytes)
	if err != nil {
		return downloadedArtifact{}, err
	}

	if _, err := classifyDownloadSize(int64(len(data)), kind); err != nil {
		return downloadedArtifact{}, err
	}

	ct := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
	if ct == "" || ct == "application/octet-stream" {
		ct = http.DetectContentType(data)
	}

	if fileName == "" {
		fileName = inferFileName(rawURL, ct, kind)
	}

	return downloadedArtifact{
		Kind:     kind,
		FileName: fileName,
		MimeType: ct,
		Data:     data,
		Caption:  caption,
	}, nil
}

func inferFileName(rawURL, mimeType string, kind downloadMediaKind) string {
	ext := ""
	if exts, _ := mime.ExtensionsByType(mimeType); len(exts) > 0 {
		ext = exts[0]
	}
	if ext == "" {
		switch kind {
		case mediaKindImage:
			ext = ".jpg"
		case mediaKindVideo:
			ext = ".mp4"
		case mediaKindAudio:
			ext = ".mp3"
		default:
			ext = ".bin"
		}
	}
	base := "pibot-media"
	if idx := strings.LastIndex(rawURL, "/"); idx >= 0 && idx+1 < len(rawURL) {
		cand := strings.Split(rawURL[idx+1:], "?")[0]
		if cand != "" && len(cand) <= 64 {
			base = strings.TrimSuffix(cand, filepath.Ext(cand))
			if existingExt := filepath.Ext(cand); existingExt != "" && len(existingExt) <= 8 {
				ext = existingExt
			}
		}
	}
	return base + ext
}

func runYtDlpDownload(ctx context.Context, rawURL string, opts ytDlpOptions) ([]downloadedArtifact, error) {
	if _, err := exec.LookPath("yt-dlp"); err != nil {
		return nil, errors.New("engine yt-dlp tidak tersedia di server")
	}

	maxMB := opts.MaxSizeMB
	if maxMB <= 0 {
		maxMB = int(maxWADocumentBytes >> 20)
	}

	tmpDir, err := os.MkdirTemp("", "pibot-dl-*")
	if err != nil {
		return nil, fmt.Errorf("gagal menyiapkan direktori sementara: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	args := []string{
		"--no-playlist",
		"--no-warnings",
		"--no-exec",
		"--restrict-filenames",
		"--max-filesize", fmt.Sprintf("%dM", maxMB),
		"-o", filepath.Join(tmpDir, "%(id)s.%(ext)s"),
	}
	if opts.ExtractAudio {
		audioFmt := opts.AudioFormat
		if audioFmt == "" {
			audioFmt = "mp3"
		}
		args = append(args, "-x", "--audio-format", audioFmt, "--audio-quality", "128K")
	} else if opts.Format != "" {
		args = append(args, "-f", opts.Format, "--merge-output-format", "mp4")
	}
	if len(opts.ExtraArgs) > 0 {
		args = append(args, opts.ExtraArgs...)
	}
	if cookiesFile := strings.TrimSpace(os.Getenv("YTDLP_COOKIES_FILE")); cookiesFile != "" {
		if _, statErr := os.Stat(cookiesFile); statErr == nil {
			args = append(args, "--cookies", cookiesFile)
		}
	}
	args = append(args, "--", rawURL)

	cmd := exec.CommandContext(ctx, "yt-dlp", args...)
	out, cmdErr := cmd.CombinedOutput()

	entries, readErr := os.ReadDir(tmpDir)
	if readErr != nil {
		return nil, fmt.Errorf("gagal membaca hasil unduhan: %w", readErr)
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name() < entries[j].Name()
	})

	artifacts := make([]downloadedArtifact, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".ytdl") {
			continue
		}
		fullPath := filepath.Join(tmpDir, name)
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		kind := detectKindFromFilename(name, opts.ExtractAudio)
		if _, sizeErr := classifyDownloadSize(info.Size(), kind); sizeErr != nil {
			return nil, sizeErr
		}
		data, fileErr := os.ReadFile(fullPath)
		if fileErr != nil {
			return nil, fmt.Errorf("gagal membaca file unduhan: %w", fileErr)
		}
		mimeType := mime.TypeByExtension(strings.ToLower(filepath.Ext(name)))
		if mimeType == "" {
			mimeType = http.DetectContentType(data)
		}
		artifacts = append(artifacts, downloadedArtifact{
			Kind:     kind,
			FileName: name,
			MimeType: mimeType,
			Data:     data,
		})
	}

	if len(artifacts) == 0 {
		if cmdErr != nil {
			return nil, summarizeYtDlpError(string(out), maxMB)
		}
		return nil, fmt.Errorf("media tidak ditemukan atau melebihi batas %d MB", maxMB)
	}
	return artifacts, nil
}

func detectKindFromFilename(name string, forceAudio bool) downloadMediaKind {
	if forceAudio {
		return mediaKindAudio
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp":
		return mediaKindImage
	case ".mp3", ".m4a", ".ogg", ".opus", ".aac", ".wav":
		return mediaKindAudio
	case ".mp4", ".mov", ".webm", ".mkv":
		return mediaKindVideo
	default:
		return mediaKindDocument
	}
}

func summarizeYtDlpError(output string, maxMB int) error {
	low := strings.ToLower(output)
	switch {
	case strings.Contains(low, "file is larger than max-filesize"), strings.Contains(low, "max-filesize"):
		return fmt.Errorf("ukuran media melebihi batas maksimal %d MB", maxMB)
	case strings.Contains(low, "does not pass filter"):
		return errors.New("durasi video melebihi batas maksimal (10 menit) atau merupakan siaran langsung")
	case strings.Contains(low, "private"), strings.Contains(low, "protected"), strings.Contains(low, "login"), strings.Contains(low, "sign in"):
		return errors.New("konten bersifat privat atau memerlukan login")
	case strings.Contains(low, "not available"), strings.Contains(low, "unavailable"), strings.Contains(low, "404"):
		return errors.New("postingan atau media tidak ditemukan")
	case strings.Contains(low, "no video"):
		return errors.New("postingan tidak berisi video yang dapat diunduh")
	default:
		return errors.New("gagal mengekstrak media dari tautan tersebut")
	}
}

func ensureWhatsAppCompatibleVideo(ctx context.Context, item downloadedArtifact) downloadedArtifact {
	if item.Kind != mediaKindVideo || len(item.Data) == 0 {
		return item
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return item
	}

	tmpDir, err := os.MkdirTemp("", "pibot-vidfix-*")
	if err != nil {
		return item
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inExt := strings.ToLower(filepath.Ext(item.FileName))
	if inExt == "" {
		inExt = ".mp4"
	}
	inPath := filepath.Join(tmpDir, "input"+inExt)
	outPath := filepath.Join(tmpDir, "output.mp4")
	if err := os.WriteFile(inPath, item.Data, 0o600); err != nil {
		return item
	}

	vCodec, pixFmt, aCodec := probeVideoStreams(ctx, inPath)
	needsTranscode := vCodec != "h264" || (pixFmt != "" && pixFmt != "yuv420p") || (aCodec != "" && aCodec != "aac")

	var args []string
	if !needsTranscode {
		// Already H.264 yuv420p + AAC (or silent): fast remux to MP4 with moov atom at start.
		args = []string{
			"-y", "-i", inPath,
			"-c", "copy",
			"-movflags", "+faststart",
			outPath,
		}
	} else {
		// Transcode incompatible codecs (e.g. AV1/VP9/HEVC/10-bit/Opus) for WhatsApp Mobile playback.
		args = []string{
			"-y", "-i", inPath,
			"-c:v", "libx264",
			"-preset", "veryfast",
			"-crf", "23",
			"-pix_fmt", "yuv420p",
			"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
			"-c:a", "aac",
			"-b:a", "128k",
			"-movflags", "+faststart",
			outPath,
		}
	}

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if err := cmd.Run(); err != nil {
		return item
	}
	fixedBytes, err := os.ReadFile(outPath)
	if err != nil || len(fixedBytes) == 0 {
		return item
	}

	baseName := strings.TrimSuffix(item.FileName, filepath.Ext(item.FileName))
	if strings.TrimSpace(baseName) == "" {
		baseName = "pibot-video"
	}
	item.Data = fixedBytes
	item.MimeType = "video/mp4"
	item.FileName = baseName + ".mp4"
	return item
}

func probeVideoStreams(ctx context.Context, path string) (vCodec, pixFmt, aCodec string) {
	if _, err := exec.LookPath("ffprobe"); err != nil {
		return "", "", ""
	}
	vOut, err := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=codec_name,pix_fmt",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	).Output()
	if err == nil {
		lines := strings.Fields(string(vOut))
		if len(lines) >= 1 {
			vCodec = strings.ToLower(strings.TrimSpace(lines[0]))
		}
		if len(lines) >= 2 {
			pixFmt = strings.ToLower(strings.TrimSpace(lines[1]))
		}
	}
	aOut, err := exec.CommandContext(ctx, "ffprobe",
		"-v", "error",
		"-select_streams", "a:0",
		"-show_entries", "stream=codec_name",
		"-of", "default=noprint_wrappers=1:nokey=1",
		path,
	).Output()
	if err == nil {
		aCodec = strings.ToLower(strings.TrimSpace(string(aOut)))
	}
	return vCodec, pixFmt, aCodec
}
