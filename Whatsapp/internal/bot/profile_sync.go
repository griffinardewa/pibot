package bot

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"go.mau.fi/whatsmeow"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	avatarCacheTTL        = 5 * time.Minute
	avatarMissingCacheTTL = 1 * time.Minute
	avatarFetchTimeout    = 10 * time.Second
	avatarMaxInputBytes   = 512 * 1024 // 512 KB download cap before compression
	avatarMaxDimension    = 2048       // guard against oversized image bombs
	avatarTargetSize      = 96         // 96x96 px (crisp on 2x Retina for 34-48px avatars)
	avatarJPEGQuality     = 60         // typically ~1.5-4 KB per avatar
)

// CachedAvatar holds a compressed, RAM-only copy of the bot's own WhatsApp profile picture.
// Nothing is written to the database or disk.
type CachedAvatar struct {
	Data      []byte
	MimeType  string
	Hash      string
	Missing   bool
	ExpiresAt time.Time
}

var avatarHTTPClient = &http.Client{Timeout: avatarFetchTimeout}

// InvalidateAvatar drops the in-memory avatar cache immediately (e.g. when the WA photo changes or is deleted).
func (s *Service) InvalidateAvatar() {
	s.avatarMu.Lock()
	s.avatarCache = nil
	s.avatarMu.Unlock()
}

// GetAvatar returns the compressed WhatsApp profile photo of this bot from RAM or fetches it live.
// Returns (nil, false) when unlinked, offline, or when no WhatsApp profile photo is set.
func (s *Service) GetAvatar(ctx context.Context) (*CachedAvatar, bool) {
	if s.client == nil || s.client.Store == nil || s.client.Store.ID == nil || !s.client.IsConnected() {
		return nil, false
	}

	now := time.Now()
	s.avatarMu.RLock()
	cached := s.avatarCache
	s.avatarMu.RUnlock()
	if cached != nil && now.Before(cached.ExpiresAt) {
		if cached.Missing || len(cached.Data) == 0 {
			return nil, false
		}
		return cached, true
	}

	// Single-flight per bot session so concurrent dashboard requests don't stampede WhatsApp.
	s.avatarFetchMu.Lock()
	defer s.avatarFetchMu.Unlock()

	now = time.Now()
	s.avatarMu.RLock()
	cached = s.avatarCache
	s.avatarMu.RUnlock()
	if cached != nil && now.Before(cached.ExpiresAt) {
		if cached.Missing || len(cached.Data) == 0 {
			return nil, false
		}
		return cached, true
	}

	selfJID := s.client.Store.ID.ToNonAD()
	if selfJID.IsEmpty() {
		return nil, false
	}

	fetchCtx, cancel := context.WithTimeout(ctx, avatarFetchTimeout+3*time.Second)
	defer cancel()

	setMissing := func() (*CachedAvatar, bool) {
		s.avatarMu.Lock()
		s.avatarCache = &CachedAvatar{Missing: true, ExpiresAt: time.Now().Add(avatarMissingCacheTTL)}
		s.avatarMu.Unlock()
		return nil, false
	}

	info, err := s.client.GetProfilePictureInfo(fetchCtx, selfJID, &whatsmeow.GetProfilePictureParams{
		Preview: true,
	})
	if err != nil {
		if errors.Is(err, whatsmeow.ErrProfilePictureNotSet) || errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized) {
			return setMissing()
		}
		s.log.Warnf("GetProfilePictureInfo failed: %v", err)
		return nil, false
	}
	if info == nil || strings.TrimSpace(info.URL) == "" {
		return setMissing()
	}

	parsed, err := url.Parse(strings.TrimSpace(info.URL))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" {
		s.log.Warnf("Skipping bot avatar with invalid URL scheme")
		return nil, false
	}

	req, err := http.NewRequestWithContext(fetchCtx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, false
	}
	resp, err := avatarHTTPClient.Do(req)
	if err != nil {
		s.log.Warnf("Download bot avatar failed: %v", err)
		return nil, false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
		return setMissing()
	}
	if resp.StatusCode != http.StatusOK {
		s.log.Warnf("Download bot avatar returned HTTP %d", resp.StatusCode)
		return nil, false
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, avatarMaxInputBytes+1))
	if err != nil || len(raw) == 0 || len(raw) > avatarMaxInputBytes {
		s.log.Warnf("Bot avatar payload rejected (len=%d, err=%v)", len(raw), err)
		return nil, false
	}

	compressed, err := compressAvatarJPEG(raw, avatarTargetSize, avatarJPEGQuality)
	if err != nil {
		s.log.Warnf("Compress bot avatar failed: %v", err)
		return nil, false
	}

	sum := sha256.Sum256(compressed)
	entry := &CachedAvatar{
		Data:      compressed,
		MimeType:  "image/jpeg",
		Hash:      hex.EncodeToString(sum[:6]),
		ExpiresAt: time.Now().Add(avatarCacheTTL),
	}
	s.avatarMu.Lock()
	s.avatarCache = entry
	s.avatarMu.Unlock()
	return entry, true
}

// compressAvatarJPEG center-crops an image to a square, shrinks it to at most maxSize x maxSize,
// and re-encodes it as a compact JPEG so server memory and bandwidth stay minimal.
func compressAvatarJPEG(raw []byte, maxSize, quality int) ([]byte, error) {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image config: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > avatarMaxDimension || cfg.Height > avatarMaxDimension {
		return nil, fmt.Errorf("invalid image dimensions: %dx%d", cfg.Width, cfg.Height)
	}

	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}

	bounds := src.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	side := min(w, h)
	srcRect := image.Rect(
		bounds.Min.X+(w-side)/2,
		bounds.Min.Y+(h-side)/2,
		bounds.Min.X+(w-side)/2+side,
		bounds.Min.Y+(h-side)/2+side,
	)

	dstSize := min(side, maxSize)
	dst := image.NewRGBA(image.Rect(0, 0, dstSize, dstSize))
	draw.BiLinear.Scale(dst, dst.Bounds(), src, srcRect, draw.Src, nil)

	var out bytes.Buffer
	if err := jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality}); err != nil {
		return nil, fmt.Errorf("encode jpeg: %w", err)
	}
	return out.Bytes(), nil
}
