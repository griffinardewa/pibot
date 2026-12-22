package bot

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	"github.com/pdfcpu/pdfcpu/pkg/api"
	"github.com/pdfcpu/pdfcpu/pkg/pdfcpu/model"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
)

const (
	pdfMergeDefaultFileName = "pibot-merged.pdf"
	pdfMergeTTL             = 10 * time.Minute
	pdfMergeMaxFiles        = 15
	pdfMergeMaxInputBytes   = 25 << 20 // 25 MB per input PDF
	pdfMergeMaxOutputBytes  = 50 << 20 // 50 MB WhatsApp document limit
	pdfMergeSummaryDebounce = 2500 * time.Millisecond
)

type pendingPDFMergeSession struct {
	fileName    string
	pdfs        [][]byte
	expiresAt   time.Time
	notifyTimer *time.Timer
	notifySeq   uint64
}

type pendingPDFMergeStore struct {
	mu    sync.Mutex
	items map[string]*pendingPDFMergeSession
}

func pendingPDFMergeKey(evt *events.Message) string {
	return evt.Info.Chat.String() + "|" + evt.Info.Sender.ToNonAD().String()
}

func stopMergeTimerLocked(sess *pendingPDFMergeSession) {
	if sess != nil && sess.notifyTimer != nil {
		sess.notifyTimer.Stop()
		sess.notifyTimer = nil
	}
}

func (st *pendingPDFMergeStore) start(key, fileName string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.items == nil {
		st.items = make(map[string]*pendingPDFMergeSession)
	}
	now := time.Now()
	for k, v := range st.items {
		if now.After(v.expiresAt) {
			stopMergeTimerLocked(v)
			delete(st.items, k)
		}
	}
	if prev, ok := st.items[key]; ok {
		stopMergeTimerLocked(prev)
	}
	st.items[key] = &pendingPDFMergeSession{
		fileName:  strings.TrimSpace(fileName),
		expiresAt: now.Add(pdfMergeTTL),
	}
}

func (st *pendingPDFMergeStore) has(key string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, ok := st.items[key]
	if !ok {
		return false
	}
	if time.Now().After(sess.expiresAt) {
		stopMergeTimerLocked(sess)
		delete(st.items, key)
		return false
	}
	return true
}

func (st *pendingPDFMergeStore) addPDF(key string, pdfBytes []byte) (count int, seq uint64, ok bool, limitReached bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, exists := st.items[key]
	if !exists || time.Now().After(sess.expiresAt) {
		stopMergeTimerLocked(sess)
		delete(st.items, key)
		return 0, 0, false, false
	}
	if len(sess.pdfs) >= pdfMergeMaxFiles {
		return len(sess.pdfs), sess.notifySeq, true, true
	}
	sess.pdfs = append(sess.pdfs, pdfBytes)
	sess.expiresAt = time.Now().Add(pdfMergeTTL)
	sess.notifySeq++
	return len(sess.pdfs), sess.notifySeq, true, false
}

func (st *pendingPDFMergeStore) scheduleSummary(key string, seq uint64, delay time.Duration, fn func(count int)) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, exists := st.items[key]
	if !exists || sess.notifySeq != seq || time.Now().After(sess.expiresAt) {
		return
	}
	stopMergeTimerLocked(sess)
	sess.notifyTimer = time.AfterFunc(delay, func() {
		st.mu.Lock()
		cur, ok := st.items[key]
		if !ok || cur.notifySeq != seq || time.Now().After(cur.expiresAt) {
			st.mu.Unlock()
			return
		}
		count := len(cur.pdfs)
		cur.notifyTimer = nil
		st.mu.Unlock()
		fn(count)
	})
}

func (st *pendingPDFMergeStore) take(key string) (pendingPDFMergeSession, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, exists := st.items[key]
	if !exists {
		return pendingPDFMergeSession{}, false
	}
	stopMergeTimerLocked(sess)
	sess.notifySeq++
	delete(st.items, key)
	if time.Now().After(sess.expiresAt) {
		return pendingPDFMergeSession{}, false
	}
	return *sess, true
}

func (st *pendingPDFMergeStore) clear(key string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	sess, exists := st.items[key]
	if exists {
		stopMergeTimerLocked(sess)
		sess.notifySeq++
	}
	delete(st.items, key)
	return exists
}

// mergePDFs combines two or more PDF byte slices in order into a single PDF document.
func mergePDFs(ctx context.Context, pdfList [][]byte) ([]byte, error) {
	if len(pdfList) < 2 {
		return nil, fmt.Errorf("minimal dibutuhkan 2 file PDF untuk digabungkan")
	}

	readers := make([]io.ReadSeeker, 0, len(pdfList))
	for i, data := range pdfList {
		if len(data) == 0 {
			return nil, fmt.Errorf("file PDF #%d kosong", i+1)
		}
		readers = append(readers, bytes.NewReader(data))
	}

	var out bytes.Buffer
	conf := model.NewDefaultConfiguration()
	conf.ValidationMode = model.ValidationRelaxed
	if err := api.MergeRaw(ctx, readers, &out, false, conf); err != nil {
		return nil, fmt.Errorf("gagal menggabungkan PDF: %w", err)
	}
	if out.Len() > pdfMergeMaxOutputBytes {
		return nil, fmt.Errorf("ukuran hasil gabungan melebihi batas 50 MB")
	}
	return out.Bytes(), nil
}

func parsePDFMergeSubcommand(arg string) (action string, fileName string) {
	fields := strings.Fields(strings.TrimSpace(arg))
	if len(fields) == 0 {
		return "", ""
	}
	switch strings.ToLower(fields[0]) {
	case "done", "selesai", "ok", "jadi", "finish":
		return "done", strings.Join(fields[1:], " ")
	case "batal", "cancel":
		return "cancel", ""
	default:
		return "", strings.TrimSpace(arg)
	}
}

func (s *Service) reactToMessage(evt *events.Message, emoji string) {
	if s == nil || s.client == nil || evt == nil || evt.Info.ID == "" {
		return
	}
	reactSender := evt.Info.Sender
	if evt.Info.IsFromMe {
		reactSender = types.EmptyJID
	}
	rCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if _, err := s.sendMessage(rCtx, evt.Info.Chat, s.client.BuildReaction(evt.Info.Chat, reactSender, evt.Info.ID, emoji)); err != nil && s.log != nil {
		s.log.Warnf("Failed to send reaction %q: %v", emoji, err)
	}
}

func (s *Service) handlePDFMerge(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	key := pendingPDFMergeKey(evt)
	action, fileArg := parsePDFMergeSubcommand(arg)

	switch action {
	case "cancel":
		if s.pendingPDFMerge.clear(key) {
			msg := applyPrefix("Sesi gabung PDF dibatalkan.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		} else {
			msg := applyPrefix("Tidak ada sesi gabung PDF yang aktif.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		}
		return

	case "done":
		sess, ok := s.pendingPDFMerge.take(key)
		if !ok || len(sess.pdfs) < 2 {
			msg := applyPrefix("Minimal harus ada 2 file PDF untuk digabungkan. Ketik `.pdfmerge`, kirim minimal 2 file PDF, lalu ketik `.pdfmerge done`.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		if fileArg == "" {
			fileArg = sess.fileName
		}
		merged, err := mergePDFs(ctx, sess.pdfs)
		if err != nil {
			s.log.Warnf("PDF merge failed: %v", err)
			msg := applyPrefix(fmt.Sprintf("Gagal menggabungkan PDF: %v", err), s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		fileName := pdfMergeDefaultFileName
		if strings.TrimSpace(fileArg) != "" {
			fileName = sanitizePDFFileName(fileArg)
		}
		caption := applyPrefix(fmt.Sprintf("Berhasil menggabungkan %d file PDF ke %s", len(sess.pdfs), fileName), s.cfg.ReplyPrefix)
		if err := s.sendDocumentReply(ctx, evt, merged, "application/pdf", fileName, caption); err != nil {
			s.log.Errorf("Failed to send merged PDF: %v", err)
			msg := applyPrefix("Gagal mengirim file PDF gabungan. Silakan coba lagi.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		s.log.Infof("Sent merged PDF %s (%d files, %d bytes) to %s", fileName, len(sess.pdfs), len(merged), evt.Info.Chat.String())
		return
	}

	s.pendingPDFMerge.start(key, fileArg)
	msg := applyPrefix(
		fmt.Sprintf("Mode gabung PDF aktif (maks %d file PDF).\nKirim file-file PDF yang ingin digabungkan sekarang, lalu ketik `.pdfmerge done` jika sudah selesai (atau `.pdfmerge batal` untuk membatalkan).", pdfMergeMaxFiles),
		s.cfg.ReplyPrefix,
	)
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
		s.log.Errorf("Failed to send pdfmerge session start reply: %v", err)
	}
}

func (s *Service) collectPendingPDFMergeDoc(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	docMsg := unwrapMessage(evt.Message).GetDocumentMessage()
	if !isPDFDocument(docMsg) {
		return
	}
	if docMsg.GetFileLength() > pdfMergeMaxInputBytes {
		msg := applyPrefix("Salah satu PDF melebihi batas maksimal 25 MB dan dilewati.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	pdfBytes, err := s.downloadMedia(ctx, docMsg)
	if err != nil {
		s.log.Errorf("Failed to download queued PDF for pdfmerge: %v", err)
		msg := applyPrefix("Gagal mengunduh salah satu file PDF. Silakan kirim ulang file tersebut.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	key := pendingPDFMergeKey(evt)
	_, seq, ok, limitReached := s.pendingPDFMerge.addPDF(key, pdfBytes)
	if !ok {
		return
	}
	if limitReached {
		msg := applyPrefix(fmt.Sprintf("Batas maksimal %d file PDF sudah tercapai. Ketik `.pdfmerge done` untuk menggabungkan sekarang.", pdfMergeMaxFiles), s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	go s.reactToMessage(evt, "✅")

	chatJID := evt.Info.Chat
	s.pendingPDFMerge.scheduleSummary(key, seq, pdfMergeSummaryDebounce, func(total int) {
		summaryCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		msg := applyPrefix(fmt.Sprintf("✅ %d file PDF siap digabung. Kirim PDF lagi atau ketik `.pdfmerge done`.", total), s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(summaryCtx, chatJID, buildTextReply(msg, nil)); sendErr != nil && s.log != nil {
			s.log.Errorf("Failed to send pdfmerge summary reply: %v", sendErr)
		}
	})
}
