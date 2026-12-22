package bot

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/HugoSmits86/nativewebp"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestExtractStickerMessage(t *testing.T) {
	direct := &waE2E.StickerMessage{Mimetype: proto.String("image/webp")}
	quoted := &waE2E.StickerMessage{Mimetype: proto.String("image/webp")}

	tests := []struct {
		name string
		msg  *waE2E.Message
		want *waE2E.StickerMessage
	}{
		{
			name: "nil message",
			msg:  nil,
			want: nil,
		},
		{
			name: "direct sticker",
			msg:  &waE2E.Message{StickerMessage: direct},
			want: direct,
		},
		{
			name: "quoted sticker",
			msg: &waE2E.Message{
				ExtendedTextMessage: &waE2E.ExtendedTextMessage{
					Text: proto.String(".toimg"),
					ContextInfo: &waE2E.ContextInfo{
						QuotedMessage: &waE2E.Message{
							StickerMessage: quoted,
						},
					},
				},
			},
			want: quoted,
		},
		{
			name: "text without sticker",
			msg:  &waE2E.Message{Conversation: proto.String(".toimg")},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractStickerMessage(tc.msg); got != tc.want {
				t.Fatalf("extractStickerMessage() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestConvertStickerToPNG(t *testing.T) {
	webpBytes, err := generateBratSticker("tes toimg")
	if err != nil {
		t.Fatalf("generateBratSticker() unexpected error: %v", err)
	}

	pngBytes, err := convertStickerToPNG(webpBytes)
	if err != nil {
		t.Fatalf("convertStickerToPNG() unexpected error: %v", err)
	}

	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		t.Fatalf("png.Decode() unexpected error: %v", err)
	}
	b := img.Bounds()
	if b.Dx() != bratCanvasSize || b.Dy() != bratCanvasSize {
		t.Fatalf("decoded PNG size = %dx%d, want %dx%d", b.Dx(), b.Dy(), bratCanvasSize, bratCanvasSize)
	}
}

func TestConvertStickerToPNGErrors(t *testing.T) {
	if _, err := convertStickerToPNG(nil); err == nil {
		t.Fatal("expected error for empty webp bytes")
	}
	if _, err := convertStickerToPNG([]byte("not webp")); err == nil {
		t.Fatal("expected error for invalid webp bytes")
	}
}

func TestGenerateQCSticker(t *testing.T) {
	tests := []struct {
		name   string
		author string
		text   string
	}{
		{
			name:   "short quote",
			author: "Andi Pratama",
			text:   "Oke gas!",
		},
		{
			name:   "long multiline quote",
			author: "Budi",
			text:   "Hari ini lumayan padat, tapi semuanya tetap berjalan lancar sesuai rencana.",
		},
		{
			name:   "empty author fallback",
			author: "",
			text:   "Halo dunia",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			webpBytes, err := generateQCSticker(tc.author, tc.text)
			if err != nil {
				t.Fatalf("generateQCSticker() unexpected error: %v", err)
			}
			img, err := nativewebp.Decode(bytes.NewReader(webpBytes))
			if err != nil {
				t.Fatalf("nativewebp.Decode() unexpected error: %v", err)
			}
			b := img.Bounds()
			if b.Dx() != qcCanvasSize || b.Dy() != qcCanvasSize {
				t.Fatalf("decoded size = %dx%d, want %dx%d", b.Dx(), b.Dy(), qcCanvasSize, qcCanvasSize)
			}
		})
	}
}

func TestGenerateQCStickerEmpty(t *testing.T) {
	if _, err := generateQCSticker("Andi", "   "); err == nil {
		t.Fatal("expected error for blank quote text")
	}
}

func TestExtractInitials(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{name: "Andi Pratama", want: "AP"},
		{name: "Budi", want: "B"},
		{name: "   ", want: "P"},
	}
	for _, tc := range tests {
		if got := extractInitials(tc.name); got != tc.want {
			t.Fatalf("extractInitials(%q) = %q, want %q", tc.name, got, tc.want)
		}
	}
}
