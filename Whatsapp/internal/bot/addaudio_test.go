package bot

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestExtractAudioAndDocumentMessage(t *testing.T) {
	directAud := &waE2E.AudioMessage{PTT: proto.Bool(true)}
	quotedAud := &waE2E.AudioMessage{PTT: proto.Bool(false)}
	mp3Doc := &waE2E.DocumentMessage{
		Mimetype: proto.String("audio/mpeg"),
		FileName: proto.String("lagu.mp3"),
	}
	pdfDoc := &waE2E.DocumentMessage{
		Mimetype: proto.String("application/pdf"),
		FileName: proto.String("dokumen.pdf"),
	}

	if got := extractAudioMessage(&waE2E.Message{AudioMessage: directAud}); got != directAud {
		t.Fatalf("extractAudioMessage(direct) = %v, want %v", got, directAud)
	}
	quotedMsg := &waE2E.Message{
		ExtendedTextMessage: &waE2E.ExtendedTextMessage{
			Text: proto.String(".addaudio"),
			ContextInfo: &waE2E.ContextInfo{
				QuotedMessage: &waE2E.Message{AudioMessage: quotedAud},
			},
		},
	}
	if got := extractAudioMessage(quotedMsg); got != quotedAud {
		t.Fatalf("extractAudioMessage(quoted) = %v, want %v", got, quotedAud)
	}

	if got := extractAudioDocumentMessage(&waE2E.Message{DocumentMessage: mp3Doc}); got != mp3Doc {
		t.Fatalf("extractAudioDocumentMessage(mp3) = %v, want %v", got, mp3Doc)
	}
	if got := extractAudioDocumentMessage(&waE2E.Message{DocumentMessage: pdfDoc}); got != nil {
		t.Fatalf("extractAudioDocumentMessage(pdf) = %v, want nil", got)
	}
}

func TestPendingAddAudioStore(t *testing.T) {
	var st pendingAddAudioStore
	const key = "chat1|user1"

	st.set(key, pendingSticker{
		webpBytes: []byte("webp"),
		width:     512,
		height:    512,
		expiresAt: time.Now().Add(time.Minute),
	})
	if !st.has(key) {
		t.Fatal("expected pending sticker to exist")
	}

	got, ok := st.take(key)
	if !ok || string(got.webpBytes) != "webp" {
		t.Fatalf("take() = (%v, %v), want webp", got, ok)
	}
	if st.has(key) {
		t.Fatal("expected pending sticker to be removed after take()")
	}

	st.set(key, pendingSticker{
		webpBytes: []byte("expired"),
		expiresAt: time.Now().Add(-time.Second),
	})
	if st.has(key) {
		t.Fatal("expected expired pending sticker to return false")
	}

	st.set(key, pendingSticker{
		webpBytes: []byte("cancel"),
		expiresAt: time.Now().Add(time.Minute),
	})
	if !st.clear(key) || st.has(key) {
		t.Fatal("expected clear() to remove pending sticker")
	}
}

func TestConvertMediaToOpus10sEmpty(t *testing.T) {
	if _, err := convertMediaToOpus10s(context.Background(), nil, 10); err == nil {
		t.Fatal("expected error for empty media bytes")
	}
}

func TestConvertMediaToOpus10sWithFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed on PATH")
	}

	tmpDir := t.TempDir()
	sampleAudio := filepath.Join(tmpDir, "sample.wav")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	genCmd := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-f", "lavfi", "-i", "sine=frequency=520:duration=3",
		sampleAudio,
	)
	if out, err := genCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to generate synthetic wav: %v (%s)", err, string(out))
	}

	audioBytes, err := os.ReadFile(sampleAudio)
	if err != nil {
		t.Fatalf("read sample wav: %v", err)
	}

	opusBytes, err := convertMediaToOpus10s(ctx, audioBytes, 10)
	if err != nil {
		t.Fatalf("convertMediaToOpus10s() unexpected error: %v", err)
	}
	if len(opusBytes) == 0 {
		t.Fatal("expected non-empty OGG/Opus bytes")
	}
}
