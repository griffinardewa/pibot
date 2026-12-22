package bot

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

const (
	twemojiBaseURL = "https://cdn.jsdelivr.net/gh/twitter/twemoji@14.0.2/assets/72x72/"
	emojiCacheDir  = "pibot-emoji-cache"
)

type emojiSegment struct {
	text    string
	isEmoji bool
}

type emojiCacheEntry struct {
	img     image.Image
	missing bool
}

var (
	emojiCache      sync.Map
	emojiHTTPClient = &http.Client{Timeout: 4 * time.Second}
)

func isSkinToneModifier(r rune) bool {
	return r >= 0x1F3FB && r <= 0x1F3FF
}

func isRegionalIndicator(r rune) bool {
	return r >= 0x1F1E6 && r <= 0x1F1FF
}

func isKeycapBase(r rune) bool {
	return (r >= '0' && r <= '9') || r == '#' || r == '*'
}

func isEmojiBase(r rune) bool {
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF:
		return true
	case r >= 0x2600 && r <= 0x27BF:
		return true
	case r >= 0x2300 && r <= 0x23FF:
		return true
	case r >= 0x2B00 && r <= 0x2BFF:
		return true
	case r == 0x203C || r == 0x2049 || r == 0x2122 || r == 0x2139:
		return true
	case r >= 0x2194 && r <= 0x2199:
		return true
	case r == 0x21A9 || r == 0x21AA:
		return true
	case r >= 0x25AA && r <= 0x25AB, r == 0x25B6 || r == 0x25C0:
		return true
	case r >= 0x25FB && r <= 0x25FE:
		return true
	case r == 0x2934 || r == 0x2935:
		return true
	case r == 0x3030 || r == 0x303D || r == 0x3297 || r == 0x3299:
		return true
	case r == 0x00A9 || r == 0x00AE:
		return true
	default:
		return false
	}
}

// splitEmojiSegments splits text into alternating plain-text and emoji-cluster segments.
// Multi-codepoint sequences (ZWJ, skin tones, variation selectors, flags, keycaps) stay intact.
func splitEmojiSegments(s string) []emojiSegment {
	runes := []rune(s)
	if len(runes) == 0 {
		return nil
	}
	var segs []emojiSegment
	var textBuf strings.Builder
	flushText := func() {
		if textBuf.Len() > 0 {
			segs = append(segs, emojiSegment{text: textBuf.String(), isEmoji: false})
			textBuf.Reset()
		}
	}

	for i := 0; i < len(runes); {
		r := runes[i]

		// Keycap emoji: [0-9#*] [FE0F] 20E3
		if isKeycapBase(r) {
			j := i + 1
			if j < len(runes) && runes[j] == 0xFE0F {
				j++
			}
			if j < len(runes) && runes[j] == 0x20E3 {
				flushText()
				segs = append(segs, emojiSegment{text: string(runes[i : j+1]), isEmoji: true})
				i = j + 1
				continue
			}
		}

		// Flag emoji: pair of regional indicators
		if isRegionalIndicator(r) && i+1 < len(runes) && isRegionalIndicator(runes[i+1]) {
			flushText()
			segs = append(segs, emojiSegment{text: string(runes[i : i+2]), isEmoji: true})
			i += 2
			continue
		}

		// Standard emoji + optional modifiers/variation selector + ZWJ chains
		if isEmojiBase(r) {
			j := i + 1
			for j < len(runes) {
				next := runes[j]
				if next == 0xFE0F || next == 0xFE0E || isSkinToneModifier(next) {
					j++
					continue
				}
				if next == 0x200D && j+1 < len(runes) {
					j += 2 // consume ZWJ + joined rune, then keep scanning its modifiers
					continue
				}
				break
			}
			flushText()
			segs = append(segs, emojiSegment{text: string(runes[i:j]), isEmoji: true})
			i = j
			continue
		}

		textBuf.WriteRune(r)
		i++
	}
	flushText()
	return segs
}

func emojiCodepoints(cluster string, stripFE0F bool) string {
	var parts []string
	for _, r := range cluster {
		if stripFE0F && r == 0xFE0F {
			continue
		}
		parts = append(parts, fmt.Sprintf("%x", r))
	}
	return strings.Join(parts, "-")
}

func fetchEmojiImage(cluster string) image.Image {
	keyFull := emojiCodepoints(cluster, false)
	if keyFull == "" {
		return nil
	}
	if cached, ok := emojiCache.Load(keyFull); ok {
		entry := cached.(emojiCacheEntry)
		if entry.missing {
			return nil
		}
		return entry.img
	}

	// Build candidate filenames (exact, then without FE0F variation selector).
	candidates := []string{keyFull}
	if keyNoVS := emojiCodepoints(cluster, true); keyNoVS != "" && keyNoVS != keyFull {
		candidates = append(candidates, keyNoVS)
	}

	cacheRoot := filepath.Join(os.TempDir(), emojiCacheDir)
	for _, code := range candidates {
		diskPath := filepath.Join(cacheRoot, code+".png")
		if raw, err := os.ReadFile(diskPath); err == nil {
			if img, err := png.Decode(bytes.NewReader(raw)); err == nil {
				emojiCache.Store(keyFull, emojiCacheEntry{img: img})
				return img
			}
		}
	}

	for _, code := range candidates {
		resp, err := emojiHTTPClient.Get(twemojiBaseURL + code + ".png")
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
		_ = resp.Body.Close()
		if readErr != nil || resp.StatusCode != http.StatusOK {
			continue
		}
		img, err := png.Decode(bytes.NewReader(body))
		if err != nil {
			continue
		}
		_ = os.MkdirAll(cacheRoot, 0o755)
		_ = os.WriteFile(filepath.Join(cacheRoot, code+".png"), body, 0o644)
		emojiCache.Store(keyFull, emojiCacheEntry{img: img})
		return img
	}

	emojiCache.Store(keyFull, emojiCacheEntry{missing: true})
	return nil
}

func emojiDrawSize(size, scaleX float64) (drawW, drawH float64) {
	if scaleX <= 0 {
		scaleX = 1.0
	}
	drawH = size * 0.92
	drawW = drawH / scaleX
	return drawW, drawH
}

// measureEmojiString measures text width including inline Twemoji sprite widths.
// When size <= 0, falls back to plain font measurement with no network/cache access.
func measureEmojiString(d *font.Drawer, s string, size, scaleX float64) float64 {
	if size <= 0 {
		return fixedToFloat(d.MeasureString(s))
	}
	segs := splitEmojiSegments(s)
	if len(segs) == 0 {
		return 0
	}
	emojiW, _ := emojiDrawSize(size, scaleX)
	var width float64
	for _, seg := range segs {
		if seg.isEmoji && fetchEmojiImage(seg.text) != nil {
			width += emojiW
			continue
		}
		width += fixedToFloat(d.MeasureString(seg.text))
	}
	return width
}

// drawEmojiString renders text and inline color emoji sprites onto dst.
// When drawEmojis is false (e.g. meme outline pass), emoji slots are skipped so they keep clean edges.
func drawEmojiString(dst *image.NRGBA, d *font.Drawer, s string, size, scaleX, x, baselineY float64, drawEmojis bool) {
	segs := splitEmojiSegments(s)
	if len(segs) == 0 {
		return
	}
	emojiW, emojiH := emojiDrawSize(size, scaleX)
	ascent := fixedToFloat(d.Face.Metrics().Ascent)
	emojiTop := int(math.Round(baselineY - ascent*0.88))
	yFixed := fixed.Int26_6(math.Round(baselineY * 64))

	curX := x
	for _, seg := range segs {
		if seg.isEmoji {
			if emojiImg := fetchEmojiImage(seg.text); emojiImg != nil {
				if drawEmojis {
					x0 := int(math.Round(curX))
					dstRect := image.Rect(x0, emojiTop, x0+int(math.Round(emojiW)), emojiTop+int(math.Round(emojiH)))
					draw.CatmullRom.Scale(dst, dstRect, emojiImg, emojiImg.Bounds(), draw.Over, nil)
				}
				curX += emojiW
				continue
			}
		}
		d.Dot = fixed.Point26_6{
			X: fixed.Int26_6(math.Round(curX * 64)),
			Y: yFixed,
		}
		d.DrawString(seg.text)
		curX += fixedToFloat(d.MeasureString(seg.text))
	}
}

// wrapWordsWithEmoji wraps words respecting both font glyph widths and inline emoji widths.
func wrapWordsWithEmoji(face font.Face, words []string, size, scaleX, maxWidth float64, allowBreakWord bool) ([][]string, bool) {
	d := &font.Drawer{Face: face}
	spaceWidth := fixedToFloat(d.MeasureString(" "))

	var lines [][]string
	var current []string
	var currentWidth float64

	for _, word := range words {
		wordWidth := measureEmojiString(d, word, size, scaleX)
		if wordWidth > maxWidth {
			if !allowBreakWord {
				return nil, false
			}
			if len(current) > 0 {
				lines = append(lines, current)
				current = nil
				currentWidth = 0
			}
			chunks := breakLongWordWithEmoji(d, word, size, scaleX, maxWidth)
			for _, ch := range chunks {
				lines = append(lines, []string{ch})
			}
			continue
		}

		if len(current) == 0 {
			current = []string{word}
			currentWidth = wordWidth
			continue
		}

		nextWidth := currentWidth + spaceWidth + wordWidth
		if nextWidth <= maxWidth {
			current = append(current, word)
			currentWidth = nextWidth
		} else {
			lines = append(lines, current)
			current = []string{word}
			currentWidth = wordWidth
		}
	}

	if len(current) > 0 {
		lines = append(lines, current)
	}
	return lines, true
}

func breakLongWordWithEmoji(d *font.Drawer, word string, size, scaleX, maxWidth float64) []string {
	var chunks []string
	var cur strings.Builder
	for _, seg := range splitEmojiSegments(word) {
		if seg.isEmoji {
			next := cur.String() + seg.text
			if cur.Len() > 0 && measureEmojiString(d, next, size, scaleX) > maxWidth {
				chunks = append(chunks, cur.String())
				cur.Reset()
			}
			cur.WriteString(seg.text)
			continue
		}
		for _, r := range seg.text {
			next := cur.String() + string(r)
			if cur.Len() > 0 && measureEmojiString(d, next, size, scaleX) > maxWidth {
				chunks = append(chunks, cur.String())
				cur.Reset()
			}
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		chunks = append(chunks, cur.String())
	}
	return chunks
}
