package bot

import (
	"bytes"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"strings"

	"github.com/makiuchi-d/gozxing"
	gozxingqrcode "github.com/makiuchi-d/gozxing/qrcode"
	"github.com/skip2/go-qrcode"
	_ "golang.org/x/image/webp"
)

const qrImageSize = 512

// generateQRCode encodes content into a PNG QR code image.
func generateQRCode(content string) ([]byte, error) {
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return nil, fmt.Errorf("konten QR tidak boleh kosong")
	}
	png, err := qrcode.Encode(trimmed, qrcode.Medium, qrImageSize)
	if err != nil {
		return nil, fmt.Errorf("gagal membuat QR code: %w", err)
	}
	return png, nil
}

// decodeQRCode decodes a QR code from raw image bytes (PNG, JPEG, GIF, or WEBP).
func decodeQRCode(imgBytes []byte) (string, error) {
	if len(imgBytes) == 0 {
		return "", fmt.Errorf("gambar kosong")
	}

	img, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return "", fmt.Errorf("gagal membaca format gambar: %w", err)
	}

	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", fmt.Errorf("gagal memproses gambar QR: %w", err)
	}

	reader := gozxingqrcode.NewQRCodeReader()
	result, err := reader.Decode(bmp, nil)
	if err != nil {
		return "", fmt.Errorf("QR code tidak ditemukan atau tidak terbaca: %w", err)
	}
	return result.GetText(), nil
}
