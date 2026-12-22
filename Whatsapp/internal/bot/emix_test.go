package bot

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/HugoSmits86/nativewebp"
)

func TestParseEmojiPair(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want1 string
		want2 string
		ok    bool
	}{
		{name: "plus separator", input: "😭+🔥", want1: "😭", want2: "🔥", ok: true},
		{name: "space separator", input: "😀 ❤️", want1: "😀", want2: "❤️", ok: true},
		{name: "no separator", input: "😂🔥", want1: "😂", want2: "🔥", ok: true},
		{name: "single emoji", input: "😂", ok: false},
		{name: "no emoji", input: "halo dunia", ok: false},
		{name: "empty", input: "   ", ok: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			a, b, ok := parseEmojiPair(tc.input)
			if ok != tc.ok {
				t.Fatalf("parseEmojiPair(%q) ok=%v, want %v", tc.input, ok, tc.ok)
			}
			if ok && (a != tc.want1 || b != tc.want2) {
				t.Fatalf("parseEmojiPair(%q) = (%q, %q), want (%q, %q)", tc.input, a, b, tc.want1, tc.want2)
			}
		})
	}
}

func TestGenerateEmojiMixSticker(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	webpBytes, err := generateEmojiMixSticker(ctx, "😭", "🔥")
	if err != nil {
		t.Fatalf("generateEmojiMixSticker() unexpected error: %v", err)
	}
	img, err := nativewebp.Decode(bytes.NewReader(webpBytes))
	if err != nil {
		t.Fatalf("nativewebp.Decode() unexpected error: %v", err)
	}
	if img.Bounds().Dx() != emixCanvasSize || img.Bounds().Dy() != emixCanvasSize {
		t.Fatalf("decoded size = %dx%d, want %dx%d", img.Bounds().Dx(), img.Bounds().Dy(), emixCanvasSize, emixCanvasSize)
	}
}
