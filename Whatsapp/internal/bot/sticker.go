package bot

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	_ "image/png"

	"github.com/HugoSmits86/nativewebp"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"golang.org/x/image/draw"
	"google.golang.org/protobuf/proto"
)

func (s *Service) buildStickerMessage(ctx context.Context, evt *events.Message) *waE2E.Message {
	qctx := quoteContext(evt)
	imgMsg := extractImageMessage(evt.Message)
	if imgMsg == nil {
		markCommandFailed(ctx)
		return buildTextReply(applyPrefix("Kirim foto dengan caption .sticker atau reply foto dengan .sticker", s.cfg.ReplyPrefix), qctx)
	}

	data, err := s.downloadMedia(ctx, imgMsg)
	if err != nil {
		markCommandFailed(ctx)
		s.log.Errorf("Failed to download sticker source image: %v", err)
		return buildTextReply(applyPrefix("Gagal mengunduh foto.", s.cfg.ReplyPrefix), qctx)
	}

	webpData, err := convertToStickerWebP(data)
	if err != nil {
		markCommandFailed(ctx)
		s.log.Errorf("Failed to convert image to sticker WebP: %v", err)
		return buildTextReply(applyPrefix("Gagal memproses foto menjadi stiker.", s.cfg.ReplyPrefix), qctx)
	}

	webpData = s.applyStickerPackEXIF(webpData)
	resp, err := s.uploadMedia(ctx, webpData, whatsmeow.MediaImage)
	if err != nil {
		s.log.Errorf("Failed to upload sticker: %v", err)
		return buildTextReply(applyPrefix("Gagal mengunggah stiker.", s.cfg.ReplyPrefix), qctx)
	}

	return &waE2E.Message{
		StickerMessage: &waE2E.StickerMessage{
			Mimetype:      proto.String("image/webp"),
			Width:         proto.Uint32(512),
			Height:        proto.Uint32(512),
			IsAnimated:    proto.Bool(false),
			ContextInfo:   qctx,
			URL:           &resp.URL,
			DirectPath:    &resp.DirectPath,
			MediaKey:      resp.MediaKey,
			FileEncSHA256: resp.FileEncSHA256,
			FileSHA256:    resp.FileSHA256,
			FileLength:    &resp.FileLength,
		},
	}
}

func convertToStickerWebP(data []byte) ([]byte, error) {
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}

	const size = 512
	srcBounds := src.Bounds()
	srcW := srcBounds.Dx()
	srcH := srcBounds.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil, image.ErrFormat
	}

	cropRect := centerSquareRect(srcBounds)
	canvas := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(canvas, canvas.Bounds(), src, cropRect, draw.Over, nil)

	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, canvas, nil); err != nil {
		return nil, err
	}
	return withDefaultStickerEXIF(buf.Bytes())
}

// centerSquareRect returns the largest centered square inside b so stickers
// fill the full 512x512 WhatsApp canvas without distortion or empty borders.
func centerSquareRect(b image.Rectangle) image.Rectangle {
	w, h := b.Dx(), b.Dy()
	side := min(w, h)
	x0 := b.Min.X + (w-side)/2
	y0 := b.Min.Y + (h-side)/2
	return image.Rect(x0, y0, x0+side, y0+side)
}
