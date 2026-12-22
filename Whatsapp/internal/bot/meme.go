package bot

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"strings"
	"sync"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"google.golang.org/protobuf/proto"
)

var (
	memeFontOnce sync.Once
	memeFont     *opentype.Font
	memeFontErr  error
)

func loadMemeFont() (*opentype.Font, error) {
	memeFontOnce.Do(func() {
		candidates := []string{
			`C:\Windows\Fonts\impact.ttf`,
			`C:\Windows\Fonts\arialbd.ttf`,
			`/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf`,
			`/System/Library/Fonts/Supplemental/Impact.ttf`,
		}
		for _, path := range candidates {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			f, err := opentype.Parse(data)
			if err == nil {
				memeFont = f
				return
			}
		}
		memeFont, memeFontErr = loadBratFont()
	})
	return memeFont, memeFontErr
}

func (s *Service) handleMeme(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	topText, bottomText := parseMemeTexts(arg)
	if topText == "" && bottomText == "" {
		msg := applyPrefix("Format: .meme <teks atas> : <teks bawah>\nContoh: kirim/reply foto dengan .meme AKU : PAS SENIN", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send meme usage reply: %v", err)
		}
		return
	}

	imgMsg := extractImageMessage(evt.Message)
	if imgMsg == nil {
		msg := applyPrefix("Kirim atau reply foto dengan perintah .meme <teks atas> : <teks bawah>", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send meme image missing reply: %v", err)
		}
		return
	}

	imgBytes, err := s.downloadMedia(ctx, imgMsg)
	if err != nil {
		s.log.Errorf("Failed to download image for meme: %v", err)
		msg := applyPrefix("Gagal mengunduh foto. Silakan coba lagi.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send meme download error: %v", sendErr)
		}
		return
	}

	outPNG, err := renderMemeImage(imgBytes, topText, bottomText)
	if err != nil {
		s.log.Warnf("Failed to render meme image: %v", err)
		msg := applyPrefix("Gagal membuat meme. Pastikan format foto valid.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send meme render error: %v", sendErr)
		}
		return
	}

	caption := applyPrefix("Ini memenya.", s.cfg.ReplyPrefix)
	if err := s.sendImageReply(ctx, evt, outPNG, "image/png", caption); err != nil {
		s.log.Errorf("Failed to send meme image: %v", err)
		return
	}
	s.log.Infof("Sent meme image to %s", evt.Info.Chat.String())
}

func (s *Service) handleSMeme(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	topText, bottomText := parseMemeTexts(arg)
	if topText == "" && bottomText == "" {
		msg := applyPrefix("Format: .smeme <teks atas> : <teks bawah>\nContoh: kirim/reply foto atau stiker dengan .smeme AKU : PAS SENIN", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send smeme usage reply: %v", err)
		}
		return
	}

	var srcBytes []byte
	if imgMsg := extractImageMessage(evt.Message); imgMsg != nil {
		data, err := s.downloadMedia(ctx, imgMsg)
		if err != nil {
			s.log.Errorf("Failed to download image for smeme: %v", err)
			msg := applyPrefix("Gagal mengunduh foto. Silakan coba lagi.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		srcBytes = data
	} else if stickerMsg := extractStickerMessage(evt.Message); stickerMsg != nil {
		webpData, err := s.downloadMedia(ctx, stickerMsg)
		if err != nil {
			s.log.Errorf("Failed to download sticker for smeme: %v", err)
			msg := applyPrefix("Gagal mengunduh stiker. Silakan coba lagi.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		pngData, err := convertStickerToPNG(webpData)
		if err != nil {
			s.log.Warnf("Failed to decode sticker for smeme: %v", err)
			msg := applyPrefix("Gagal memproses stiker.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		srcBytes = pngData
	} else {
		msg := applyPrefix("Kirim atau reply foto/stiker dengan perintah .smeme <teks atas> : <teks bawah>", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send smeme media missing reply: %v", err)
		}
		return
	}

	webpData, err := renderMemeSticker(srcBytes, topText, bottomText)
	if err != nil {
		s.log.Warnf("Failed to render smeme sticker: %v", err)
		msg := applyPrefix("Gagal membuat stiker meme.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	webpData = s.applyStickerPackEXIF(webpData)
	resp, err := s.uploadMedia(ctx, webpData, whatsmeow.MediaImage)
	if err != nil {
		s.log.Errorf("Failed to upload smeme sticker: %v", err)
		msg := applyPrefix("Gagal mengunggah stiker meme.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	stickerReply := &waE2E.Message{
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
	if _, err := s.sendMessage(ctx, evt.Info.Chat, stickerReply); err != nil {
		s.log.Errorf("Failed to send smeme sticker: %v", err)
		return
	}
	s.log.Infof("Sent smeme sticker to %s", evt.Info.Chat.String())
}

// renderMemeSticker center-crops the image to 512x512 first (so meme text is never clipped),
// renders meme text onto it, and encodes it into a full 512x512 WebP sticker.
func renderMemeSticker(imgBytes []byte, topText, bottomText string) ([]byte, error) {
	if len(imgBytes) == 0 {
		return nil, fmt.Errorf("gambar kosong")
	}
	src, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	const size = 512
	square := image.NewNRGBA(image.Rect(0, 0, size, size))
	draw.CatmullRom.Scale(square, square.Bounds(), src, centerSquareRect(src.Bounds()), draw.Over, nil)
	var squarePNG bytes.Buffer
	if err := png.Encode(&squarePNG, square); err != nil {
		return nil, fmt.Errorf("encode square png: %w", err)
	}
	renderedPNG, err := renderMemeImage(squarePNG.Bytes(), topText, bottomText)
	if err != nil {
		return nil, err
	}
	return convertToStickerWebP(renderedPNG)
}

// parseMemeTexts splits "top : bottom". Without ":", text is placed at the bottom.
func parseMemeTexts(arg string) (top, bottom string) {
	trimmed := strings.TrimSpace(arg)
	if trimmed == "" {
		return "", ""
	}
	if strings.Contains(trimmed, ":") {
		parts := strings.SplitN(trimmed, ":", 2)
		return strings.ToUpper(strings.TrimSpace(parts[0])), strings.ToUpper(strings.TrimSpace(parts[1]))
	}
	return "", strings.ToUpper(trimmed)
}

// renderMemeImage draws classic white-with-black-outline meme text onto an image and returns PNG bytes.
func renderMemeImage(imgBytes []byte, topText, bottomText string) ([]byte, error) {
	if len(imgBytes) == 0 {
		return nil, fmt.Errorf("gambar kosong")
	}
	topText = strings.TrimSpace(topText)
	bottomText = strings.TrimSpace(bottomText)
	if topText == "" && bottomText == "" {
		return nil, fmt.Errorf("teks meme tidak boleh kosong")
	}

	src, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil, fmt.Errorf("dimensi gambar tidak valid")
	}

	canvas := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, canvas.Bounds(), src, b.Min, draw.Src)

	f, err := loadMemeFont()
	if err != nil {
		return nil, fmt.Errorf("load meme font: %w", err)
	}

	maxTextW := float64(w) * 0.92
	maxBlockH := float64(h) * 0.28
	padY := math.Max(14, float64(h)*0.035)

	if topText != "" {
		drawMemeBlock(canvas, f, topText, w, maxTextW, maxBlockH, padY, true)
	}
	if bottomText != "" {
		drawMemeBlock(canvas, f, bottomText, w, maxTextW, maxBlockH, float64(h)-padY, false)
	}

	var buf bytes.Buffer
	if err := png.Encode(&buf, canvas); err != nil {
		return nil, fmt.Errorf("encode meme png: %w", err)
	}
	return buf.Bytes(), nil
}

func drawMemeBlock(canvas *image.NRGBA, f *opentype.Font, text string, imgW int, maxW, maxH, anchorY float64, fromTop bool) {
	maxSize := math.Max(26, float64(canvas.Bounds().Dy())/8.5)
	minSize := 16.0

	words := strings.Fields(text)
	if len(words) == 0 {
		return
	}

	var chosenFace font.Face
	var chosenSize float64
	var chosenLines []string
	var chosenLineH, chosenTotalH float64

	for size := maxSize; size >= minSize; size -= 2 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{
			Size:    size,
			DPI:     72,
			Hinting: font.HintingNone,
		})
		if err != nil {
			return
		}

		wordLines, fits := wrapWordsWithEmoji(face, words, size, 1.0, maxW, size == minSize)
		lines := make([]string, 0, len(wordLines))
		for _, wl := range wordLines {
			lines = append(lines, strings.Join(wl, " "))
		}

		metrics := face.Metrics()
		ascent := fixedToFloat(metrics.Ascent)
		descent := fixedToFloat(metrics.Descent)
		lineH := size * 1.15
		totalH := float64(len(lines)-1)*lineH + ascent + descent

		if (fits && totalH <= maxH) || size == minSize {
			chosenFace = face
			chosenSize = size
			chosenLines = lines
			chosenLineH = lineH
			chosenTotalH = totalH
			break
		}
		_ = face.Close()
	}
	if chosenFace == nil {
		return
	}
	defer func() { _ = chosenFace.Close() }()

	ascent := fixedToFloat(chosenFace.Metrics().Ascent)
	startY := anchorY + ascent
	if !fromTop {
		startY = anchorY - chosenTotalH + ascent
	}

	strokeR := int(math.Max(2, math.Round(chosenSize*0.075)))
	outlineDrawer := &font.Drawer{
		Dst:  canvas,
		Src:  &image.Uniform{C: color.Black},
		Face: chosenFace,
	}
	fillDrawer := &font.Drawer{
		Dst:  canvas,
		Src:  &image.Uniform{C: color.White},
		Face: chosenFace,
	}

	for i, line := range chosenLines {
		lineW := measureEmojiString(fillDrawer, line, chosenSize, 1.0)
		x := (float64(imgW) - lineW) / 2.0
		y := startY + float64(i)*chosenLineH

		for dy := -strokeR; dy <= strokeR; dy++ {
			for dx := -strokeR; dx <= strokeR; dx++ {
				if dx*dx+dy*dy > strokeR*strokeR {
					continue
				}
				drawEmojiString(canvas, outlineDrawer, line, chosenSize, 1.0, x+float64(dx), y+float64(dy), false)
			}
		}

		drawEmojiString(canvas, fillDrawer, line, chosenSize, 1.0, x, y, true)
	}
}
