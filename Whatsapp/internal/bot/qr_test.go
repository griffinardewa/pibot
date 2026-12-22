package bot

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestGenerateAndDecodeQRCode(t *testing.T) {
	const want = "https://pibot.id/demo?ref=wa"

	pngBytes, err := generateQRCode(want)
	if err != nil {
		t.Fatalf("generateQRCode() unexpected error: %v", err)
	}
	if len(pngBytes) == 0 {
		t.Fatal("generateQRCode() returned empty bytes")
	}

	got, err := decodeQRCode(pngBytes)
	if err != nil {
		t.Fatalf("decodeQRCode() unexpected error: %v", err)
	}
	if got != want {
		t.Fatalf("decodeQRCode() = %q, want %q", got, want)
	}
}

func TestGenerateQRCodeEmpty(t *testing.T) {
	if _, err := generateQRCode("   "); err == nil {
		t.Fatal("generateQRCode() expected error for blank content, got nil")
	}
}

func TestDecodeQRCodeErrors(t *testing.T) {
	t.Run("empty bytes", func(t *testing.T) {
		if _, err := decodeQRCode(nil); err == nil {
			t.Fatal("expected error for empty bytes")
		}
	})

	t.Run("invalid image", func(t *testing.T) {
		if _, err := decodeQRCode([]byte("not an image")); err == nil {
			t.Fatal("expected error for invalid image bytes")
		}
	})

	t.Run("blank image without qr", func(t *testing.T) {
		img := image.NewRGBA(image.Rect(0, 0, 100, 100))
		for y := 0; y < 100; y++ {
			for x := 0; x < 100; x++ {
				img.Set(x, y, color.White)
			}
		}
		var buf bytes.Buffer
		if err := png.Encode(&buf, img); err != nil {
			t.Fatalf("png.Encode() failed: %v", err)
		}
		if _, err := decodeQRCode(buf.Bytes()); err == nil {
			t.Fatal("expected error for blank image without QR code")
		}
	})
}
