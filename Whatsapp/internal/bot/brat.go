package bot

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"os"
	"strings"
	"sync"

	"github.com/HugoSmits86/nativewebp"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"google.golang.org/protobuf/proto"
)

const (
	bratCanvasSize = 512
	bratMargin     = 38
	bratScaleX     = 0.85
	bratMaxFont    = 190.0
	bratMinFont    = 20.0
	bratBlurSigma  = 2.2
)

var (
	bratFontOnce sync.Once
	bratFont     *opentype.Font
	bratFontErr  error
)

func loadBratFont() (*opentype.Font, error) {
	bratFontOnce.Do(func() {
		candidates := []string{
			`C:\Windows\Fonts\arial.ttf`,
			`/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf`,
			`/usr/share/fonts/truetype/liberation2/LiberationSans-Regular.ttf`,
			`/usr/share/fonts/liberation/LiberationSans-Regular.ttf`,
			`/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf`,
			`/usr/share/fonts/TTF/DejaVuSans.ttf`,
			`/usr/share/fonts/truetype/noto/NotoSans-Regular.ttf`,
			`/System/Library/Fonts/Supplemental/Arial.ttf`,
			`/Library/Fonts/Arial.ttf`,
		}
		for _, path := range candidates {
			data, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			f, err := opentype.Parse(data)
			if err == nil {
				bratFont = f
				return
			}
		}
		bratFont, bratFontErr = opentype.Parse(goregular.TTF)
	})
	return bratFont, bratFontErr
}

func (s *Service) handleBrat(ctx context.Context, evt *events.Message, text string) {
	qctx := quoteContext(evt)
	if strings.TrimSpace(text) == "" {
		msg := applyPrefix("Format: .brat <teks>\nContoh: .brat suka suka aku lah", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send brat usage reply: %v", err)
		}
		return
	}

	webpData, err := generateBratSticker(text)
	if err != nil {
		s.log.Errorf("Failed to generate brat sticker: %v", err)
		msg := applyPrefix("Gagal membuat stiker brat.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send brat error reply: %v", sendErr)
		}
		return
	}

	webpData = s.applyStickerPackEXIF(webpData)
	resp, err := s.uploadMedia(ctx, webpData, whatsmeow.MediaImage)
	if err != nil {
		s.log.Errorf("Failed to upload brat sticker: %v", err)
		msg := applyPrefix("Gagal mengunggah stiker brat.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send brat upload error: %v", sendErr)
		}
		return
	}

	stickerMsg := &waE2E.Message{
		StickerMessage: &waE2E.StickerMessage{
			Mimetype:      proto.String("image/webp"),
			Width:         proto.Uint32(bratCanvasSize),
			Height:        proto.Uint32(bratCanvasSize),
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
	if _, err := s.sendMessage(ctx, evt.Info.Chat, stickerMsg); err != nil {
		s.log.Errorf("Failed to send brat sticker: %v", err)
		return
	}
	s.log.Infof("Sent brat sticker to %s", evt.Info.Chat.String())
}

// generateBratSticker renders text onto a 512x512 white square in brat style and encodes it as WebP.
func generateBratSticker(input string) ([]byte, error) {
	img, err := renderBratImage(input)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, img, nil); err != nil {
		return nil, fmt.Errorf("encode brat webp: %w", err)
	}
	return withDefaultStickerEXIF(buf.Bytes())
}

func renderBratImage(input string) (*image.NRGBA, error) {
	paragraphs := splitBratParagraphs(input)
	if len(paragraphs) == 0 {
		return nil, fmt.Errorf("teks brat tidak boleh kosong")
	}

	f, err := loadBratFont()
	if err != nil {
		return nil, fmt.Errorf("load brat font: %w", err)
	}

	// Render onto a horizontally expanded canvas, then scale down by bratScaleX
	// to achieve the signature condensed Arial Narrow brat typography.
	wideWidth := int(math.Round(float64(bratCanvasSize) / bratScaleX))
	wideMargin := float64(bratMargin) / bratScaleX
	maxWidth := float64(wideWidth) - 2*wideMargin
	maxHeight := float64(bratCanvasSize - 2*bratMargin)

	face, size, lines, lineHeight, totalHeight, err := fitBratLayout(f, paragraphs, maxWidth, maxHeight)
	if err != nil {
		return nil, err
	}
	defer func() { _ = face.Close() }()

	wideImg := image.NewNRGBA(image.Rect(0, 0, wideWidth, bratCanvasSize))
	draw.Draw(wideImg, wideImg.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)

	metrics := face.Metrics()
	ascent := fixedToFloat(metrics.Ascent)

	startY := (float64(bratCanvasSize)-totalHeight)/2.0 + ascent

	drawer := &font.Drawer{
		Dst:  wideImg,
		Src:  &image.Uniform{C: color.Black},
		Face: face,
	}

	for i, line := range lines {
		y := startY + float64(i)*lineHeight
		if len(line) <= 1 {
			if len(line) == 1 {
				drawBratString(wideImg, drawer, line[0], size, wideMargin, y)
			}
			continue
		}

		// Justify multi-word lines across the full content width.
		var wordsWidth float64
		for _, w := range line {
			wordsWidth += measureBratString(drawer, w, size)
		}
		gap := (maxWidth - wordsWidth) / float64(len(line)-1)
		x := wideMargin
		for _, w := range line {
			drawBratString(wideImg, drawer, w, size, x, y)
			x += measureBratString(drawer, w, size) + gap
		}
	}

	canvas := image.NewNRGBA(image.Rect(0, 0, bratCanvasSize, bratCanvasSize))
	draw.CatmullRom.Scale(canvas, canvas.Bounds(), wideImg, wideImg.Bounds(), draw.Src, nil)
	return gaussianBlurNRGBA(canvas, bratBlurSigma), nil
}

func splitBratParagraphs(input string) [][]string {
	rawLines := strings.Split(strings.ReplaceAll(input, "\r\n", "\n"), "\n")
	var paragraphs [][]string
	for _, rl := range rawLines {
		words := strings.Fields(rl)
		if len(words) > 0 {
			paragraphs = append(paragraphs, words)
		}
	}
	return paragraphs
}

func fitBratLayout(f *opentype.Font, paragraphs [][]string, maxWidth, maxHeight float64) (font.Face, float64, [][]string, float64, float64, error) {
	var fallbackFace font.Face
	var fallbackSize float64
	var fallbackLines [][]string
	var fallbackLH, fallbackH float64

	for size := bratMaxFont; size >= bratMinFont; size -= 2 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{
			Size:    size,
			DPI:     72,
			Hinting: font.HintingNone,
		})
		if err != nil {
			return nil, 0, nil, 0, 0, fmt.Errorf("create font face: %w", err)
		}

		var lines [][]string
		fitsWidth := true
		for _, p := range paragraphs {
			pLines, ok := wrapBratWordsWithEmoji(face, p, size, maxWidth, size == bratMinFont)
			if !ok {
				fitsWidth = false
				break
			}
			lines = append(lines, pLines...)
		}

		metrics := face.Metrics()
		ascent := fixedToFloat(metrics.Ascent)
		descent := fixedToFloat(metrics.Descent)
		lineHeight := size * 1.04
		totalHeight := float64(len(lines)-1)*lineHeight + ascent + descent

		if fitsWidth && totalHeight <= maxHeight {
			if fallbackFace != nil {
				_ = fallbackFace.Close()
			}
			return face, size, lines, lineHeight, totalHeight, nil
		}

		if size == bratMinFont {
			fallbackFace = face
			fallbackSize = size
			fallbackLines = lines
			fallbackLH = lineHeight
			fallbackH = totalHeight
		} else {
			_ = face.Close()
		}
	}

	if fallbackFace != nil {
		return fallbackFace, fallbackSize, fallbackLines, fallbackLH, fallbackH, nil
	}
	return nil, 0, nil, 0, 0, fmt.Errorf("gagal menyesuaikan ukuran teks brat")
}

func measureBratString(d *font.Drawer, s string, size float64) float64 {
	return measureEmojiString(d, s, size, bratScaleX)
}

func drawBratString(dst *image.NRGBA, d *font.Drawer, s string, size float64, x, baselineY float64) {
	drawEmojiString(dst, d, s, size, bratScaleX, x, baselineY, true)
}

func wrapBratWords(face font.Face, words []string, maxWidth float64, allowBreakWord bool) ([][]string, bool) {
	return wrapWordsWithEmoji(face, words, 0, 1.0, maxWidth, allowBreakWord)
}

func wrapBratWordsWithEmoji(face font.Face, words []string, size, maxWidth float64, allowBreakWord bool) ([][]string, bool) {
	return wrapWordsWithEmoji(face, words, size, bratScaleX, maxWidth, allowBreakWord)
}

func fixedToFloat(v fixed.Int26_6) float64 {
	return float64(v) / 64.0
}

// gaussianBlurNRGBA applies a separable 2D Gaussian blur for the signature soft brat look.
func gaussianBlurNRGBA(src *image.NRGBA, sigma float64) *image.NRGBA {
	if sigma <= 0 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	if w == 0 || h == 0 {
		return src
	}

	radius := int(math.Ceil(sigma * 3))
	kernel := make([]float64, 2*radius+1)
	var sum float64
	twoSigmaSq := 2 * sigma * sigma
	for i := -radius; i <= radius; i++ {
		v := math.Exp(-float64(i*i) / twoSigmaSq)
		kernel[i+radius] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}

	tmp := image.NewNRGBA(b)
	dst := image.NewNRGBA(b)

	// Horizontal pass.
	for y := 0; y < h; y++ {
		rowOff := y * src.Stride
		dstOff := y * tmp.Stride
		for x := 0; x < w; x++ {
			var r, g, bl, a float64
			for k := -radius; k <= radius; k++ {
				sx := x + k
				if sx < 0 {
					sx = 0
				} else if sx >= w {
					sx = w - 1
				}
				off := rowOff + sx*4
				wt := kernel[k+radius]
				r += float64(src.Pix[off]) * wt
				g += float64(src.Pix[off+1]) * wt
				bl += float64(src.Pix[off+2]) * wt
				a += float64(src.Pix[off+3]) * wt
			}
			out := dstOff + x*4
			tmp.Pix[out] = uint8(math.Round(r))
			tmp.Pix[out+1] = uint8(math.Round(g))
			tmp.Pix[out+2] = uint8(math.Round(bl))
			tmp.Pix[out+3] = uint8(math.Round(a))
		}
	}

	// Vertical pass.
	for y := 0; y < h; y++ {
		dstOff := y * dst.Stride
		for x := 0; x < w; x++ {
			var r, g, bl, a float64
			for k := -radius; k <= radius; k++ {
				sy := y + k
				if sy < 0 {
					sy = 0
				} else if sy >= h {
					sy = h - 1
				}
				off := sy*tmp.Stride + x*4
				wt := kernel[k+radius]
				r += float64(tmp.Pix[off]) * wt
				g += float64(tmp.Pix[off+1]) * wt
				bl += float64(tmp.Pix[off+2]) * wt
				a += float64(tmp.Pix[off+3]) * wt
			}
			out := dstOff + x*4
			dst.Pix[out] = uint8(math.Round(r))
			dst.Pix[out+1] = uint8(math.Round(g))
			dst.Pix[out+2] = uint8(math.Round(bl))
			dst.Pix[out+3] = uint8(math.Round(a))
		}
	}

	return dst
}
