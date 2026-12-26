package bot

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestCompressAvatarJPEG(t *testing.T) {
	// Create a 400x300 non-square PNG to verify center-crop, resize, and compression.
	src := image.NewRGBA(image.Rect(0, 0, 400, 300))
	for y := 0; y < 300; y++ {
		for x := 0; x < 400; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8((x * 255) / 400), G: uint8((y * 255) / 300), B: 90, A: 255})
		}
	}
	var raw bytes.Buffer
	if err := png.Encode(&raw, src); err != nil {
		t.Fatalf("encode png: %v", err)
	}

	out, err := compressAvatarJPEG(raw.Bytes(), avatarTargetSize, avatarJPEGQuality)
	if err != nil {
		t.Fatalf("compressAvatarJPEG: %v", err)
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode compressed config: %v", err)
	}
	if format != "jpeg" {
		t.Fatalf("expected jpeg format, got %q", format)
	}
	if cfg.Width != avatarTargetSize || cfg.Height != avatarTargetSize {
		t.Fatalf("expected %dx%d, got %dx%d", avatarTargetSize, avatarTargetSize, cfg.Width, cfg.Height)
	}
	if len(out) > 8*1024 {
		t.Fatalf("expected compact avatar <= 8KB, got %d bytes", len(out))
	}
	t.Logf("compressed %d bytes PNG (400x300) -> %d bytes JPEG (%dx%d)", raw.Len(), len(out), cfg.Width, cfg.Height)
}

func TestInvalidateAvatar(t *testing.T) {
	svc := &Service{
		avatarCache: &CachedAvatar{Data: []byte("abc"), MimeType: "image/jpeg", Hash: "123"},
	}
	svc.InvalidateAvatar()
	if svc.avatarCache != nil {
		t.Fatal("expected avatarCache to be nil after InvalidateAvatar")
	}
}
