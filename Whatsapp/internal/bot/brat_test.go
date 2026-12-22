package bot

import (
	"bytes"
	"testing"

	"github.com/HugoSmits86/nativewebp"
)

func TestGenerateBratSticker(t *testing.T) {
	tests := []struct {
		name string
		text string
	}{
		{
			name: "short two words",
			text: "YEEUU KAMPUNK",
		},
		{
			name: "three lines justified",
			text: "suka suka aku lah",
		},
		{
			name: "longer multi-line",
			text: "mw marah tapi hati gw selembut sari roti tenonet tompel kelet",
		},
		{
			name: "very long single word",
			text: "supercalifragilisticexpialidocious",
		},
		{
			name: "with emoji sequences",
			text: "santai dulu 😂🔥🇮🇩👨‍💻",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			webpBytes, err := generateBratSticker(tc.text)
			if err != nil {
				t.Fatalf("generateBratSticker(%q) unexpected error: %v", tc.text, err)
			}
			img, err := nativewebp.Decode(bytes.NewReader(webpBytes))
			if err != nil {
				t.Fatalf("nativewebp.Decode() unexpected error: %v", err)
			}
			b := img.Bounds()
			if b.Dx() != bratCanvasSize || b.Dy() != bratCanvasSize {
				t.Fatalf("decoded size = %dx%d, want %dx%d", b.Dx(), b.Dy(), bratCanvasSize, bratCanvasSize)
			}
		})
	}
}

func TestGenerateBratStickerEmpty(t *testing.T) {
	if _, err := generateBratSticker("   "); err == nil {
		t.Fatal("generateBratSticker() expected error for blank input, got nil")
	}
}
