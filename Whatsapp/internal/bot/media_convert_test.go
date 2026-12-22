package bot

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConvertVideoToAudioAndStickerToVideoErrors(t *testing.T) {
	if _, err := convertVideoToAudio(context.Background(), nil, false); err == nil {
		t.Fatal("expected error for empty video bytes")
	}
	if _, err := convertStickerToVideo(context.Background(), nil, nil); err == nil {
		t.Fatal("expected error for empty sticker bytes")
	}
}

func TestConvertVideoToAudioAndStickerToVideoWithFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed on PATH")
	}

	tmpDir := t.TempDir()
	sampleMP4 := filepath.Join(tmpDir, "sample.mp4")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	// Generate a 2-second synthetic MP4 with video + sine audio stream.
	genCmd := exec.CommandContext(ctx, "ffmpeg",
		"-y",
		"-f", "lavfi", "-i", "color=c=red:s=320x240:d=2",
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

	// 1. Test video -> MP3 (.toaudio / .mp3) and OGG/Opus (.vn)
	mp3Audio, err := convertVideoToAudio(ctx, videoBytes, false)
	if err != nil {
		t.Fatalf("convertVideoToAudio(mp3) unexpected error: %v", err)
	}
	if len(mp3Audio) == 0 {
		t.Fatal("expected non-empty extracted MP3 bytes")
	}
	vnAudio, err := convertVideoToAudio(ctx, videoBytes, true)
	if err != nil {
		t.Fatalf("convertVideoToAudio(vn) unexpected error: %v", err)
	}
	if len(vnAudio) == 0 {
		t.Fatal("expected non-empty extracted VN OGG/Opus bytes")
	}

	// 2. Test animated WebP (+ audio) -> MP4 (.tovid)
	webpBytes, stickerAudio, err := convertVideoToAudioSticker(ctx, videoBytes, 2)
	if err != nil {
		t.Fatalf("convertVideoToAudioSticker() unexpected error: %v", err)
	}

	mp4WithoutAudio, err := convertStickerToVideo(ctx, webpBytes, nil)
	if err != nil {
		t.Fatalf("convertStickerToVideo(no audio) unexpected error: %v", err)
	}
	if len(mp4WithoutAudio) == 0 {
		t.Fatal("expected non-empty mp4 bytes without audio")
	}

	mp4WithAudio, err := convertStickerToVideo(ctx, webpBytes, stickerAudio)
	if err != nil {
		t.Fatalf("convertStickerToVideo(with audio) unexpected error: %v", err)
	}
	if len(mp4WithAudio) == 0 {
		t.Fatal("expected non-empty mp4 bytes with audio")
	}

	if _, err := exec.LookPath("ffprobe"); err == nil {
		outMP4 := filepath.Join(tmpDir, "with_audio.mp4")
		if err := os.WriteFile(outMP4, mp4WithAudio, 0o600); err != nil {
			t.Fatalf("write with_audio.mp4: %v", err)
		}
		probeOut, err := exec.CommandContext(ctx, "ffprobe",
			"-v", "error",
			"-show_entries", "stream=codec_type",
			"-of", "csv=p=0",
			outMP4,
		).CombinedOutput()
		if err != nil {
			t.Fatalf("ffprobe failed: %v (%s)", err, string(probeOut))
		}
		streams := string(probeOut)
		if !strings.Contains(streams, "video") || !strings.Contains(streams, "audio") {
			t.Fatalf("expected both video and audio streams in tovid output, got: %q", streams)
		}
	}
}
