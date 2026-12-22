package bot

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/HugoSmits86/nativewebp"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"golang.org/x/image/draw"
	"google.golang.org/protobuf/proto"
)

const (
	emixBaseURL    = "https://emojik.vercel.app/s/"
	emixCacheDir   = "pibot-emix-cache"
	emixCanvasSize = 512
	emixTimeout    = 8 * time.Second
)

var (
	errEmojiMixNotFound = errors.New("kombinasi emoji tidak tersedia")
	emixCache           sync.Map
	emixHTTPClient      = &http.Client{Timeout: 5 * time.Second}
)

type emixCacheEntry struct {
	pngBytes []byte
	missing  bool
}

// parseEmojiPair extracts the first two emoji clusters from input.
// Supports ".mix 😭+🔥", ".mix 😀 ❤️", and ".mix 😂🔥".
func parseEmojiPair(input string) (string, string, bool) {
	cleaned := strings.ReplaceAll(input, "+", " ")
	var emojis []string
	for _, seg := range splitEmojiSegments(cleaned) {
		if seg.isEmoji {
			emojis = append(emojis, seg.text)
			if len(emojis) == 2 {
				return emojis[0], emojis[1], true
			}
		}
	}
	return "", "", false
}

func emixCacheKey(first, second string) string {
	a := emojiCodepoints(first, true)
	b := emojiCodepoints(second, true)
	if a > b {
		a, b = b, a
	}
	return a + "_" + b
}

func fetchEmojiMixPNG(ctx context.Context, first, second string) ([]byte, error) {
	canon := emixCacheKey(first, second)
	if cached, ok := emixCache.Load(canon); ok {
		entry := cached.(emixCacheEntry)
		if entry.missing {
			return nil, errEmojiMixNotFound
		}
		return entry.pngBytes, nil
	}

	cacheRoot := filepath.Join(os.TempDir(), emixCacheDir)
	diskPath := filepath.Join(cacheRoot, canon+".png")
	if raw, err := os.ReadFile(diskPath); err == nil && len(raw) > 0 {
		emixCache.Store(canon, emixCacheEntry{pngBytes: raw})
		return raw, nil
	}

	aNoVS := emojiCodepoints(first, true)
	bNoVS := emojiCodepoints(second, true)
	aFull := emojiCodepoints(first, false)
	bFull := emojiCodepoints(second, false)

	seen := make(map[string]struct{}, 4)
	var combos []string
	addCombo := func(x, y string) {
		if x == "" || y == "" {
			return
		}
		k := x + "_" + y
		if _, exists := seen[k]; exists {
			return
		}
		seen[k] = struct{}{}
		combos = append(combos, k)
	}
	addCombo(aNoVS, bNoVS)
	addCombo(bNoVS, aNoVS)
	addCombo(aFull, bFull)
	addCombo(bFull, aFull)

	sawNotFound := false
	var lastErr error
	for _, pair := range combos {
		url := emixBaseURL + pair + "?size=512"
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			lastErr = err
			continue
		}
		resp, err := emixHTTPClient.Do(req)
		if err != nil {
			lastErr = err
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()

		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest {
			sawNotFound = true
			continue
		}
		if readErr != nil || resp.StatusCode != http.StatusOK || len(body) == 0 {
			lastErr = fmt.Errorf("emoji kitchen HTTP %d", resp.StatusCode)
			continue
		}
		if _, err := png.DecodeConfig(bytes.NewReader(body)); err != nil {
			sawNotFound = true
			continue
		}

		_ = os.MkdirAll(cacheRoot, 0o755)
		_ = os.WriteFile(diskPath, body, 0o644)
		emixCache.Store(canon, emixCacheEntry{pngBytes: body})
		return body, nil
	}

	if sawNotFound && lastErr == nil {
		emixCache.Store(canon, emixCacheEntry{missing: true})
		return nil, errEmojiMixNotFound
	}
	if lastErr != nil {
		return nil, lastErr
	}
	return nil, errEmojiMixNotFound
}

func generateEmojiMixSticker(ctx context.Context, first, second string) ([]byte, error) {
	rawPNG, err := fetchEmojiMixPNG(ctx, first, second)
	if err != nil {
		return nil, err
	}
	src, err := png.Decode(bytes.NewReader(rawPNG))
	if err != nil {
		return nil, fmt.Errorf("decode emoji mix png: %w", err)
	}

	var canvas *image.NRGBA
	if src.Bounds().Dx() == emixCanvasSize && src.Bounds().Dy() == emixCanvasSize {
		canvas = image.NewNRGBA(image.Rect(0, 0, emixCanvasSize, emixCanvasSize))
		draw.Draw(canvas, canvas.Bounds(), src, src.Bounds().Min, draw.Src)
	} else {
		canvas = image.NewNRGBA(image.Rect(0, 0, emixCanvasSize, emixCanvasSize))
		draw.CatmullRom.Scale(canvas, canvas.Bounds(), src, src.Bounds(), draw.Src, nil)
	}

	var buf bytes.Buffer
	if err := nativewebp.Encode(&buf, canvas, nil); err != nil {
		return nil, fmt.Errorf("encode emoji mix webp: %w", err)
	}
	return withDefaultStickerEXIF(buf.Bytes())
}

func (s *Service) handleEmojiMix(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	first, second, ok := parseEmojiPair(arg)
	if !ok {
		msg := applyPrefix("Format: .mix <emoji1>+<emoji2>\nContoh: .mix 😭+🔥 atau .mix 😂🔥", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send mix usage reply: %v", err)
		}
		return
	}

	mixCtx, cancel := context.WithTimeout(ctx, emixTimeout)
	defer cancel()

	webpData, err := generateEmojiMixSticker(mixCtx, first, second)
	if err != nil {
		if errors.Is(err, errEmojiMixNotFound) {
			msg := applyPrefix(fmt.Sprintf("Kombinasi %s + %s belum tersedia. Coba pasangan emoji lain.", first, second), s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		s.log.Errorf("Failed to generate emoji mix sticker (%s + %s): %v", first, second, err)
		msg := applyPrefix("Gagal menggabungkan emoji. Coba lagi sebentar.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	webpData = s.applyStickerPackEXIF(webpData)
	resp, err := s.uploadMedia(ctx, webpData, whatsmeow.MediaImage)
	if err != nil {
		s.log.Errorf("Failed to upload emoji mix sticker: %v", err)
		msg := applyPrefix("Gagal mengunggah stiker mix emoji.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	stickerMsg := &waE2E.Message{
		StickerMessage: &waE2E.StickerMessage{
			Mimetype:      proto.String("image/webp"),
			Width:         proto.Uint32(emixCanvasSize),
			Height:        proto.Uint32(emixCanvasSize),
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
		s.log.Errorf("Failed to send emoji mix sticker: %v", err)
		return
	}
	s.log.Infof("Sent emoji mix sticker (%s+%s) to %s", first, second, evt.Info.Chat.String())
}
