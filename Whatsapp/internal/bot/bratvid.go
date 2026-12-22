package bot

import (
	"context"
	"fmt"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const bratVidTimeout = 45 * time.Second

func (s *Service) handleBratVid(ctx context.Context, evt *events.Message, text string) {
	qctx := quoteContext(evt)
	if strings.TrimSpace(text) == "" {
		msg := applyPrefix("Format: .bratvid <teks>\nContoh: .bratvid suka suka aku lah", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send bratvid usage reply: %v", err)
		}
		return
	}

	convCtx, cancel := context.WithTimeout(ctx, bratVidTimeout)
	defer cancel()

	webpData, err := generateBratVideoSticker(convCtx, text)
	if err != nil {
		s.log.Errorf("Failed to generate bratvid sticker: %v", err)
		msg := applyPrefix("Gagal membuat stiker bratvid.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send bratvid error reply: %v", sendErr)
		}
		return
	}

	webpData = s.applyStickerPackEXIF(webpData)
	resp, err := s.uploadMedia(ctx, webpData, whatsmeow.MediaImage)
	if err != nil {
		s.log.Errorf("Failed to upload bratvid sticker: %v", err)
		msg := applyPrefix("Gagal mengunggah stiker bratvid.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send bratvid upload error: %v", sendErr)
		}
		return
	}

	stickerMsg := &waE2E.Message{
		StickerMessage: &waE2E.StickerMessage{
			Mimetype:      proto.String("image/webp"),
			Width:         proto.Uint32(bratCanvasSize),
			Height:        proto.Uint32(bratCanvasSize),
			IsAnimated:    proto.Bool(true),
			ContextInfo:   qctx,
			URL:           &resp.URL,
			DirectPath:    &resp.DirectPath,
			MediaKey:      resp.MediaKey,
			FileEncSHA256: resp.FileEncSHA256,
			FileSHA256:    resp.FileSHA256,
			FileLength:    &resp.FileLength,
		},
	}
	if _, err := s.sendMessage(ctx, evt.Info.Chat, stickerMsg); err != nil {
		s.log.Errorf("Failed to send bratvid sticker: %v", err)
		return
	}
	s.log.Infof("Sent bratvid sticker to %s", evt.Info.Chat.String())
}

// buildBratVidSteps produces progressive text frames word by word.
func buildBratVidSteps(input string) []string {
	words := strings.Fields(input)
	if len(words) == 0 {
		return nil
	}
	steps := make([]string, 0, len(words))
	for i := 1; i <= len(words); i++ {
		steps = append(steps, strings.Join(words[:i], " "))
	}
	return steps
}

// generateBratVideoSticker renders word-by-word brat frames and encodes them as an animated WebP sticker.
func generateBratVideoSticker(ctx context.Context, input string) ([]byte, error) {
	steps := buildBratVidSteps(input)
	if len(steps) == 0 {
		return nil, fmt.Errorf("teks bratvid tidak boleh kosong")
	}

	tmpDir, err := os.MkdirTemp("", "pibot-bratvid-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	frameIdx := 0
	for i, stepText := range steps {
		img, err := renderBratImage(stepText)
		if err != nil {
			return nil, fmt.Errorf("render frame %d: %w", i, err)
		}
		repeat := 1
		if i == len(steps)-1 {
			repeat = 3 // Hold the final complete text briefly before looping.
		}
		for r := 0; r < repeat; r++ {
			framePath := filepath.Join(tmpDir, fmt.Sprintf("frame_%03d.png", frameIdx))
			f, err := os.Create(framePath)
			if err != nil {
				return nil, fmt.Errorf("create frame file: %w", err)
			}
			encErr := png.Encode(f, img)
			closeErr := f.Close()
			if encErr != nil {
				return nil, fmt.Errorf("encode frame png: %w", encErr)
			}
			if closeErr != nil {
				return nil, fmt.Errorf("close frame file: %w", closeErr)
			}
			frameIdx++
		}
	}

	outPath := filepath.Join(tmpDir, "output.webp")
	pattern := filepath.Join(tmpDir, "frame_%03d.png")

	for _, quality := range []int{65, 45, 25} {
		cmd := exec.CommandContext(ctx, "ffmpeg",
			"-y",
			"-framerate", "2",
			"-i", pattern,
			"-loop", "0",
			"-c:v", "libwebp",
			"-lossless", "0",
			"-compression_level", "6",
			"-q:v", fmt.Sprintf("%d", quality),
			outPath,
		)
		if out, cmdErr := cmd.CombinedOutput(); cmdErr != nil {
			return nil, fmt.Errorf("ffmpeg bratvid: %w (%s)", cmdErr, string(out))
		}

		webpBytes, err := os.ReadFile(outPath)
		if err != nil {
			return nil, fmt.Errorf("read output webp: %w", err)
		}
		if len(webpBytes) <= maxStickerWebPBytes {
			return withDefaultStickerEXIF(webpBytes)
		}
	}

	return nil, fmt.Errorf("ukuran stiker bratvid melebihi batas 1MB")
}
