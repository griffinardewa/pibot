package bot

import (
	"image/color"
	"sync/atomic"
	"testing"
	"time"

	"pibot/shared/core/control"
)

func TestMergePDFs(t *testing.T) {
	pdf1, err := imageToPDF(makeTestPNG(120, 80, color.NRGBA{R: 255, G: 0, B: 0, A: 255}))
	if err != nil {
		t.Fatalf("imageToPDF #1 failed: %v", err)
	}
	pdf2, err := imageToPDF(makeTestPNG(80, 120, color.NRGBA{R: 0, G: 0, B: 255, A: 255}))
	if err != nil {
		t.Fatalf("imageToPDF #2 failed: %v", err)
	}

	merged, err := mergePDFs(t.Context(), [][]byte{pdf1, pdf2})
	if err != nil {
		t.Fatalf("mergePDFs failed: %v", err)
	}

	pages, total, err := renderPDFPagesToPNG(merged, "1-2")
	if err != nil {
		t.Fatalf("renderPDFPagesToPNG on merged PDF failed: %v", err)
	}
	if total != 2 || len(pages) != 2 {
		t.Fatalf("expected 2 pages in merged PDF, got total=%d rendered=%d", total, len(pages))
	}

	if _, err := mergePDFs(t.Context(), [][]byte{pdf1}); err == nil {
		t.Fatal("expected error when merging fewer than 2 PDFs")
	}
}

func TestPendingPDFMergeStoreLifecycleAndDebounce(t *testing.T) {
	var st pendingPDFMergeStore
	key := "chat@s.whatsapp.net|user@s.whatsapp.net"
	st.start(key, "lamaran")

	var fired atomic.Int32
	var lastCount atomic.Int32

	_, seq1, ok1, lim1 := st.addPDF(key, []byte("%PDF-1.4\n"))
	if !ok1 || lim1 {
		t.Fatalf("addPDF #1 failed: ok=%v lim=%v", ok1, lim1)
	}
	st.scheduleSummary(key, seq1, 40*time.Millisecond, func(c int) {
		fired.Add(1)
		lastCount.Store(int32(c))
	})

	time.Sleep(15 * time.Millisecond)
	_, seq2, ok2, lim2 := st.addPDF(key, []byte("%PDF-1.4\n"))
	if !ok2 || lim2 {
		t.Fatalf("addPDF #2 failed: ok=%v lim=%v", ok2, lim2)
	}
	st.scheduleSummary(key, seq2, 40*time.Millisecond, func(c int) {
		fired.Add(1)
		lastCount.Store(int32(c))
	})

	time.Sleep(80 * time.Millisecond)
	if fired.Load() != 1 || lastCount.Load() != 2 {
		t.Fatalf("expected summary callback once with count=2, got fired=%d count=%d", fired.Load(), lastCount.Load())
	}

	sess, ok := st.take(key)
	if !ok || len(sess.pdfs) != 2 || sess.fileName != "lamaran" {
		t.Fatalf("take = (%+v, %v), want 2 PDFs and fileName lamaran", sess, ok)
	}
	if st.has(key) {
		t.Fatal("expected session removed after take")
	}
}

func TestPDFMergeRegisteredInCatalogAndRegistry(t *testing.T) {
	if key, ok := control.NormalizeFeatureKey("pdfmerge"); !ok || key != "pdfmerge" {
		t.Fatalf("NormalizeFeatureKey(pdfmerge) = (%q, %v), want (pdfmerge, true)", key, ok)
	}

	var svc Service
	specs := svc.commandSpecs()
	for _, cmd := range []string{".pdfmerge", "/pdfmerge", "pdfmerge", ".mergepdf"} {
		spec, ok := findCommandSpec(cmd, specs)
		if !ok {
			t.Fatalf("findCommandSpec(%q) = false, want true", cmd)
		}
		if spec.FeatureKey != "pdfmerge" || !spec.UsesMediaWorker {
			t.Fatalf("unexpected spec for %q: %+v", cmd, spec)
		}
	}
}
