package bot

import (
	"context"
	"os/exec"
	"reflect"
	"testing"
	"time"
)

func TestBuildBratVidSteps(t *testing.T) {
	got := buildBratVidSteps("suka suka aku lah")
	want := []string{
		"suka",
		"suka suka",
		"suka suka aku",
		"suka suka aku lah",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildBratVidSteps() = %v, want %v", got, want)
	}

	if empty := buildBratVidSteps("   "); len(empty) != 0 {
		t.Fatalf("buildBratVidSteps(blank) = %v, want empty", empty)
	}
}

func TestGenerateBratVideoStickerEmpty(t *testing.T) {
	if _, err := generateBratVideoSticker(context.Background(), "   "); err == nil {
		t.Fatal("expected error for blank bratvid input")
	}
}

func TestGenerateBratVideoStickerWithFFmpeg(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed on PATH")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	webpBytes, err := generateBratVideoSticker(ctx, "suka suka aku lah")
	if err != nil {
		t.Fatalf("generateBratVideoSticker() unexpected error: %v", err)
	}
	if len(webpBytes) == 0 {
		t.Fatal("expected non-empty animated WebP bytes")
	}
	if len(webpBytes) > maxStickerWebPBytes {
		t.Fatalf("bratvid WebP size = %d bytes, exceeds maxStickerWebPBytes (%d)", len(webpBytes), maxStickerWebPBytes)
	}
}
