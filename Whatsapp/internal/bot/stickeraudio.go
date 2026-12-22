package bot

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const (
	stickerAudioMaxSeconds = 10
	stickerAudioTimeout    = 60 * time.Second
	maxStickerWebPBytes    = 950 * 1024 // Stay safely below WhatsApp's 1MB animated sticker limit.
)

func (s *Service) handleStickerAudio(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	vidMsg := extractVideoMessage(evt.Message)
	if vidMsg == nil {
		msg := applyPrefix("Kirim video dengan caption .stickeraudio atau reply video dengan .stickeraudio (maksimal 10 detik pertama).", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send stickeraudio usage reply: %v", err)
		}
		return
	}

	if err := checkMediaSizeLimit(vidMsg.GetFileLength()); err != nil {
		msg := applyPrefix(err.Error(), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	videoBytes, err := s.downloadMedia(ctx, vidMsg)
	if err != nil {
		s.log.Errorf("Failed to download video for stickeraudio: %v", err)
		msg := applyPrefix("Gagal mengunduh video. Silakan coba lagi.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send stickeraudio download error: %v", sendErr)
		}
		return
	}

	convCtx, cancel := context.WithTimeout(ctx, stickerAudioTimeout)
	defer cancel()

	webpBytes, audioBytes, err := convertVideoToAudioSticker(convCtx, videoBytes, stickerAudioMaxSeconds)
	if err != nil {
		s.log.Errorf("Failed to convert video to audio sticker: %v", err)
		msg := applyPrefix("Gagal memproses video menjadi stiker audio. Pastikan ffmpeg tersedia dan format video valid.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send stickeraudio convert error: %v", sendErr)
		}
		return
	}

	webpBytes = s.applyStickerPackEXIF(webpBytes)
	webpResp, err := s.uploadMedia(ctx, webpBytes, whatsmeow.MediaImage)
	if err != nil {
		s.log.Errorf("Failed to upload animated sticker: %v", err)
		msg := applyPrefix("Gagal mengunggah stiker.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send stickeraudio upload error: %v", sendErr)
		}
		return
	}

	stickerMsg := &waE2E.StickerMessage{
		Mimetype:      proto.String("image/webp"),
		Width:         proto.Uint32(512),
		Height:        proto.Uint32(512),
		IsAnimated:    proto.Bool(true),
		ContextInfo:   qctx,
		URL:           &webpResp.URL,
		DirectPath:    &webpResp.DirectPath,
		MediaKey:      webpResp.MediaKey,
		FileEncSHA256: webpResp.FileEncSHA256,
		FileSHA256:    webpResp.FileSHA256,
		FileLength:    &webpResp.FileLength,
	}

	if len(audioBytes) > 0 {
		audioResp, err := s.uploadMedia(ctx, audioBytes, whatsmeow.MediaAudio)
		if err != nil {
			s.log.Warnf("Failed to upload sticker audio track (sending animated sticker only): %v", err)
		} else {
			secs := uint32(stickerAudioMaxSeconds)
			if vidSecs := vidMsg.GetSeconds(); vidSecs > 0 && vidSecs < secs {
				secs = vidSecs
			}
			stickerMsg.Audio = &waE2E.StickerMessage_AudioMessage{
				AudioMessage: &waE2E.AudioMessage{
					Mimetype:      proto.String("audio/ogg; codecs=opus"),
					Seconds:       proto.Uint32(secs),
					PTT:           proto.Bool(false),
					URL:           &audioResp.URL,
					DirectPath:    &audioResp.DirectPath,
					MediaKey:      audioResp.MediaKey,
					FileEncSHA256: audioResp.FileEncSHA256,
					FileSHA256:    audioResp.FileSHA256,
					FileLength:    &audioResp.FileLength,
				},
			}
		}
	}

	if _, err := s.sendMessage(ctx, evt.Info.Chat, &waE2E.Message{StickerMessage: stickerMsg}); err != nil {
		s.log.Errorf("Failed to send audio sticker: %v", err)
		return
	}
	s.log.Infof("Sent audio sticker to %s (hasAudio=%v)", evt.Info.Chat.String(), len(audioBytes) > 0)
}

// convertVideoToAudioSticker extracts the first maxSeconds of a video into a 512x512 animated WebP
// and an optional OGG/Opus audio track using ffmpeg.
func convertVideoToAudioSticker(ctx context.Context, videoBytes []byte, maxSeconds int) (webpBytes []byte, audioBytes []byte, err error) {
	if len(videoBytes) == 0 {
		return nil, nil, fmt.Errorf("data video kosong")
	}
	if maxSeconds <= 0 {
		maxSeconds = stickerAudioMaxSeconds
	}

	tmpDir, err := os.MkdirTemp("", "pibot-saudio-*")
	if err != nil {
		return nil, nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inPath := filepath.Join(tmpDir, "input.mp4")
	webpPath := filepath.Join(tmpDir, "output.webp")
	oggPath := filepath.Join(tmpDir, "output.ogg")

	if err := os.WriteFile(inPath, videoBytes, 0o600); err != nil {
		return nil, nil, fmt.Errorf("write input video: %w", err)
	}

	type webpPreset struct {
		seconds int
		fps     int
		quality int
	}
	presets := []webpPreset{
		{seconds: maxSeconds, fps: 15, quality: 55},
		{seconds: maxSeconds, fps: 12, quality: 38},
		{seconds: maxSeconds, fps: 10, quality: 25},
		{seconds: maxSeconds, fps: 8, quality: 15},
		{seconds: min(maxSeconds, 6), fps: 10, quality: 25},
		{seconds: min(maxSeconds, 4), fps: 10, quality: 20},
	}

	var lastErr error
	for _, p := range presets {
		vf := fmt.Sprintf("fps=%d,scale=512:512:force_original_aspect_ratio=increase,crop=512:512", p.fps)
		webpCmd := exec.CommandContext(ctx, "ffmpeg",
			"-y",
			"-t", fmt.Sprintf("%d", p.seconds),
			"-i", inPath,
			"-vf", vf,
			"-loop", "0",
			"-an",
			"-c:v", "libwebp",
			"-lossless", "0",
			"-compression_level", "6",
			"-q:v", fmt.Sprintf("%d", p.quality),
			webpPath,
		)
		if out, cmdErr := webpCmd.CombinedOutput(); cmdErr != nil {
			lastErr = fmt.Errorf("ffmpeg webp: %w (%s)", cmdErr, string(out))
			continue
		}

		data, readErr := os.ReadFile(webpPath)
		if readErr != nil {
			lastErr = fmt.Errorf("read output webp: %w", readErr)
			continue
		}
		webpBytes = data
		if len(webpBytes) <= maxStickerWebPBytes {
			break
		}
	}
	if len(webpBytes) == 0 {
		if lastErr != nil {
			return nil, nil, lastErr
		}
		return nil, nil, fmt.Errorf("gagal menghasilkan stiker WebP")
	}
	if len(webpBytes) > maxStickerWebPBytes {
		return nil, nil, fmt.Errorf("ukuran stiker (%d bytes) melebihi batas 1MB", len(webpBytes))
	}
	webpBytes, err = withDefaultStickerEXIF(webpBytes)
	if err != nil {
		return nil, nil, fmt.Errorf("embed sticker exif: %w", err)
	}

	dur := fmt.Sprintf("%d", maxSeconds)

	// Audio is optional: videos without an audio stream still produce a valid animated sticker.
	audioCmd := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-t", dur,
		"-i", inPath,
		"-vn",
		"-c:a", "libopus",
		"-b:a", "64k",
		"-ar", "48000",
		"-ac", "1",
		oggPath,
	)
	if audioErr := audioCmd.Run(); audioErr == nil {
		if data, readErr := os.ReadFile(oggPath); readErr == nil && len(data) > 0 {
			audioBytes = data
		}
	}

	return webpBytes, audioBytes, nil
}
