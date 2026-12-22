package bot

import (
	"bytes"
	"image"
	"image/color"
	"testing"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"go.mau.fi/whatsmeow/proto/waE2E"

	"pibot/shared/core/control"
)

func TestDeletePDFPages(t *testing.T) {
	input, err := imagesToPDF([][]byte{
		makeTestPNG(80, 80, color.NRGBA{R: 255, A: 255}),
		makeTestPNG(80, 80, color.NRGBA{G: 255, A: 255}),
		makeTestPNG(80, 80, color.NRGBA{B: 255, A: 255}),
	})
	if err != nil {
		t.Fatal(err)
	}
	out, removed, total, err := deletePDFPages(t.Context(), input, "2")
	if err != nil || removed != 1 || total != 3 {
		t.Fatalf("removed=%d total=%d err=%v", removed, total, err)
	}
	count, err := api.PageCount(t.Context(), bytes.NewReader(out), model.NewDefaultConfiguration())
	if err != nil || count != 2 {
		t.Fatalf("output pages=%d err=%v", count, err)
	}
	pages, _, err := renderPDFPagesToPNG(out, "1-2")
	if err != nil {
		t.Fatal(err)
	}
	for i, page := range pages {
		img, _, err := image.Decode(bytes.NewReader(page.pngBytes))
		if err != nil {
			t.Fatal(err)
		}
		r, g, b, _ := img.At(img.Bounds().Dx()/2, img.Bounds().Dy()/2).RGBA()
		if (i == 0 && (r < 50000 || g > 10000 || b > 10000)) ||
			(i == 1 && (b < 50000 || r > 10000 || g > 10000)) {
			t.Fatalf("unexpected remaining page %d color: %d %d %d", i+1, r, g, b)
		}
	}
	for _, spec := range []string{"", "0", "4", "1-3", "abc", "3-1"} {
		if _, _, _, err := deletePDFPages(t.Context(), input, spec); err == nil {
			t.Errorf("expected error for %q", spec)
		}
	}
}

func TestPDFDeleteSession(t *testing.T) {
	var store pendingPDFDeleteStore
	doc := &waE2E.DocumentMessage{}
	store.put("chat|sender", doc)
	session := store.get("chat|sender")
	if session == nil || session.doc != doc {
		t.Fatal("missing session")
	}
	store.put("chat|sender", doc)
	store.clear("chat|sender", session)
	if store.get("chat|sender") == nil {
		t.Fatal("older session cleared newer session")
	}
	store.clear("chat|sender", nil)
	if store.get("chat|sender") != nil {
		t.Fatal("session was not cleared")
	}
}

func TestPDFDeleteRegistered(t *testing.T) {
	if key, ok := control.NormalizeFeatureKey("pdfhapus"); !ok || key != "pdfhapus" {
		t.Fatal("pdfhapus missing from catalog")
	}
	var svc Service
	spec, ok := findCommandSpec(".pdfhapus", svc.commandSpecs())
	if !ok || spec.FeatureKey != "pdfhapus" || !spec.UsesMediaWorker {
		t.Fatal("pdfhapus missing from registry")
	}
}
