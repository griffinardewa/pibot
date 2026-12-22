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

func TestExtractVideoMessage(t *testing.T) {
	direct := &waE2E.VideoMessage{Caption: proto.String(".stickeraudio")}
	quoted := &waE2E.VideoMessage{Caption: proto.String("video")}

	tests := []struct {
		name string
		msg  *waE2E.Message
		want *waE2E.VideoMessage
	}{
		{
			name: "nil message",
			msg:  nil,
			want: nil,
		},
		{
			name: "direct video",
			msg:  &waE2E.Message{VideoMessage: direct},
			want: direct,
		},
		{
			name: "quoted video",
			msg: &waE2E.Message{
				ExtendedTextMessage: &waE2E.ExtendedTextMessage{
					Text: proto.String(".stickeraudio"),
					ContextInfo: &waE2E.ContextInfo{
						QuotedMessage: &waE2E.Message{
							VideoMessage: quoted,
						},
					},
				},
			},
			want: quoted,
		},
		{
			name: "text without video",
			msg:  &waE2E.Message{Conversation: proto.String(".stickeraudio")},
			want: nil,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractVideoMessage(tc.msg); got != tc.want {
				t.Fatalf("extractVideoMessage() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestExtractTextVideoCaption(t *testing.T) {
	msg := &waE2E.Message{
		VideoMessage: &waE2E.VideoMessage{
			Caption: proto.String("  .stickeraudio  "),
		},
	}
	if got := extractText(msg); got != ".stickeraudio" {
		t.Fatalf("extractText() = %q, want %q", got, ".stickeraudio")
	}
}

func TestConvertVideoToAudioStickerEmpty(t *testing.T) {
	if _, _, err := convertVideoToAudioSticker(context.Background(), nil, 10); err == nil {
		t.Fatal("expected error for empty video bytes")
	}
}

func TestConvertVideoToAudioStickerWithFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed on PATH")
	}

	tmpDir := t.TempDir()
	sampleMP4 := filepath.Join(tmpDir, "sample.mp4")

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Generate a 2-second synthetic MP4 with video + sine audio stream.
	genCmd := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-f", "lavfi", "-i", "color=c=blue:s=320x240:d=2",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
		"-c:v", "libx264", "-pix_fmt", "yuv420p",
		"-c:a", "aac",
		sampleMP4,
	)
	if out, err := genCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to generate synthetic mp4: %v (%s)", err, string(out))
	}

	videoBytes, err := os.ReadFile(sampleMP4)
	if err != nil {
		t.Fatalf("read sample mp4: %v", err)
	}

	webpBytes, audioBytes, err := convertVideoToAudioSticker(ctx, videoBytes, 10)
	if err != nil {
		t.Fatalf("convertVideoToAudioSticker() unexpected error: %v", err)
	}
	if len(webpBytes) == 0 {
		t.Fatal("expected non-empty animated WebP bytes")
	}
	if len(webpBytes) > maxStickerWebPBytes {
		t.Fatalf("animated WebP size = %d bytes, exceeds maxStickerWebPBytes (%d)", len(webpBytes), maxStickerWebPBytes)
	}
	if len(audioBytes) == 0 {
		t.Fatal("expected non-empty OGG/Opus audio bytes")
	}
}
