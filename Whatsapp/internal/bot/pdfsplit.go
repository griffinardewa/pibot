package bot

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"go.mau.fi/whatsmeow/types/events"
)

const (
	pdfSplitDefaultFileName = "pibot-split.pdf"
	pdfSplitMaxInputBytes   = 25 << 20 // 25 MB
	pdfSplitMaxOutputBytes  = 50 << 20 // 50 MB
	pdfSplitMaxPages        = 200
)

func parsePDFSplitArgs(arg string) (pageSpec string, fileName string) {
	fields := strings.Fields(strings.TrimSpace(arg))
	if len(fields) == 0 {
		return "", ""
	}
	return fields[0], strings.Join(fields[1:], " ")
}

// splitPDFPages extracts the requested 1-based pages (e.g. "1", "1-3", "1,3-5") into a new PDF.
func splitPDFPages(ctx context.Context, pdfBytes []byte, pageSpec string) (outBytes []byte, selectedCount int, totalPages int, err error) {
	if len(pdfBytes) == 0 {
		return nil, 0, 0, fmt.Errorf("file PDF kosong")
	}
	if strings.TrimSpace(pageSpec) == "" {
		return nil, 0, 0, fmt.Errorf("tentukan halaman yang ingin diambil (contoh: 1-3 atau 1,3-5)")
	}

	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed

	total, err := api.PageCount(ctx, bytes.NewReader(pdfBytes), conf)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("gagal membaca PDF (pastikan PDF valid & tidak terkunci password): %w", err)
	}

	pages, err := parsePDFPageSpecLimit(pageSpec, total, pdfSplitMaxPages)
	if err != nil {
		return nil, 0, total, err
	}

	selected := make([]string, len(pages))
	for i, p := range pages {
		selected[i] = strconv.Itoa(p)
	}

	var out bytes.Buffer
	if err := api.Collect(ctx, bytes.NewReader(pdfBytes), &out, selected, conf); err != nil {
		return nil, 0, total, fmt.Errorf("gagal memisahkan halaman PDF: %w", err)
	}
	if out.Len() > pdfSplitMaxOutputBytes {
		return nil, 0, total, fmt.Errorf("ukuran PDF hasil melebihi batas 50 MB")
	}
	return out.Bytes(), len(pages), total, nil
}

func (s *Service) handlePDFSplit(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	docMsg := extractPDFDocumentMessage(evt.Message)
	if docMsg == nil {
		msg := applyPrefix("Kirim atau reply file PDF dengan perintah `.pdfsplit <halaman> [nama_file]`.\nContoh: `.pdfsplit 1-3` atau `.pdfsplit 1,3-5 berkas`", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	pageSpec, fileArg := parsePDFSplitArgs(arg)
	if pageSpec == "" {
		msg := applyPrefix("Masukkan nomor/rentang halaman yang ingin diambil.\nContoh: `.pdfsplit 1-3` atau `.pdfsplit 1,3-5`", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	if docMsg.GetFileLength() > pdfSplitMaxInputBytes {
		msg := applyPrefix("Ukuran PDF melebihi batas maksimal 25 MB.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	pdfBytes, err := s.downloadMedia(ctx, docMsg)
	if err != nil {
		s.log.Errorf("Failed to download PDF for pdfsplit: %v", err)
		msg := applyPrefix("Gagal mengunduh file PDF. Silakan coba lagi.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	outBytes, selectedCount, totalPages, err := splitPDFPages(ctx, pdfBytes, pageSpec)
	if err != nil {
		s.log.Warnf("PDF split failed: %v", err)
		msg := applyPrefix(fmt.Sprintf("Gagal memisahkan halaman PDF: %v", err), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	fileName := pdfSplitDefaultFileName
	if strings.TrimSpace(fileArg) != "" {
		fileName = sanitizePDFFileName(fileArg)
	}
	caption := applyPrefix(fmt.Sprintf("Berhasil mengambil %d dari %d halaman ke %s", selectedCount, totalPages, fileName), s.cfg.ReplyPrefix)
	if err := s.sendDocumentReply(ctx, evt, outBytes, "application/pdf", fileName, caption); err != nil {
		s.log.Errorf("Failed to send split PDF: %v", err)
		msg := applyPrefix("Gagal mengirim file PDF hasil. Silakan coba lagi.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}
	s.log.Infof("Sent split PDF %s (%d/%d pages, %d bytes) to %s", fileName, selectedCount, totalPages, len(outBytes), evt.Info.Chat.String())
}
