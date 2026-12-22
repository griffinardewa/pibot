package bot

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"

	"github.com/HugoSmits86/nativewebp"
	"go.mau.fi/whatsmeow/types/events"
	"golang.org/x/image/webp"
)

func (s *Service) handleToImg(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	stickerMsg := extractStickerMessage(evt.Message)
	if stickerMsg == nil {
		msg := applyPrefix("Reply stiker dengan perintah .toimg untuk mengubahnya menjadi gambar.", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send toimg usage reply: %v", err)
		}
		return
	}

	webpBytes, err := s.downloadMedia(ctx, stickerMsg)
	if err != nil {
		markCommandFailed(ctx)
		s.log.Errorf("Failed to download sticker for toimg: %v", err)
		msg := applyPrefix("Gagal mengunduh stiker. Silakan coba lagi.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send toimg download error: %v", sendErr)
		}
		return
	}

	pngBytes, err := convertStickerToPNG(webpBytes)
	if err != nil {
		markCommandFailed(ctx)
		s.log.Warnf("Failed to convert sticker to PNG: %v", err)
		msg := applyPrefix("Gagal mengubah stiker menjadi gambar. Pastikan stiker tidak rusak.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send toimg convert error: %v", sendErr)
		}
		return
	}

	caption := applyPrefix("Ini gambarnya.", s.cfg.ReplyPrefix)
	if err := s.sendImageReply(ctx, evt, pngBytes, "image/png", caption); err != nil {
		s.log.Errorf("Failed to send toimg image: %v", err)
		return
	}
	s.log.Infof("Sent toimg PNG to %s", evt.Info.Chat.String())
}

// convertStickerToPNG decodes a WebP sticker and encodes it as a PNG image.
func convertStickerToPNG(webpBytes []byte) ([]byte, error) {
	if len(webpBytes) == 0 {
		return nil, fmt.Errorf("data stiker kosong")
	}

	var img image.Image
	var err error
	img, err = nativewebp.Decode(bytes.NewReader(webpBytes))
	if err != nil {
		img, err = webp.Decode(bytes.NewReader(webpBytes))
		if err != nil {
			return nil, fmt.Errorf("decode webp: %w", err)
		}
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("encode png: %w", err)
	}
	return buf.Bytes(), nil
}
