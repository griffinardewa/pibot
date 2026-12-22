package bot

import (
	"bytes"
	"image/color"
	"image/png"
	"testing"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"

	"pibot/shared/core/control"
)

func TestParsePDFPageSpec(t *testing.T) {
	pages, err := parsePDFPageSpec("", 15)
	if err != nil || len(pages) != pdftoimgMaxPages || pages[0] != 1 || pages[9] != 10 {
		t.Fatalf("empty spec = (%v, %v), want 1..10", pages, err)
	}

	pages, err = parsePDFPageSpec("1, 3-5, 3", 8)
	if err != nil {
		t.Fatalf("valid spec returned error: %v", err)
	}
	want := []int{1, 3, 4, 5}
	if len(pages) != len(want) {
		t.Fatalf("got %v, want %v", pages, want)
	}
	for i := range want {
		if pages[i] != want[i] {
			t.Fatalf("got %v, want %v", pages, want)
		}
	}

	if _, err := parsePDFPageSpec("9", 5); err == nil {
		t.Fatal("expected out-of-range error")
	}
	if _, err := parsePDFPageSpec("1-11", 20); err == nil {
		t.Fatal("expected max pages error")
	}
	if _, err := parsePDFPageSpec("5-2", 10); err == nil {
		t.Fatal("expected reversed range error")
	}
}

func TestIsPDFDocument(t *testing.T) {
	if !isPDFDocument(&waE2E.DocumentMessage{Mimetype: proto.String("application/pdf")}) {
		t.Fatal("expected application/pdf to be recognized")
	}
	if !isPDFDocument(&waE2E.DocumentMessage{FileName: proto.String("berkas.PDF")}) {
		t.Fatal("expected .PDF filename to be recognized")
	}
	if isPDFDocument(&waE2E.DocumentMessage{Mimetype: proto.String("image/png"), FileName: proto.String("foto.png")}) {
		t.Fatal("expected PNG document not to be recognized as PDF")
	}
}

func TestRenderPDFPagesToPNG_RoundTrip(t *testing.T) {
	p1 := makeTestPNG(120, 80, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	p2 := makeTestPNG(80, 120, color.NRGBA{R: 0, G: 0, B: 255, A: 255})
	pdfBytes, err := imagesToPDF([][]byte{p1, p2})
	if err != nil {
		t.Fatalf("imagesToPDF failed: %v", err)
	}

	rendered, total, err := renderPDFPagesToPNG(pdfBytes, "2")
	if err != nil {
		t.Fatalf("renderPDFPagesToPNG failed: %v", err)
	}
	if total != 2 || len(rendered) != 1 || rendered[0].pageNumber != 2 {
		t.Fatalf("unexpected render result: total=%d len=%d", total, len(rendered))
	}

	img, err := png.Decode(bytes.NewReader(rendered[0].pngBytes))
	if err != nil {
		t.Fatalf("rendered bytes are not valid PNG: %v", err)
	}
	if img.Bounds().Dx() <= 0 || img.Bounds().Dy() <= 0 {
		t.Fatalf("invalid rendered PNG dimensions: %v", img.Bounds())
	}
}

func TestPDFToImgRegisteredInCatalogAndRegistry(t *testing.T) {
	if key, ok := control.NormalizeFeatureKey("pdftoimg"); !ok || key != "pdftoimg" {
		t.Fatalf("NormalizeFeatureKey(pdftoimg) = (%q, %v), want (pdftoimg, true)", key, ok)
	}

	var svc Service
	specs := svc.commandSpecs()
	for _, cmd := range []string{".pdftoimg", "/pdftoimg", "pdftoimg", ".pdf2img"} {
		spec, ok := findCommandSpec(cmd, specs)
		if !ok {
			t.Fatalf("findCommandSpec(%q) = false, want true", cmd)
		}
		if spec.FeatureKey != "pdftoimg" || !spec.UsesMediaWorker {
			t.Fatalf("unexpected spec for %q: %+v", cmd, spec)
		}
	}
}

func TestBuildAlbumMessages(t *testing.T) {
	hdr := buildAlbumHeaderMessage(4, nil)
	if hdr.GetAlbumMessage() == nil || hdr.GetAlbumMessage().GetExpectedImageCount() != 4 {
		t.Fatalf("unexpected album header: %+v", hdr.GetAlbumMessage())
	}

	child := buildAlbumChildImageMessage("628111@s.whatsapp.net", "ALBUM_ID_1", 2, whatsmeow.UploadResponse{
		URL:        "https://mmg.whatsapp.net/test",
		DirectPath: "/v/test",
		FileLength: 1234,
	})
	if child.GetImageMessage() == nil || child.GetImageMessage().GetMimetype() != "image/png" {
		t.Fatalf("unexpected child image message: %+v", child.GetImageMessage())
	}
	assoc := child.GetMessageContextInfo().GetMessageAssociation()
	if assoc == nil || assoc.GetAssociationType() != waE2E.MessageAssociation_MEDIA_ALBUM ||
		assoc.GetParentMessageKey().GetID() != "ALBUM_ID_1" || assoc.GetMessageIndex() != 2 {
		t.Fatalf("unexpected album association: %+v", assoc)
	}
}
