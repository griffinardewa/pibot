package bot

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"unicode"

	"github.com/HugoSmits86/nativewebp"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"google.golang.org/protobuf/proto"
)

const (
	qcCanvasSize   = 512
	qcOuterMargin  = 14
	qcAvatarRadius = 46
	qcBubbleGap    = 16
	qcBubblePadX   = 28
	qcBubblePadY   = 24
	qcBubbleRadius = 28
	qcTopLeftRad   = 8
)

var qcPalette = []color.NRGBA{
	{R: 37, G: 211, B: 102, A: 255},  // WhatsApp green
	{R: 83, G: 189, B: 235, A: 255},  // Sky blue
	{R: 255, G: 183, B: 77, A: 255},  // Amber
	{R: 186, G: 104, B: 200, A: 255}, // Purple
	{R: 77, G: 208, B: 225, A: 255},  // Teal
	{R: 255, G: 138, B: 101, A: 255}, // Coral
}

func (s *Service) handleQC(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	quoteText := strings.TrimSpace(arg)
	if quoteText == "" {
		if quoted := extractQuotedMessage(evt.Message); quoted != nil {
			quoteText = strings.TrimSpace(extractText(quoted))
		}
	}
	if quoteText == "" {
		msg := applyPrefix("Format: .qc <teks>\nAtau reply pesan dengan .qc", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send qc usage reply: %v", err)
		}
		return
	}

	author := strings.TrimSpace(evt.Info.PushName)
	if author == "" {
		author = evt.Info.Sender.User
	}

	webpData, err := generateQCSticker(author, quoteText)
	if err != nil {
		s.log.Errorf("Failed to generate qc sticker: %v", err)
		msg := applyPrefix("Gagal membuat stiker quote chat.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send qc error reply: %v", sendErr)
		}
		return
	}

	webpData = s.applyStickerPackEXIF(webpData)
	resp, err := s.uploadMedia(ctx, webpData, whatsmeow.MediaImage)
	if err != nil {
		s.log.Errorf("Failed to upload qc sticker: %v", err)
		msg := applyPrefix("Gagal mengunggah stiker quote chat.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send qc upload error: %v", sendErr)
		}
		return
	}

	stickerMsg := &waE2E.Message{
		StickerMessage: &waE2E.StickerMessage{
			Mimetype:      proto.String("image/webp"),
			Width:         proto.Uint32(qcCanvasSize),
			Height:        proto.Uint32(qcCanvasSize),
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
		s.log.Errorf("Failed to send qc sticker: %v", err)
		return
	}
	s.log.Infof("Sent qc sticker to %s", evt.Info.Chat.String())
}

// generateQCSticker renders a WhatsApp-style dark quote chat bubble onto a 512x512 transparent WebP sticker.
func generateQCSticker(author, text string) ([]byte, error) {
	trimmedText := strings.TrimSpace(text)
	if trimmedText == "" {
		return nil, fmt.Errorf("teks quote tidak boleh kosong")
	}
	trimmedAuthor := strings.TrimSpace(author)
	if trimmedAuthor == "" {
		trimmedAuthor = "Pibot"
	}

	f, err := loadBratFont()
	if err != nil {
		return nil, fmt.Errorf("load qc font: %w", err)
	}

	bubbleX := qcOuterMargin + 2*qcAvatarRadius + qcBubbleGap
	maxBubbleW := qcCanvasSize - bubbleX - qcOuterMargin
	maxTextW := float64(maxBubbleW - 2*qcBubblePadX)
	maxBubbleH := float64(qcCanvasSize - 2*qcOuterMargin)

	const qcNameSize = 32.0
	nameFace, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size:    qcNameSize,
		DPI:     72,
		Hinting: font.HintingNone,
	})
	if err != nil {
		return nil, fmt.Errorf("create name font face: %w", err)
	}
	defer func() { _ = nameFace.Close() }()

	nameDrawer := &font.Drawer{Face: nameFace}
	displayAuthor := truncateToWidthEmoji(nameDrawer, trimmedAuthor, qcNameSize, maxTextW)
	nameWidth := measureEmojiString(nameDrawer, displayAuthor, qcNameSize, 1.0)
	nameMetrics := nameFace.Metrics()
	nameAscent := fixedToFloat(nameMetrics.Ascent)
	nameDescent := fixedToFloat(nameMetrics.Descent)
	nameLineH := nameAscent + nameDescent + 12

	maxBodyH := maxBubbleH - float64(2*qcBubblePadY) - nameLineH
	bodyFace, bodySize, bodyLines, bodyLineH, bodyTotalH, maxLineW, err := fitQCBubbleText(f, trimmedText, maxTextW, maxBodyH)
	if err != nil {
		return nil, err
	}
	defer func() { _ = bodyFace.Close() }()

	contentW := math.Max(nameWidth, maxLineW)
	bubbleW := int(math.Ceil(contentW)) + 2*qcBubblePadX
	if bubbleW < 260 {
		bubbleW = 260
	}
	if bubbleW > maxBubbleW {
		bubbleW = maxBubbleW
	}

	bubbleH := int(math.Ceil(nameLineH+bodyTotalH)) + 2*qcBubblePadY
	if bubbleH < 2*qcAvatarRadius {
		bubbleH = 2 * qcAvatarRadius
	}
	if bubbleH > int(maxBubbleH) {
		bubbleH = int(maxBubbleH)
	}

	bubbleY := (qcCanvasSize - bubbleH) / 2
	canvas := image.NewNRGBA(image.Rect(0, 0, qcCanvasSize, qcCanvasSize))

	accent := pickQCAccent(trimmedAuthor)
	avatarCX := float64(qcOuterMargin + qcAvatarRadius)
	avatarCY := float64(bubbleY + qcAvatarRadius)
	drawSmoothCircle(canvas, avatarCX, avatarCY, float64(qcAvatarRadius), accent)

	// Draw avatar initials.
	if initFace, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size:    38,
		DPI:     72,
		Hinting: font.HintingNone,
	}); err == nil {
		defer func() { _ = initFace.Close() }()
		initials := extractInitials(trimmedAuthor)
		id := &font.Drawer{
			Dst:  canvas,
			Src:  &image.Uniform{C: color.White},
			Face: initFace,
		}
		iw := fixedToFloat(id.MeasureString(initials))
		im := initFace.Metrics()
		ia := fixedToFloat(im.Ascent)
		idesc := fixedToFloat(im.Descent)
		id.Dot = fixed.Point26_6{
			X: fixed.Int26_6(math.Round((avatarCX - iw/2) * 64)),
			Y: fixed.Int26_6(math.Round((avatarCY + (ia-idesc)/2) * 64)),
		}
		id.DrawString(initials)
	}

	// Draw rounded dark WhatsApp bubble.
	bubbleBg := color.NRGBA{R: 32, G: 44, B: 51, A: 255}
	drawSmoothRoundedRect(canvas, float64(bubbleX), float64(bubbleY), float64(bubbleW), float64(bubbleH), float64(qcBubbleRadius), bubbleBg)

	// Draw author name.
	nameX := float64(bubbleX + qcBubblePadX)
	nameY := float64(bubbleY+qcBubblePadY) + nameAscent
	nd := &font.Drawer{
		Dst:  canvas,
		Src:  &image.Uniform{C: accent},
		Face: nameFace,
	}
	drawEmojiString(canvas, nd, displayAuthor, qcNameSize, 1.0, nameX, nameY, true)

	// Draw quote body text.
	bodyMetrics := bodyFace.Metrics()
	bodyAscent := fixedToFloat(bodyMetrics.Ascent)
	bodyStartY := float64(bubbleY+qcBubblePadY) + nameLineH + bodyAscent
	bd := &font.Drawer{
		Dst:  canvas,
		Src:  &image.Uniform{C: color.NRGBA{R: 241, G: 245, B: 249, A: 255}},
		Face: bodyFace,
	}
	for i, line := range bodyLines {
		y := bodyStartY + float64(i)*bodyLineH
		drawEmojiString(canvas, bd, line, bodySize, 1.0, nameX, y, true)
	}

	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, canvas, nil); err != nil {
		return nil, fmt.Errorf("encode qc webp: %w", err)
	}
	return withDefaultStickerEXIF(buf.Bytes())
}

func fitQCBubbleText(f *opentype.Font, text string, maxW, maxH float64) (font.Face, float64, []string, float64, float64, float64, error) {
	const maxSize = 48.0
	const minSize = 22.0

	paragraphs := splitBratParagraphs(text)
	var fallbackFace font.Face
	var fallbackSize float64
	var fallbackLines []string
	var fallbackLH, fallbackH, fallbackW float64

	for size := maxSize; size >= minSize; size -= 2 {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{
			Size:    size,
			DPI:     72,
			Hinting: font.HintingNone,
		})
		if err != nil {
			return nil, 0, nil, 0, 0, 0, fmt.Errorf("create body font face: %w", err)
		}

		var wordLines [][]string
		fits := true
		for _, p := range paragraphs {
			pLines, ok := wrapWordsWithEmoji(face, p, size, 1.0, maxW, size == minSize)
			if !ok {
				fits = false
				break
			}
			wordLines = append(wordLines, pLines...)
		}

		d := &font.Drawer{Face: face}
		lines := make([]string, 0, len(wordLines))
		var widest float64
		for _, wl := range wordLines {
			joined := strings.Join(wl, " ")
			lines = append(lines, joined)
			if w := measureEmojiString(d, joined, size, 1.0); w > widest {
				widest = w
			}
		}

		metrics := face.Metrics()
		ascent := fixedToFloat(metrics.Ascent)
		descent := fixedToFloat(metrics.Descent)
		lineH := size * 1.25
		totalH := float64(len(lines)-1)*lineH + ascent + descent

		if fits && totalH <= maxH {
			if fallbackFace != nil {
				_ = fallbackFace.Close()
			}
			return face, size, lines, lineH, totalH, widest, nil
		}

		if size == minSize {
			fallbackFace = face
			fallbackSize = size
			fallbackLines = lines
			fallbackLH = lineH
			fallbackH = totalH
			fallbackW = widest
		} else {
			_ = face.Close()
		}
	}

	if fallbackFace != nil {
		return fallbackFace, fallbackSize, fallbackLines, fallbackLH, fallbackH, fallbackW, nil
	}
	return nil, 0, nil, 0, 0, 0, fmt.Errorf("gagal menyesuaikan ukuran teks quote")
}

func truncateToWidthEmoji(d *font.Drawer, s string, size, maxW float64) string {
	if measureEmojiString(d, s, size, 1.0) <= maxW {
		return s
	}
	segs := splitEmojiSegments(s)
	var units []string
	for _, seg := range segs {
		if seg.isEmoji {
			units = append(units, seg.text)
			continue
		}
		for _, r := range seg.text {
			units = append(units, string(r))
		}
	}
	for len(units) > 1 {
		units = units[:len(units)-1]
		cand := strings.Join(units, "") + "..."
		if measureEmojiString(d, cand, size, 1.0) <= maxW {
			return cand
		}
	}
	return "..."
}

func pickQCAccent(author string) color.NRGBA {
	var sum int
	for _, r := range author {
		sum += int(r)
	}
	return qcPalette[sum%len(qcPalette)]
}

func extractInitials(name string) string {
	fields := strings.Fields(name)
	var out []rune
	for _, fld := range fields {
		for _, r := range fld {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				out = append(out, unicode.ToUpper(r))
				break
			}
		}
		if len(out) == 2 {
			break
		}
	}
	if len(out) == 0 {
		return "P"
	}
	return string(out)
}

func drawSmoothCircle(img *image.NRGBA, cx, cy, r float64, c color.NRGBA) {
	minX := int(math.Floor(cx - r - 1))
	maxX := int(math.Ceil(cx + r + 1))
	minY := int(math.Floor(cy - r - 1))
	maxY := int(math.Ceil(cy + r + 1))

	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if !image.Pt(x, y).In(img.Bounds()) {
				continue
			}
			dist := math.Hypot(float64(x)+0.5-cx, float64(y)+0.5-cy)
			cov := clamp01(r + 0.5 - dist)
			if cov > 0 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: c.R,
					G: c.G,
					B: c.B,
					A: uint8(math.Round(float64(c.A) * cov)),
				})
			}
		}
	}
}

func drawSmoothRoundedRect(img *image.NRGBA, rx, ry, rw, rh, rad float64, c color.NRGBA) {
	minX := int(math.Floor(rx - 1))
	maxX := int(math.Ceil(rx + rw + 1))
	minY := int(math.Floor(ry - 1))
	maxY := int(math.Ceil(ry + rh + 1))

	halfW := rw / 2
	halfH := rh / 2
	cx := rx + halfW
	cy := ry + halfH

	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if !image.Pt(x, y).In(img.Bounds()) {
				continue
			}
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			cornerRad := rad
			if dx < 0 && dy < 0 {
				cornerRad = qcTopLeftRad
			}
			px := math.Abs(dx) - (halfW - cornerRad)
			py := math.Abs(dy) - (halfH - cornerRad)
			outside := math.Hypot(math.Max(px, 0), math.Max(py, 0)) + math.Min(math.Max(px, py), 0) - cornerRad
			cov := clamp01(0.5 - outside)
			if cov > 0 {
				img.SetNRGBA(x, y, color.NRGBA{
					R: c.R,
					G: c.G,
					B: c.B,
					A: uint8(math.Round(float64(c.A) * cov)),
				})
			}
		}
	}
}

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}
