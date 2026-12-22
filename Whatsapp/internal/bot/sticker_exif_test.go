package bot

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"testing"

	"github.com/HugoSmits86/nativewebp"
	"golang.org/x/image/webp"
)

func TestStickerEXIFInjectionAndDecode(t *testing.T) {
	webpBytes, err := generateBratSticker("test sticker")
	if err != nil {
		t.Fatalf("generateBratSticker() unexpected error: %v", err)
	}

	if _, err := nativewebp.Decode(bytes.NewReader(webpBytes)); err != nil {
		t.Fatalf("nativewebp.Decode() failed after EXIF injection: %v", err)
	}
	if _, err := webp.Decode(bytes.NewReader(webpBytes)); err != nil {
		t.Fatalf("golang.org/x/image/webp.Decode() failed after EXIF injection: %v", err)
	}

	chunks, err := parseWebPChunks(webpBytes)
	if err != nil {
		t.Fatalf("parseWebPChunks() failed: %v", err)
	}
	if len(chunks) < 3 {
		t.Fatalf("expected at least 3 chunks (VP8X, image, EXIF), got %d", len(chunks))
	}
	if string(chunks[0].id[:]) != "VP8X" {
		t.Fatalf("first chunk = %q, want VP8X", string(chunks[0].id[:]))
	}
	if chunks[0].data[0]&0x08 == 0 {
		t.Fatal("expected VP8X EXIF flag (0x08) to be set")
	}

	var exifData []byte
	for _, ch := range chunks {
		if string(ch.id[:]) == "EXIF" {
			exifData = ch.data
		}
	}
	if len(exifData) <= 22 {
		t.Fatalf("EXIF chunk missing or too short: %d bytes", len(exifData))
	}

	var meta stickerPackMetadata
	if err := json.Unmarshal(exifData[22:], &meta); err != nil {
		t.Fatalf("json.Unmarshal(EXIF) failed: %v", err)
	}
	if meta.PackName != defaultStickerPackName {
		t.Fatalf("PackName = %q, want %q", meta.PackName, defaultStickerPackName)
	}
	if meta.PackPublisher != defaultStickerPackPublisher {
		t.Fatalf("PackPublisher = %q, want %q", meta.PackPublisher, defaultStickerPackPublisher)
	}
}

func TestInjectStickerPackEXIFPreservesVP8XFlags(t *testing.T) {
	vp8x := make([]byte, 10)
	vp8x[0] = 0x02 // Animation bit
	binary.LittleEndian.PutUint16(vp8x[4:6], 511)
	binary.LittleEndian.PutUint16(vp8x[7:9], 511)

	raw := encodeWebPChunks([]webpChunk{
		{id: [4]byte{'V', 'P', '8', 'X'}, data: vp8x},
		{id: [4]byte{'A', 'N', 'I', 'M'}, data: make([]byte, 6)},
		{id: [4]byte{'E', 'X', 'I', 'F'}, data: []byte("old-exif")},
	})

	out, err := withDefaultStickerEXIF(raw)
	if err != nil {
		t.Fatalf("withDefaultStickerEXIF() error: %v", err)
	}

	chunks, err := parseWebPChunks(out)
	if err != nil {
		t.Fatalf("parseWebPChunks() error: %v", err)
	}
	if chunks[0].data[0]&0x0A != 0x0A {
		t.Fatalf("expected VP8X flags 0x0A (ANIM+EXIF), got 0x%02x", chunks[0].data[0])
	}
	exifCount := 0
	for _, ch := range chunks {
		if string(ch.id[:]) == "EXIF" {
			exifCount++
		}
	}
	if exifCount != 1 {
		t.Fatalf("expected 1 EXIF chunk, got %d", exifCount)
	}
}
