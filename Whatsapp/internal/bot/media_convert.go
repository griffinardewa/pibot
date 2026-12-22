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

const mediaConvertTimeout = 60 * time.Second

func (s *Service) handleToAudio(ctx context.Context, evt *events.Message, asVoiceNote bool) {
	qctx := quoteContext(evt)
	vidMsg := extractVideoMessage(evt.Message)
	if vidMsg == nil {
		msg := applyPrefix("Kirim video dengan caption .toaudio atau reply video dengan .toaudio (atau .mp3 / .vn).", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send toaudio usage reply: %v", err)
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
		s.log.Errorf("Failed to download video for toaudio: %v", err)
		msg := applyPrefix("Gagal mengunduh video. Silakan coba lagi.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send toaudio download error: %v", sendErr)
		}
		return
	}

	convCtx, cancel := context.WithTimeout(ctx, mediaConvertTimeout)
	defer cancel()

	audioBytes, err := convertVideoToAudio(convCtx, videoBytes, asVoiceNote)
	if err != nil {
		s.log.Warnf("Failed to convert video to audio: %v", err)
		msg := applyPrefix("Video tidak memiliki audio atau gagal diproses.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send toaudio convert error: %v", sendErr)
		}
		return
	}

	resp, err := s.uploadMedia(ctx, audioBytes, whatsmeow.MediaAudio)
	if err != nil {
		s.log.Errorf("Failed to upload audio: %v", err)
		msg := applyPrefix("Gagal mengunggah audio.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send toaudio upload error: %v", sendErr)
		}
		return
	}

	mimetype := "audio/mpeg"
	if asVoiceNote {
		mimetype = "audio/ogg; codecs=opus"
	}

	audioMsg := &waE2E.AudioMessage{
		Mimetype:      proto.String(mimetype),
		Seconds:       proto.Uint32(vidMsg.GetSeconds()),
		PTT:           proto.Bool(asVoiceNote),
		ContextInfo:   qctx,
		URL:           &resp.URL,
		DirectPath:    &resp.DirectPath,
		MediaKey:      resp.MediaKey,
		FileEncSHA256: resp.FileEncSHA256,
		FileSHA256:    resp.FileSHA256,
		FileLength:    &resp.FileLength,
	}
	if _, err := s.sendMessage(ctx, evt.Info.Chat, &waE2E.Message{AudioMessage: audioMsg}); err != nil {
		s.log.Errorf("Failed to send audio reply: %v", err)
		return
	}
	s.log.Infof("Sent toaudio to %s (ptt=%v)", evt.Info.Chat.String(), asVoiceNote)
}

func (s *Service) handleToVid(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	stickerMsg := extractStickerMessage(evt.Message)
	if stickerMsg == nil {
		msg := applyPrefix("Reply stiker animasi/beraudio dengan perintah .tovid untuk mengubahnya menjadi video.", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send tovid usage reply: %v", err)
		}
		return
	}

	if err := checkMediaSizeLimit(stickerMsg.GetFileLength()); err != nil {
		msg := applyPrefix(err.Error(), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	webpBytes, err := s.downloadMedia(ctx, stickerMsg)
	if err != nil {
		s.log.Errorf("Failed to download sticker for tovid: %v", err)
		msg := applyPrefix("Gagal mengunduh stiker. Silakan coba lagi.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send tovid download error: %v", sendErr)
		}
		return
	}

	var audioBytes []byte
	if stickerAudio := stickerMsg.GetAudioMessage(); stickerAudio != nil {
		if data, dlErr := s.downloadMedia(ctx, stickerAudio); dlErr == nil {
			audioBytes = data
		} else {
			s.log.Warnf("Failed to download sticker audio track for tovid: %v", dlErr)
		}
	}

	convCtx, cancel := context.WithTimeout(ctx, mediaConvertTimeout)
	defer cancel()

	mp4Bytes, err := convertStickerToVideo(convCtx, webpBytes, audioBytes)
	if err != nil {
		s.log.Warnf("Failed to convert sticker to video: %v", err)
		msg := applyPrefix("Gagal mengubah stiker menjadi video. Pastikan stiker adalah stiker animasi/valid.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send tovid convert error: %v", sendErr)
		}
		return
	}

	resp, err := s.uploadMedia(ctx, mp4Bytes, whatsmeow.MediaVideo)
	if err != nil {
		s.log.Errorf("Failed to upload video for tovid: %v", err)
		msg := applyPrefix("Gagal mengunggah video.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send tovid upload error: %v", sendErr)
		}
		return
	}

	caption := applyPrefix("Ini videonya.", s.cfg.ReplyPrefix)
	videoMsg := &waE2E.VideoMessage{
		Caption:       proto.String(caption),
		Mimetype:      proto.String("video/mp4"),
		ContextInfo:   qctx,
		URL:           &resp.URL,
		DirectPath:    &resp.DirectPath,
		MediaKey:      resp.MediaKey,
		FileEncSHA256: resp.FileEncSHA256,
		FileSHA256:    resp.FileSHA256,
		FileLength:    &resp.FileLength,
	}
	if _, err := s.sendMessage(ctx, evt.Info.Chat, &waE2E.Message{VideoMessage: videoMsg}); err != nil {
		s.log.Errorf("Failed to send tovid video: %v", err)
		return
	}
	s.log.Infof("Sent tovid MP4 to %s (hasAudio=%v)", evt.Info.Chat.String(), len(audioBytes) > 0)
}

// convertVideoToAudio extracts the audio stream from a video into MP3 (or OGG/Opus for voice notes) using ffmpeg.
func convertVideoToAudio(ctx context.Context, videoBytes []byte, asVoiceNote bool) ([]byte, error) {
	if len(videoBytes) == 0 {
		return nil, fmt.Errorf("data video kosong")
	}

	tmpDir, err := os.MkdirTemp("", "pibot-toaudio-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inPath := filepath.Join(tmpDir, "input.mp4")
	if err := os.WriteFile(inPath, videoBytes, 0o600); err != nil {
		return nil, fmt.Errorf("write input video: %w", err)
	}

	outPath := filepath.Join(tmpDir, "output.mp3")
	args := []string{
		"-y",
		"-i", inPath,
		"-vn",
		"-c:a", "libmp3lame",
		"-b:a", "192k",
		outPath,
	}
	if asVoiceNote {
		outPath = filepath.Join(tmpDir, "output.ogg")
		args = []string{
			"-y",
			"-i", inPath,
			"-vn",
			"-c:a", "libopus",
			"-b:a", "96k",
			"-ar", "48000",
			"-ac", "1",
			outPath,
		}
	}

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if out, cmdErr := cmd.CombinedOutput(); cmdErr != nil {
		return nil, fmt.Errorf("ffmpeg audio: %w (%s)", cmdErr, string(out))
	}

	audioBytes, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("read output audio: %w", err)
	}
	if len(audioBytes) == 0 {
		return nil, fmt.Errorf("hasil audio kosong")
	}
	return audioBytes, nil
}

// convertStickerToVideo converts a WebP sticker (and optional audio track) into an MP4 video using ffmpeg.
func convertStickerToVideo(ctx context.Context, webpBytes, audioBytes []byte) ([]byte, error) {
	if len(webpBytes) == 0 {
		return nil, fmt.Errorf("data stiker kosong")
	}

	tmpDir, err := os.MkdirTemp("", "pibot-tovid-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inPath := filepath.Join(tmpDir, "input.webp")
	outPath := filepath.Join(tmpDir, "output.mp4")
	if err := os.WriteFile(inPath, webpBytes, 0o600); err != nil {
		return nil, fmt.Errorf("write input webp: %w", err)
	}

	args := []string{"-y"}
	if len(audioBytes) > 0 {
		// Loop the WebP frames if needed so the full audio track is preserved.
		args = append(args, "-stream_loop", "-1")
	}
	args = append(args, "-i", inPath)
	if len(audioBytes) > 0 {
		audioPath := filepath.Join(tmpDir, "input.audio")
		if err := os.WriteFile(audioPath, audioBytes, 0o600); err != nil {
			return nil, fmt.Errorf("write input audio: %w", err)
		}
		args = append(args, "-i", audioPath, "-map", "0:v:0", "-map", "1:a:0")
	}

	args = append(args,
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-vf", "scale=trunc(iw/2)*2:trunc(ih/2)*2",
	)
	if len(audioBytes) > 0 {
		args = append(args, "-c:a", "aac", "-b:a", "128k", "-shortest")
	} else {
		args = append(args, "-an")
	}
	args = append(args, "-movflags", "+faststart", outPath)

	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	if out, cmdErr := cmd.CombinedOutput(); cmdErr != nil {
		return nil, fmt.Errorf("ffmpeg video: %w (%s)", cmdErr, string(out))
	}

	mp4Bytes, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("read output mp4: %w", err)
	}
	if len(mp4Bytes) == 0 {
		return nil, fmt.Errorf("hasil video kosong")
	}
	return mp4Bytes, nil
}
