package bot

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/protobuf/proto"
)

const pendingAddAudioTTL = 5 * time.Minute

type pendingSticker struct {
	webpBytes  []byte
	isAnimated bool
	width      uint32
	height     uint32
	expiresAt  time.Time
}

type pendingAddAudioStore struct {
	mu    sync.Mutex
	items map[string]pendingSticker
}

func pendingAudioKey(evt *events.Message) string {
	return evt.Info.Chat.String() + "|" + evt.Info.Sender.ToNonAD().String()
}

func (st *pendingAddAudioStore) set(key string, item pendingSticker) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.items == nil {
		st.items = make(map[string]pendingSticker)
	}
	now := time.Now()
	for k, v := range st.items {
		if now.After(v.expiresAt) {
			delete(st.items, k)
		}
	}
	st.items[key] = item
}

func (st *pendingAddAudioStore) has(key string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	item, ok := st.items[key]
	if !ok {
		return false
	}
	if time.Now().After(item.expiresAt) {
		delete(st.items, key)
		return false
	}
	return true
}

func (st *pendingAddAudioStore) take(key string) (pendingSticker, bool) {
	st.mu.Lock()
	defer st.mu.Unlock()
	item, ok := st.items[key]
	if !ok {
		return pendingSticker{}, false
	}
	delete(st.items, key)
	if time.Now().After(item.expiresAt) {
		return pendingSticker{}, false
	}
	return item, true
}

func (st *pendingAddAudioStore) clear(key string) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	_, ok := st.items[key]
	delete(st.items, key)
	return ok
}

func (s *Service) handleAddAudio(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	key := pendingAudioKey(evt)

	// If user already has a pending sticker and replied/attached an audio source with .addaudio, complete step 2.
	if s.pendingAudio.has(key) && hasAudioSource(evt.Message) {
		s.completeAddAudio(ctx, evt)
		return
	}

	stickerMsg := extractStickerMessage(evt.Message)
	if stickerMsg == nil {
		msg := applyPrefix("Reply stiker dengan .addaudio terlebih dahulu, lalu kirim atau reply video / audio / MP3 / voice note.", s.cfg.ReplyPrefix)
		if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
			s.log.Errorf("Failed to send addaudio usage reply: %v", err)
		}
		return
	}

	webpBytes, err := s.downloadMedia(ctx, stickerMsg)
	if err != nil {
		s.log.Errorf("Failed to download sticker for addaudio: %v", err)
		msg := applyPrefix("Gagal mengunduh stiker. Silakan coba lagi.", s.cfg.ReplyPrefix)
		if _, sendErr := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); sendErr != nil {
			s.log.Errorf("Failed to send addaudio download error: %v", sendErr)
		}
		return
	}

	w := stickerMsg.GetWidth()
	if w == 0 {
		w = 512
	}
	h := stickerMsg.GetHeight()
	if h == 0 {
		h = 512
	}

	s.pendingAudio.set(key, pendingSticker{
		webpBytes:  webpBytes,
		isAnimated: stickerMsg.GetIsAnimated(),
		width:      w,
		height:     h,
		expiresAt:  time.Now().Add(pendingAddAudioTTL),
	})

	msg := applyPrefix("Stiker disimpan! Sekarang kirim atau reply video / audio / MP3 / voice note untuk dijadikan suaranya (berlaku 5 menit, ketik .batal untuk membatalkan).", s.cfg.ReplyPrefix)
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
		s.log.Errorf("Failed to send addaudio prompt reply: %v", err)
	}
}

func (s *Service) handleCancelAddAudio(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	if s.pendingAudio.clear(pendingAudioKey(evt)) {
		msg := applyPrefix("Proses .addaudio dibatalkan.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}
	msg := applyPrefix("Tidak ada proses .addaudio yang sedang berjalan.", s.cfg.ReplyPrefix)
	_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
}

func hasAudioSource(msg *waE2E.Message) bool {
	return extractAudioMessage(msg) != nil || extractVideoMessage(msg) != nil || extractAudioDocumentMessage(msg) != nil
}

func (s *Service) completeAddAudio(ctx context.Context, evt *events.Message) {
	qctx := quoteContext(evt)
	pending, ok := s.pendingAudio.take(pendingAudioKey(evt))
	if !ok {
		return
	}

	stopTyping := s.startTyping(ctx, evt.Info.Chat)
	defer stopTyping()

	mediaBytes, secs, err := s.downloadAudioSource(ctx, evt.Message)
	if err != nil {
		s.log.Errorf("Failed to download audio source for addaudio: %v", err)
		msg := applyPrefix("Gagal mengunduh audio/video. Silakan ulangi dengan .addaudio.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	convCtx, cancel := context.WithTimeout(ctx, mediaConvertTimeout)
	defer cancel()

	var opusBytes []byte
	err = s.withMediaSlot(convCtx, func(slotCtx context.Context) error {
		var convErr error
		opusBytes, convErr = convertMediaToOpus10s(slotCtx, mediaBytes, stickerAudioMaxSeconds)
		return convErr
	})
	if err != nil {
		s.log.Warnf("Failed to convert media to opus for addaudio: %v", err)
		msg := applyPrefix("Gagal memproses audio. Pastikan file/video memiliki suara.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	webpResp, err := s.uploadMedia(ctx, pending.webpBytes, whatsmeow.MediaImage)
	if err != nil {
		s.log.Errorf("Failed to upload sticker for addaudio: %v", err)
		msg := applyPrefix("Gagal mengunggah stiker.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	audioResp, err := s.uploadMedia(ctx, opusBytes, whatsmeow.MediaAudio)
	if err != nil {
		s.log.Errorf("Failed to upload audio for addaudio: %v", err)
		msg := applyPrefix("Gagal mengunggah audio stiker.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	stickerMsg := &waE2E.StickerMessage{
		Mimetype:      proto.String("image/webp"),
		Width:         proto.Uint32(pending.width),
		Height:        proto.Uint32(pending.height),
		IsAnimated:    proto.Bool(pending.isAnimated),
		ContextInfo:   qctx,
		URL:           &webpResp.URL,
		DirectPath:    &webpResp.DirectPath,
		MediaKey:      webpResp.MediaKey,
		FileEncSHA256: webpResp.FileEncSHA256,
		FileSHA256:    webpResp.FileSHA256,
		FileLength:    &webpResp.FileLength,
		Audio: &waE2E.StickerMessage_AudioMessage{
			AudioMessage: &waE2E.AudioMessage{
				Mimetype:      proto.String("audio/ogg; codecs=opus"),
				Seconds:       proto.Uint32(secs),
				PTT:           proto.Bool(false),
				URL:           &audioResp.URL,
				DirectPath:    &audioResp.DirectPath,
				MediaKey:      audioResp.MediaKey,
				FileEncSHA256: audioResp.FileEncSHA256,
				FileSHA256:    audioResp.FileSHA256,
				FileLength:    &audioResp.FileLength,
			},
		},
	}

	if _, err := s.sendMessage(ctx, evt.Info.Chat, &waE2E.Message{StickerMessage: stickerMsg}); err != nil {
		s.log.Errorf("Failed to send addaudio sticker: %v", err)
		return
	}
	s.log.Infof("Sent addaudio sticker to %s", evt.Info.Chat.String())
}

func (s *Service) downloadAudioSource(ctx context.Context, msg *waE2E.Message) ([]byte, uint32, error) {
	secs := uint32(stickerAudioMaxSeconds)
	if aud := extractAudioMessage(msg); aud != nil {
		data, err := s.downloadMedia(ctx, aud)
		if s := aud.GetSeconds(); s > 0 && s < secs {
			secs = s
		}
		return data, secs, err
	}
	if vid := extractVideoMessage(msg); vid != nil {
		data, err := s.downloadMedia(ctx, vid)
		if s := vid.GetSeconds(); s > 0 && s < secs {
			secs = s
		}
		return data, secs, err
	}
	if doc := extractAudioDocumentMessage(msg); doc != nil {
		data, err := s.downloadMedia(ctx, doc)
		return data, secs, err
	}
	return nil, 0, fmt.Errorf("sumber audio tidak ditemukan")
}

// convertMediaToOpus10s extracts/converts up to maxSeconds of audio from any media (MP3, OGG, M4A, WAV, MP4) into OGG/Opus.
func convertMediaToOpus10s(ctx context.Context, mediaBytes []byte, maxSeconds int) ([]byte, error) {
	if len(mediaBytes) == 0 {
		return nil, fmt.Errorf("data media kosong")
	}
	if maxSeconds <= 0 {
		maxSeconds = stickerAudioMaxSeconds
	}

	tmpDir, err := os.MkdirTemp("", "pibot-addaudio-*")
	if err != nil {
		return nil, fmt.Errorf("create temp dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	inPath := filepath.Join(tmpDir, "input.media")
	outPath := filepath.Join(tmpDir, "output.ogg")
	if err := os.WriteFile(inPath, mediaBytes, 0o600); err != nil {
		return nil, fmt.Errorf("write input media: %w", err)
	}

	cmd := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-t", fmt.Sprintf("%d", maxSeconds),
		"-i", inPath,
		"-vn",
		"-c:a", "libopus",
		"-b:a", "64k",
		"-ar", "48000",
		"-ac", "1",
		outPath,
	)
	if out, cmdErr := cmd.CombinedOutput(); cmdErr != nil {
		return nil, fmt.Errorf("ffmpeg opus: %w (%s)", cmdErr, string(out))
	}

	opusBytes, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("read output opus: %w", err)
	}
	if len(opusBytes) == 0 {
		return nil, fmt.Errorf("hasil audio kosong")
	}
	return opusBytes, nil
}
