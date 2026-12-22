package bot

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
)

const pdfDeleteSessionTTL = 10 * time.Minute

type pendingPDFDelete struct {
	doc       *waE2E.DocumentMessage
	expiresAt time.Time
}

type pendingPDFDeleteStore struct {
	mu    sync.Mutex
	items map[string]*pendingPDFDelete
}

func (s *pendingPDFDeleteStore) put(key string, doc *waE2E.DocumentMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if s.items == nil {
		s.items = make(map[string]*pendingPDFDelete)
	}
	for k, item := range s.items {
		if !now.Before(item.expiresAt) {
			delete(s.items, k)
		}
	}
	s.items[key] = &pendingPDFDelete{doc: doc, expiresAt: now.Add(pdfDeleteSessionTTL)}
}

func (s *pendingPDFDeleteStore) get(key string) *pendingPDFDelete {
	s.mu.Lock()
	defer s.mu.Unlock()
	item := s.items[key]
	if item != nil && !time.Now().Before(item.expiresAt) {
		delete(s.items, key)
		return nil
	}
	return item
}

func (s *pendingPDFDeleteStore) clear(key string, expected *pendingPDFDelete) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if expected == nil || s.items[key] == expected {
		delete(s.items, key)
	}
}

// deletePDFPages removes selected pages without rasterizing the remaining pages.
func deletePDFPages(ctx context.Context, data []byte, spec string) ([]byte, int, int, error) {
	if len(data) == 0 {
		return nil, 0, 0, fmt.Errorf("file PDF kosong")
	}
	if strings.TrimSpace(spec) == "" {
		return nil, 0, 0, fmt.Errorf("pilih halaman, contoh 2,4-6")
	}
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	total, err := api.PageCount(ctx, bytes.NewReader(data), conf)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("gagal membaca PDF, pastikan file valid dan tidak terkunci")
	}
	pages, err := parsePDFPageSpecLimit(spec, total, pdfSplitMaxPages)
	if err != nil {
		return nil, 0, total, err
	}
	if len(pages) >= total {
		return nil, 0, total, fmt.Errorf("minimal satu halaman harus tersisa")
	}
	selected := make([]string, len(pages))
	for i, page := range pages {
		selected[i] = strconv.Itoa(page)
	}
	var out bytes.Buffer
	if err := api.RemovePages(ctx, bytes.NewReader(data), &out, selected, conf); err != nil {
		return nil, 0, total, fmt.Errorf("gagal menghapus halaman PDF: %w", err)
	}
	if out.Len() > pdfSplitMaxOutputBytes {
		return nil, 0, total, fmt.Errorf("ukuran PDF hasil melebihi batas 50 MB")
	}
	return out.Bytes(), len(pages), total, nil
}

func (s *Service) handlePDFDelete(ctx context.Context, evt *events.Message, arg string) {
	key := pendingPDFMergeKey(evt)
	qctx := quoteContext(evt)
	reply := func(text string) {
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(text, s.cfg.ReplyPrefix), qctx))
	}
	spec := strings.TrimSpace(arg)
	if strings.EqualFold(spec, "batal") || strings.EqualFold(spec, "cancel") {
		s.pendingPDFDelete.clear(key, nil)
		reply("Sesi hapus halaman dibatalkan.")
		return
	}
	doc := extractPDFDocumentMessage(evt.Message)
	var pending *pendingPDFDelete
	if doc == nil {
		pending = s.pendingPDFDelete.get(key)
		if pending != nil {
			doc = pending.doc
		}
	}
	if doc == nil {
		reply("Kirim atau reply PDF dengan `.pdfhapus 2,4-6`. Angka adalah halaman yang ingin dihapus.")
		return
	}
	if doc.GetFileLength() > pdfSplitMaxInputBytes {
		reply("Ukuran PDF melebihi batas 25 MB.")
		return
	}
	if spec == "" {
		s.pendingPDFDelete.put(key, doc)
		reply("PDF diterima. Balas dengan `.pdfhapus 2,4-6` untuk menghapus halaman 2 dan 4 sampai 6. Ketik `.pdfhapus batal` untuk membatalkan.")
		return
	}
	data, err := s.downloadMedia(ctx, doc)
	if err != nil {
		s.log.Errorf("Failed to download PDF for pdfhapus: %v", err)
		reply("Gagal mengunduh PDF. Silakan coba lagi.")
		return
	}
	out, removed, total, err := deletePDFPages(ctx, data, spec)
	if err != nil {
		reply(fmt.Sprintf("Gagal menghapus halaman: %v. Contoh: `.pdfhapus 2,4-6`.", err))
		return
	}
	caption := applyPrefix(fmt.Sprintf("Berhasil menghapus %d dari %d halaman. Tersisa %d halaman.", removed, total, total-removed), s.cfg.ReplyPrefix)
	if err := s.sendDocumentReply(ctx, evt, out, "application/pdf", "pibot-dihapus.pdf", caption); err != nil {
		s.log.Errorf("Failed to send PDF delete result: %v", err)
		reply("Gagal mengirim hasil PDF. Silakan coba lagi.")
		return
	}
	if pending != nil {
		s.pendingPDFDelete.clear(key, pending)
	}
}
