package bot

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/HugoSmits86/nativewebp"
)

func TestParseMemeTexts(t *testing.T) {
	tests := []struct {
		name       string
		input      string
		wantTop    string
		wantBottom string
	}{
		{
			name:       "top and bottom",
			input:      "aku : pas senin",
			wantTop:    "AKU",
			wantBottom: "PAS SENIN",
		},
		{
			name:       "single text defaults to bottom",
			input:      "mantap jiwa",
			wantTop:    "",
			wantBottom: "MANTAP JIWA",
		},
		{
			name:       "top only with trailing colon",
			input:      "teks atas : ",
			wantTop:    "TEKS ATAS",
			wantBottom: "",
		},
		{
			name:       "empty",
			input:      "   ",
			wantTop:    "",
			wantBottom: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			gotTop, gotBottom := parseMemeTexts(tc.input)
			if gotTop != tc.wantTop || gotBottom != tc.wantBottom {
				t.Fatalf("parseMemeTexts(%q) = (%q, %q), want (%q, %q)", tc.input, gotTop, gotBottom, tc.wantTop, tc.wantBottom)
			}
		})
	}
}

func TestRenderMemeImage(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			src.Set(x, y, color.RGBA{R: 40, G: 110, B: 180, A: 255})
		}
	}
	var srcBuf bytes.Buffer
	if err := png.Encode(&srcBuf, src); err != nil {
		t.Fatalf("png.Encode() failed: %v", err)
	}

	outBytes, err := renderMemeImage(srcBuf.Bytes(), "KETIKA CODING", "LULUS SEMUA TEST")
	if err != nil {
		t.Fatalf("renderMemeImage() unexpected error: %v", err)
	}

	outImg, err := png.Decode(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("png.Decode() unexpected error: %v", err)
	}
	if outImg.Bounds().Dx() != 640 || outImg.Bounds().Dy() != 480 {
		t.Fatalf("output size = %dx%d, want 640x480", outImg.Bounds().Dx(), outImg.Bounds().Dy())
	}

	webpBytes, err := renderMemeSticker(srcBuf.Bytes(), "ATAS", "BAWAH")
	if err != nil {
		t.Fatalf("renderMemeSticker() unexpected error: %v", err)
	}
	stickerImg, err := nativewebp.Decode(bytes.NewReader(webpBytes))
	if err != nil {
		t.Fatalf("nativewebp.Decode() unexpected error: %v", err)
	}
	if stickerImg.Bounds().Dx() != 512 || stickerImg.Bounds().Dy() != 512 {
		t.Fatalf("sticker size = %dx%d, want 512x512", stickerImg.Bounds().Dx(), stickerImg.Bounds().Dy())
	}
}

func TestRenderMemeImageErrors(t *testing.T) {
	if _, err := renderMemeImage(nil, "TOP", ""); err == nil {
		t.Fatal("expected error for empty image")
	}
	if _, err := renderMemeImage([]byte("not an image"), "TOP", ""); err == nil {
		t.Fatal("expected error for invalid image")
	}
	if _, err := renderMemeImage([]byte("png"), "", ""); err == nil {
		t.Fatal("expected error for empty meme text")
	}
}
