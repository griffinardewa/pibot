package bot

import (
	"bytes"
	"context"
	"fmt"
	"image/png"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waCommon"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const (
	pdftoimgMaxPages      = 10
	pdftoimgRenderDPI     = 150
	pdftoimgMaxInputBytes = 25 << 20 // 25 MB
)

var (
	pdfiumPoolOnce sync.Once
	pdfiumPoolInst pdfium.Pool
	pdfiumPoolErr  error
)

func getPDFiumPool() (pdfium.Pool, error) {
	pdfiumPoolOnce.Do(func() {
		// shortcut: MaxIdle 0 releases the WASM instance after every render to avoid permanent idle RAM;
		// upgrade path for high PDF traffic is native pdftoppm/Poppler subprocess.
		pdfiumPoolInst, pdfiumPoolErr = webassembly.Init(webassembly.Config{
			MinIdle:  0,
			MaxIdle:  0,
			MaxTotal: 1,
		})
	})
	return pdfiumPoolInst, pdfiumPoolErr
}

type renderedPDFPage struct {
	pageNumber int
	pngBytes   []byte
}

func isPDFDocument(doc *waE2E.DocumentMessage) bool {
	if doc == nil {
		return false
	}
	mime := strings.ToLower(strings.TrimSpace(doc.GetMimetype()))
	if mime == "application/pdf" {
		return true
	}
	name := strings.ToLower(strings.TrimSpace(doc.GetFileName()))
	return strings.HasSuffix(name, ".pdf")
}

func extractPDFDocumentMessage(msg *waE2E.Message) *waE2E.DocumentMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	if doc := msg.GetDocumentMessage(); isPDFDocument(doc) {
		return doc
	}
	if quoted := extractQuotedMessage(msg); quoted != nil {
		if doc := quoted.GetDocumentMessage(); isPDFDocument(doc) {
			return doc
		}
	}
	return nil
}

// parsePDFPageSpec parses a 1-based page specification like "1", "1-3", or "1,3-5".
// When spec is empty, it selects pages 1..min(totalPages, pdftoimgMaxPages).
func parsePDFPageSpec(spec string, totalPages int) ([]int, error) {
	return parsePDFPageSpecLimit(spec, totalPages, pdftoimgMaxPages)
}

func parsePDFPageSpecLimit(spec string, totalPages, maxPages int) ([]int, error) {
	if totalPages <= 0 {
		return nil, fmt.Errorf("PDF tidak memiliki halaman")
	}

	trimmed := strings.TrimSpace(spec)
	if trimmed == "" {
		limit := min(totalPages, maxPages)
		pages := make([]int, limit)
		for i := range limit {
			pages[i] = i + 1
		}
		return pages, nil
	}

	seen := make(map[int]bool)
	var pages []int
	addPage := func(p int) error {
		if p < 1 || p > totalPages {
			return fmt.Errorf("halaman %d di luar rentang (total %d halaman)", p, totalPages)
		}
		if seen[p] {
			return nil
		}
		if len(pages) >= maxPages {
			return fmt.Errorf("maksimal %d halaman per perintah", maxPages)
		}
		seen[p] = true
		pages = append(pages, p)
		return nil
	}

	for _, part := range strings.Split(trimmed, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if startStr, endStr, hasDash := strings.Cut(part, "-"); hasDash {
			start, err1 := strconv.Atoi(strings.TrimSpace(startStr))
			end, err2 := strconv.Atoi(strings.TrimSpace(endStr))
			if err1 != nil || err2 != nil || start > end {
				return nil, fmt.Errorf("format rentang halaman tidak valid: %q", part)
			}
			for p := start; p <= end; p++ {
				if err := addPage(p); err != nil {
					return nil, err
				}
			}
			continue
		}
		p, err := strconv.Atoi(part)
		if err != nil {
			return nil, fmt.Errorf("nomor halaman tidak valid: %q", part)
		}
		if err := addPage(p); err != nil {
			return nil, err
		}
	}

	if len(pages) == 0 {
		return nil, fmt.Errorf("tidak ada halaman yang dipilih")
	}
	return pages, nil
}

func renderPDFPagesToPNG(pdfBytes []byte, pageSpec string) ([]renderedPDFPage, int, error) {
	if len(pdfBytes) == 0 {
		return nil, 0, fmt.Errorf("file PDF kosong")
	}

	pool, err := getPDFiumPool()
	if err != nil {
		return nil, 0, fmt.Errorf("inisialisasi PDF renderer gagal: %w", err)
	}
	instance, err := pool.GetInstance(15 * time.Second)
	if err != nil {
		return nil, 0, fmt.Errorf("PDF renderer sibuk: %w", err)
	}
	defer func() { _ = instance.Close() }()

	doc, err := instance.OpenDocument(&requests.OpenDocument{File: &pdfBytes})
	if err != nil {
		return nil, 0, fmt.Errorf("gagal membuka PDF (pastikan PDF valid & tidak terkunci password): %w", err)
	}
	defer func() {
		_, _ = instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: doc.Document})
	}()

	countRes, err := instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: doc.Document})
	if err != nil {
		return nil, 0, fmt.Errorf("gagal membaca jumlah halaman PDF: %w", err)
	}

	totalPages := countRes.PageCount
	targetPages, err := parsePDFPageSpec(pageSpec, totalPages)
	if err != nil {
		return nil, totalPages, err
	}

	out := make([]renderedPDFPage, 0, len(targetPages))
	for _, pageNum := range targetPages {
		renderRes, renderErr := instance.RenderPageInDPI(&requests.RenderPageInDPI{
			Page: requests.Page{
				ByIndex: &requests.PageByIndex{
					Document: doc.Document,
					Index:    pageNum - 1,
				},
			},
			DPI: pdftoimgRenderDPI,
		})
		if renderErr != nil {
			return nil, totalPages, fmt.Errorf("gagal merender halaman %d: %w", pageNum, renderErr)
		}

		var pngBuf bytes.Buffer
		encErr := png.Encode(&pngBuf, renderRes.Result.Image)
		renderRes.Cleanup()
		if encErr != nil {
			return nil, totalPages, fmt.Errorf("gagal encode PNG halaman %d: %w", pageNum, encErr)
		}

		out = append(out, renderedPDFPage{
			pageNumber: pageNum,
			pngBytes:   pngBuf.Bytes(),
		})
	}
	return out, totalPages, nil
}

func buildAlbumHeaderMessage(imageCount int, qctx *waE2E.ContextInfo) *waE2E.Message {
	return &waE2E.Message{
		AlbumMessage: &waE2E.AlbumMessage{
			ExpectedImageCount: proto.Uint32(uint32(imageCount)),
			ExpectedVideoCount: proto.Uint32(0),
			ContextInfo:        qctx,
		},
	}
}

func buildAlbumChildImageMessage(chatJID, albumID string, index int, resp whatsmeow.UploadResponse) *waE2E.Message {
	return &waE2E.Message{
		ImageMessage: &waE2E.ImageMessage{
			Mimetype:      proto.String("image/png"),
			URL:           &resp.URL,
			DirectPath:    &resp.DirectPath,
			MediaKey:      resp.MediaKey,
			FileEncSHA256: resp.FileEncSHA256,
			FileSHA256:    resp.FileSHA256,
			FileLength:    &resp.FileLength,
		},
		MessageContextInfo: &waE2E.MessageContextInfo{
			MessageAssociation: &waE2E.MessageAssociation{
				AssociationType: waE2E.MessageAssociation_MEDIA_ALBUM.Enum(),
				ParentMessageKey: &waCommon.MessageKey{
					RemoteJID: proto.String(chatJID),
					FromMe:    proto.Bool(true),
					ID:        proto.String(albumID),
				},
				MessageIndex: proto.Int32(int32(index)),
			},
		},
	}
}

func (s *Service) sendImageAlbumReply(ctx context.Context, evt *events.Message, pages []renderedPDFPage) error {
	if len(pages) == 0 {
		return fmt.Errorf("tidak ada gambar untuk dikirim")
	}
	if len(pages) == 1 {
		return s.sendImageReply(ctx, evt, pages[0].pngBytes, "image/png", "")
	}

	qctx := quoteContext(evt)
	albumID := s.client.GenerateMessageID()
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildAlbumHeaderMessage(len(pages), qctx), whatsmeow.SendRequestExtra{ID: albumID}); err != nil {
		return fmt.Errorf("kirim header album: %w", err)
	}

	chatJID := evt.Info.Chat.String()
	for i, page := range pages {
		resp, err := s.uploadMedia(ctx, page.pngBytes, whatsmeow.MediaImage)
		if err != nil {
			return fmt.Errorf("upload halaman %d: %w", page.pageNumber, err)
		}
		childMsg := buildAlbumChildImageMessage(chatJID, albumID, i, resp)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, childMsg); err != nil {
			return fmt.Errorf("kirim halaman %d: %w", page.pageNumber, err)
		}
	}
	return nil
}

func (s *Service) handlePDFToImg(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	docMsg := extractPDFDocumentMessage(evt.Message)
	if docMsg == nil {
		msg := applyPrefix("Kirim atau reply file PDF dengan perintah `.pdftoimg [halaman]`.\nContoh: `.pdftoimg` atau `.pdftoimg 1-3`", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}
	if docMsg.GetFileLength() > pdftoimgMaxInputBytes {
		msg := applyPrefix("Ukuran PDF melebihi batas maksimal 25 MB.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	pdfBytes, err := s.downloadMedia(ctx, docMsg)
	if err != nil {
		s.log.Errorf("Failed to download PDF for pdftoimg: %v", err)
		msg := applyPrefix("Gagal mengunduh file PDF. Silakan coba lagi.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	pages, totalPages, err := renderPDFPagesToPNG(pdfBytes, arg)
	if err != nil {
		s.log.Warnf("PDF to image failed: %v", err)
		msg := applyPrefix(fmt.Sprintf("Gagal mengonversi PDF ke gambar: %v", err), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	if err := s.sendImageAlbumReply(ctx, evt, pages); err != nil {
		s.log.Errorf("Failed to send PDF pages album: %v", err)
		msg := applyPrefix("Gagal mengirim hasil gambar PDF. Silakan coba lagi.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	trimmedArg := strings.TrimSpace(arg)
	doneText := fmt.Sprintf("Berhasil mengubah %d halaman PDF menjadi gambar.", len(pages))
	if trimmedArg == "" && totalPages > pdftoimgMaxPages {
		doneText = fmt.Sprintf("Berhasil mengubah %d dari %d halaman PDF menjadi gambar.\nKetik `.pdftoimg 11-%d` untuk halaman berikutnya.", len(pages), totalPages, min(totalPages, 20))
	}
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(applyPrefix(doneText, s.cfg.ReplyPrefix), qctx)); err != nil && s.log != nil {
		s.log.Errorf("Failed to send pdftoimg completion reply: %v", err)
	}
	s.log.Infof("Sent %d rendered PDF page(s) as album (total=%d) to %s", len(pages), totalPages, evt.Info.Chat.String())
}
