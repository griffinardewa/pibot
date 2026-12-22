package bot

import (
	"bytes"
	"compress/zlib"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"

	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"

	"pibot/shared/core/control"
)

func TestImageToPDF_ValidPNGWithTransparency(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 120, 80))
	for y := range 80 {
		for x := range 120 {
			if x < 60 {
				img.Set(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
			} else {
				img.Set(x, y, color.NRGBA{R: 0, G: 0, B: 255, A: 128})
			}
		}
	}

	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("png.Encode failed: %v", err)
	}

	pdfBytes, err := imageToPDF(pngBuf.Bytes())
	if err != nil {
		t.Fatalf("imageToPDF returned error: %v", err)
	}

	pdfStr := string(pdfBytes)
	for _, want := range []string{
		"%PDF-1.4",
		"/Type /Catalog",
		"/Type /Page",
		"/MediaBox [0 0 200.000000 133.333333]",
		"/CropBox [0 0 200.000000 133.333333]",
		"q 200.000000 0 0 133.333333 0 0 cm /Im0 Do Q",
		"/Subtype /Image",
		"/Width 120",
		"/Height 80",
		"/Filter /FlateDecode",
		"xref",
		"%%EOF",
	} {
		if !strings.Contains(pdfStr, want) {
			t.Fatalf("generated PDF missing %q", want)
		}
	}
}

func TestPDFImageDocumentDetection(t *testing.T) {
	doc := &waE2E.DocumentMessage{Mimetype: proto.String("image/png"), FileName: proto.String("photo.png")}
	direct := &waE2E.Message{DocumentMessage: doc}
	if extractImageDocumentForPDF(direct) != doc {
		t.Fatal("image document not detected")
	}
	quoted := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{
		ContextInfo: &waE2E.ContextInfo{QuotedMessage: direct},
	}}
	if extractImageDocumentForPDF(quoted) != doc {
		t.Fatal("quoted image document not detected")
	}
	if extractImageDocumentForPDF(&waE2E.Message{DocumentMessage: &waE2E.DocumentMessage{
		Mimetype: proto.String("application/pdf"), FileName: proto.String("file.pdf"),
	}}) != nil {
		t.Fatal("PDF incorrectly detected as image")
	}
}

func TestPDFPreservesOriginalImageResolution(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4200, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 4200; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y * 60), B: 123, A: 255})
		}
	}
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, img); err != nil {
		t.Fatal(err)
	}
	page, err := preparePDFPageImage(pngData.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if page.imgW != 4200 || page.imgH != 4 || page.filter != "FlateDecode" {
		t.Fatalf("unexpected image dimensions or filter: %dx%d %s", page.imgW, page.imgH, page.filter)
	}
	reader, err := zlib.NewReader(bytes.NewReader(page.data))
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	rgb, err := io.ReadAll(reader)
	if err != nil {
		t.Fatal(err)
	}
	for y := 0; y < 4; y++ {
		for x := 0; x < 4200; x++ {
			i := (y*4200 + x) * 3
			want := img.NRGBAAt(x, y)
			if rgb[i] != want.R || rgb[i+1] != want.G || rgb[i+2] != want.B {
				t.Fatalf("pixel changed at %d,%d", x, y)
			}
		}
	}
}

func TestPDFEmbedsJPEGWithoutReencoding(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4200, 4))
	var original bytes.Buffer
	if err := jpeg.Encode(&original, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	page, err := preparePDFPageImage(original.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if page.imgW != 4200 || page.imgH != 4 || page.filter != "DCTDecode" || !bytes.Equal(page.data, original.Bytes()) {
		t.Fatal("JPEG was resized or reencoded")
	}
}

func TestLayoutExactImageBox(t *testing.T) {
	// 16:9 landscape
	lw, lh := layoutExactImageBox(1600, 900)
	if ratio := lw / lh; ratio < 1.77 || ratio > 1.79 {
		t.Fatalf("expected 16:9 ratio (~1.778), got %.4f (%.2f x %.2f)", ratio, lw, lh)
	}
	if lw > topdfMaxPagePoints+0.01 {
		t.Fatalf("width exceeded max page points: %.2f", lw)
	}

	// 1:1 square
	sw, sh := layoutExactImageBox(800, 800)
	if sw != sh {
		t.Fatalf("expected square page, got %.2f x %.2f", sw, sh)
	}

	// Tall mobile screenshot (9:20)
	pw, ph := layoutExactImageBox(1080, 2400)
	if ratio := ph / pw; ratio < 2.21 || ratio > 2.23 {
		t.Fatalf("expected 20:9 ratio (~2.222), got %.4f (%.2f x %.2f)", ratio, pw, ph)
	}
}

func TestImageToPDF_InvalidInputs(t *testing.T) {
	if _, err := imageToPDF(nil); err == nil {
		t.Fatal("expected error for empty image bytes")
	}
	if _, err := imageToPDF([]byte("not-an-image")); err == nil {
		t.Fatal("expected error for invalid image bytes")
	}
}

func TestSanitizePDFFileName(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", topdfDefaultFileName},
		{"   ", topdfDefaultFileName},
		{"tugas kuliah", "tugas_kuliah.pdf"},
		{"laporan.pdf", "laporan.pdf"},
		{"../../rahasia/struk belanja!.PDF", "struk_belanja.pdf"},
		{"///", topdfDefaultFileName},
	}

	for _, tc := range cases {
		if got := sanitizePDFFileName(tc.in); got != tc.want {
			t.Fatalf("sanitizePDFFileName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestToPDFRegisteredInCatalogAndRegistry(t *testing.T) {
	if key, ok := control.NormalizeFeatureKey("topdf"); !ok || key != "topdf" {
		t.Fatalf("NormalizeFeatureKey(topdf) = (%q, %v), want (topdf, true)", key, ok)
	}

	var svc Service
	specs := svc.commandSpecs()
	for _, cmd := range []string{".topdf", "/topdf", "topdf", ".img2pdf"} {
		spec, ok := findCommandSpec(cmd, specs)
		if !ok {
			t.Fatalf("findCommandSpec(%q) = false, want true", cmd)
		}
		if spec.FeatureKey != "topdf" || !spec.UsesMediaWorker {
			t.Fatalf("unexpected spec for %q: %+v", cmd, spec)
		}
	}
}

func makeTestPNG(w, h int, c color.NRGBA) []byte {
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func TestImagesToPDF_MultiPageMixedOrientation(t *testing.T) {
	p1 := makeTestPNG(160, 90, color.NRGBA{R: 255, G: 0, B: 0, A: 255}) // landscape
	p2 := makeTestPNG(90, 160, color.NRGBA{R: 0, G: 128, B: 0, A: 255}) // portrait

	pdfBytes, err := imagesToPDF([][]byte{p1, p2})
	if err != nil {
		t.Fatalf("imagesToPDF failed: %v", err)
	}
	pdfStr := string(pdfBytes)
	for _, want := range []string{
		"/Count 2",
		"/Kids [3 0 R 6 0 R]",
		"/MediaBox [0 0 200.000000 112.500000]",
		"/MediaBox [0 0 112.500000 200.000000]",
		"q 200.000000 0 0 112.500000 0 0 cm /Im0 Do Q",
		"q 112.500000 0 0 200.000000 0 0 cm /Im0 Do Q",
		"xref\n0 9",
		"%%EOF",
	} {
		if !strings.Contains(pdfStr, want) {
			t.Fatalf("multi-page PDF missing %q", want)
		}
	}
}

func TestAlbumImageCacheAndExtractQuotedAlbum(t *testing.T) {
	var svc Service
	chat := types.NewJID("628111111111", types.DefaultUserServer)
	albumID := "ALBUM123"

	// Record images out of order (index 2 then index 0 then index 1)
	for _, item := range []struct {
		idx int32
		url string
	}{
		{2, "https://example.com/2"},
		{0, "https://example.com/0"},
		{1, "https://example.com/1"},
	} {
		evt := &events.Message{
			Info: types.MessageInfo{
				MessageSource: types.MessageSource{Chat: chat},
			},
			Message: &waE2E.Message{
				ImageMessage: &waE2E.ImageMessage{URL: proto.String(item.url)},
				MessageContextInfo: &waE2E.MessageContextInfo{
					MessageAssociation: &waE2E.MessageAssociation{
						ParentMessageKey: &waCommon.MessageKey{ID: proto.String(albumID)},
						MessageIndex:     proto.Int32(item.idx),
					},
				},
			},
		}
		svc.recordAlbumImage(evt)
	}

	got := svc.albumCache.get(chat.String(), albumID)
	if len(got) != 3 {
		t.Fatalf("expected 3 cached album images, got %d", len(got))
	}
	if got[0].GetURL() != "https://example.com/0" || got[1].GetURL() != "https://example.com/1" || got[2].GetURL() != "https://example.com/2" {
		t.Fatalf("album images not sorted by MessageIndex: %v, %v, %v", got[0].GetURL(), got[1].GetURL(), got[2].GetURL())
	}

	replyToAlbum := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(".topdf"),
			ContextInfo: &waE2E.ContextInfo{
				StanzaID: proto.String(albumID),
				QuotedMessage: &waE2E.Message{
					AlbumMessage: &waE2E.AlbumMessage{
						ExpectedImageCount: proto.Uint32(3),
					},
				},
			},
		},
	}
	gotID, isAlbum := extractQuotedAlbumID(replyToAlbum)
	if !isAlbum || gotID != albumID {
		t.Fatalf("extractQuotedAlbumID = (%q, %v), want (%q, true)", gotID, isAlbum, albumID)
	}
}
