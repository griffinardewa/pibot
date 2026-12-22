package bot

import (
	"image/color"
	"testing"

	"pibot/shared/core/control"
)

func TestParsePDFSplitArgs(t *testing.T) {
	spec, name := parsePDFSplitArgs("1-3,5 berkas tugas")
	if spec != "1-3,5" || name != "berkas tugas" {
		t.Fatalf("parsePDFSplitArgs = (%q, %q), want (1-3,5, berkas tugas)", spec, name)
	}
	spec, name = parsePDFSplitArgs("2")
	if spec != "2" || name != "" {
		t.Fatalf("parsePDFSplitArgs = (%q, %q), want (2, empty)", spec, name)
	}
}

func TestSplitPDFPages(t *testing.T) {
	p1 := makeTestPNG(100, 100, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
	p2 := makeTestPNG(100, 100, color.NRGBA{R: 0, G: 255, B: 0, A: 255})
	p3 := makeTestPNG(100, 100, color.NRGBA{R: 0, G: 0, B: 255, A: 255})

	pdfBytes, err := imagesToPDF([][]byte{p1, p2, p3})
	if err != nil {
		t.Fatalf("imagesToPDF failed: %v", err)
	}

	outBytes, selected, total, err := splitPDFPages(t.Context(), pdfBytes, "1,3")
	if err != nil {
		t.Fatalf("splitPDFPages failed: %v", err)
	}
	if selected != 2 || total != 3 {
		t.Fatalf("splitPDFPages counts = (%d, %d), want (2, 3)", selected, total)
	}

	_, outTotal, err := renderPDFPagesToPNG(outBytes, "1-2")
	if err != nil || outTotal != 2 {
		t.Fatalf("expected 2 pages in split PDF, got total=%d err=%v", outTotal, err)
	}

	if _, _, _, err := splitPDFPages(t.Context(), pdfBytes, "5"); err == nil {
		t.Fatal("expected error for out-of-range page")
	}
	if _, _, _, err := splitPDFPages(t.Context(), pdfBytes, ""); err == nil {
		t.Fatal("expected error for empty page spec")
	}
}

func TestPDFSplitRegisteredInCatalogAndRegistry(t *testing.T) {
	if key, ok := control.NormalizeFeatureKey("pdfsplit"); !ok || key != "pdfsplit" {
		t.Fatalf("NormalizeFeatureKey(pdfsplit) = (%q, %v), want (pdfsplit, true)", key, ok)
	}

	var svc Service
	specs := svc.commandSpecs()
	for _, cmd := range []string{".pdfsplit", "/pdfsplit", "pdfsplit", ".splitpdf"} {
		spec, ok := findCommandSpec(cmd, specs)
		if !ok {
			t.Fatalf("findCommandSpec(%q) = false, want true", cmd)
		}
		if spec.FeatureKey != "pdfsplit" || !spec.UsesMediaWorker {
			t.Fatalf("unexpected spec for %q: %+v", cmd, spec)
		}
	}
}
