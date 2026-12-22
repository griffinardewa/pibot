package bot

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
	_ "golang.org/x/image/webp"
)

const (
	topdfMaxImagePixels  = 64_000_000
	topdfMaxTotalPixels  = 128_000_000
	topdfMaxPagePoints   = 1190.55 // Cap max PDF page side (~A3) while preserving exact aspect ratio
	topdfMinPagePoints   = 200.0   // Ensure tiny images remain comfortable to view in PDF viewers
	topdfDefaultFileName = "pibot-image.pdf"
	albumCacheTTL        = 15 * time.Minute
	albumCacheMaxEntries = 50
	albumCacheMaxImages  = 25
)

type pdfPageImage struct {
	data       []byte
	filter     string
	colorSpace string
	imgW       int
	imgH       int
	pageW      float64
	pageH      float64
}

type albumImageItem struct {
	index int32
	img   *waE2E.ImageMessage
}

type albumCacheEntry struct {
	items     []albumImageItem
	expiresAt time.Time
}

type albumImageCache struct {
	mu    sync.Mutex
	items map[string]*albumCacheEntry
}

func albumCacheKey(chatJID, albumID string) string {
	return strings.TrimSpace(chatJID) + "|" + strings.TrimSpace(albumID)
}

func (c *albumImageCache) add(chatJID, albumID string, index int32, img *waE2E.ImageMessage) {
	if img == nil || strings.TrimSpace(albumID) == "" || strings.TrimSpace(chatJID) == "" {
		return
	}
	key := albumCacheKey(chatJID, albumID)

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = make(map[string]*albumCacheEntry)
	}
	now := time.Now()
	for k, v := range c.items {
		if now.After(v.expiresAt) {
			delete(c.items, k)
		}
	}
	if len(c.items) >= albumCacheMaxEntries {
		for k := range c.items {
			if k != key {
				delete(c.items, k)
				break
			}
		}
	}
	entry, ok := c.items[key]
	if !ok {
		entry = &albumCacheEntry{}
		c.items[key] = entry
	}
	if len(entry.items) < albumCacheMaxImages {
		entry.items = append(entry.items, albumImageItem{index: index, img: img})
	}
	entry.expiresAt = now.Add(albumCacheTTL)
}

func (c *albumImageCache) get(chatJID, albumID string) []*waE2E.ImageMessage {
	if strings.TrimSpace(albumID) == "" || strings.TrimSpace(chatJID) == "" {
		return nil
	}
	key := albumCacheKey(chatJID, albumID)

	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.items[key]
	if !ok {
		return nil
	}
	if time.Now().After(entry.expiresAt) {
		delete(c.items, key)
		return nil
	}
	sorted := make([]albumImageItem, len(entry.items))
	copy(sorted, entry.items)
	sort.SliceStable(sorted, func(i, j int) bool {
		return sorted[i].index < sorted[j].index
	})
	out := make([]*waE2E.ImageMessage, 0, len(sorted))
	for _, it := range sorted {
		out = append(out, it.img)
	}
	return out
}

func (s *Service) recordAlbumImage(evt *events.Message) {
	if s == nil || evt == nil || evt.Message == nil {
		return
	}
	unwrapped := unwrapMessage(evt.Message)
	if unwrapped == nil {
		return
	}
	img := unwrapped.GetImageMessage()
	if img == nil {
		return
	}
	assoc := evt.Message.GetMessageContextInfo().GetMessageAssociation()
	if assoc == nil {
		assoc = unwrapped.GetMessageContextInfo().GetMessageAssociation()
	}
	if assoc == nil || assoc.GetParentMessageKey() == nil {
		return
	}
	parentID := strings.TrimSpace(assoc.GetParentMessageKey().GetID())
	if parentID == "" {
		return
	}
	s.albumCache.add(evt.Info.Chat.String(), parentID, assoc.GetMessageIndex(), img)
}

func extractQuotedAlbumID(msg *waE2E.Message) (albumID string, isAlbum bool) {
	msg = unwrapMessage(msg)
	if msg == nil {
		return "", false
	}
	ext := msg.GetExtendedTextMessage()
	if ext == nil || ext.GetContextInfo() == nil {
		return "", false
	}
	ctxInfo := ext.GetContextInfo()
	quoted := unwrapMessage(ctxInfo.GetQuotedMessage())
	if quoted == nil || quoted.GetAlbumMessage() == nil {
		return "", false
	}
	return strings.TrimSpace(ctxInfo.GetStanzaID()), true
}

// imageToPDF converts a single image into a 1-page A4 PDF 1.4 document.
func imageToPDF(imgBytes []byte) ([]byte, error) {
	return imagesToPDF([][]byte{imgBytes})
}

// imagesToPDF converts one or more images (PNG, JPEG, GIF, or WEBP) into a multi-page A4 PDF 1.4 document.
func imagesToPDF(imgList [][]byte) ([]byte, error) {
	if len(imgList) == 0 {
		return nil, fmt.Errorf("tidak ada gambar untuk dikonversi")
	}

	pages := make([]pdfPageImage, 0, len(imgList))
	var totalPixels int64
	for i, raw := range imgList {
		cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("gambar #%d: gagal membaca format gambar: %w", i+1, err)
		}
		pixels := int64(cfg.Width) * int64(cfg.Height)
		if cfg.Width <= 0 || cfg.Height <= 0 || pixels > topdfMaxImagePixels {
			return nil, fmt.Errorf("gambar #%d: dimensi tidak valid atau melebihi batas 64 megapiksel", i+1)
		}
		totalPixels += pixels
		if totalPixels > topdfMaxTotalPixels {
			return nil, fmt.Errorf("total gambar melebihi batas 128 megapiksel; bagi menjadi beberapa PDF")
		}
		page, err := preparePDFPageImage(raw)
		if err != nil {
			return nil, fmt.Errorf("gambar #%d: %w", i+1, err)
		}
		pages = append(pages, page)
	}
	return buildMultiImagePDF(pages), nil
}

func preparePDFPageImage(imgBytes []byte) (pdfPageImage, error) {
	if len(imgBytes) == 0 {
		return pdfPageImage{}, fmt.Errorf("gambar kosong")
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(imgBytes))
	if err != nil {
		return pdfPageImage{}, fmt.Errorf("gagal membaca format gambar: %w", err)
	}
	w, h := cfg.Width, cfg.Height
	if w <= 0 || h <= 0 || int64(w)*int64(h) > topdfMaxImagePixels {
		return pdfPageImage{}, fmt.Errorf("dimensi gambar tidak valid")
	}

	pageW, pageH := layoutExactImageBox(w, h)
	page := pdfPageImage{
		imgW: w, imgH: h, pageW: pageW, pageH: pageH,
	}
	// Embed compatible JPEGs directly to avoid another lossy encoding pass.
	if format == "jpeg" {
		switch cfg.ColorModel.Convert(color.White).(type) {
		case color.Gray:
			page.data, page.filter, page.colorSpace = imgBytes, "DCTDecode", "DeviceGray"
			return page, nil
		case color.YCbCr:
			page.data, page.filter, page.colorSpace = imgBytes, "DCTDecode", "DeviceRGB"
			return page, nil
		}
	}

	// Store other formats as losslessly compressed RGB at their original size.
	src, _, err := image.Decode(bytes.NewReader(imgBytes))
	if err != nil {
		return pdfPageImage{}, fmt.Errorf("gagal membaca gambar: %w", err)
	}
	canvas := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), src, src.Bounds().Min, draw.Over)
	var compressed bytes.Buffer
	zw := zlib.NewWriter(&compressed)
	row := make([]byte, w*3)
	for y := 0; y < h; y++ {
		pixels := canvas.Pix[y*canvas.Stride : y*canvas.Stride+w*4]
		for x := 0; x < w; x++ {
			copy(row[x*3:x*3+3], pixels[x*4:x*4+3])
		}
		if _, err := zw.Write(row); err != nil {
			_ = zw.Close()
			return pdfPageImage{}, fmt.Errorf("gagal mengompres gambar: %w", err)
		}
	}
	if err := zw.Close(); err != nil {
		return pdfPageImage{}, fmt.Errorf("gagal menyelesaikan gambar: %w", err)
	}
	page.data, page.filter, page.colorSpace = compressed.Bytes(), "FlateDecode", "DeviceRGB"
	return page, nil
}

// layoutExactImageBox sizes the PDF page to match the exact aspect ratio of the original image
// (zero white margins or cropping), while keeping page dimensions within comfortable viewer bounds.
func layoutExactImageBox(imgW, imgH int) (pageW, pageH float64) {
	pageW = float64(imgW) * 0.75
	pageH = float64(imgH) * 0.75
	maxSide := max(pageW, pageH)
	if maxSide > topdfMaxPagePoints {
		scale := topdfMaxPagePoints / maxSide
		pageW *= scale
		pageH *= scale
	} else if maxSide < topdfMinPagePoints && maxSide > 0 {
		scale := topdfMinPagePoints / maxSide
		pageW *= scale
		pageH *= scale
	}
	return pageW, pageH
}

func buildMultiImagePDF(pages []pdfPageImage) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n%\xE2\xE3\xCF\xD3\n")

	totalObjects := 2 + 3*len(pages)
	offsets := make([]int, totalObjects+1) // 1-indexed

	// 1: Catalog
	offsets[1] = buf.Len()
	buf.WriteString("1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	// 2: Pages
	kids := make([]string, len(pages))
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 3+i*3)
	}
	offsets[2] = buf.Len()
	fmt.Fprintf(&buf, "2 0 obj\n<< /Type /Pages /Kids [%s] /Count %d >>\nendobj\n", strings.Join(kids, " "), len(pages))

	// Per-page objects: Page (3+3i), Image XObject (4+3i), Content stream (5+3i)
	for i, p := range pages {
		pageObj := 3 + i*3
		imgObj := pageObj + 1
		contentObj := pageObj + 2

		offsets[pageObj] = buf.Len()
		fmt.Fprintf(&buf,
			"%d 0 obj\n<< /Type /Page /Parent 2 0 R /MediaBox [0 0 %.6f %.6f] /CropBox [0 0 %.6f %.6f] /Resources << /XObject << /Im0 %d 0 R >> >> /Contents %d 0 R >>\nendobj\n",
			pageObj, p.pageW, p.pageH, p.pageW, p.pageH, imgObj, contentObj,
		)

		offsets[imgObj] = buf.Len()
		fmt.Fprintf(&buf,
			"%d 0 obj\n<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /%s /BitsPerComponent 8 /Filter /%s /Length %d >>\nstream\n",
			imgObj, p.imgW, p.imgH, p.colorSpace, p.filter, len(p.data),
		)
		buf.Write(p.data)
		buf.WriteString("\nendstream\nendobj\n")

		// Use the same dimensions as the page boxes so every image edge
		// coincides with the page edge without clipping or empty margins.
		content := fmt.Sprintf("q %.6f 0 0 %.6f 0 0 cm /Im0 Do Q\n", p.pageW, p.pageH)
		offsets[contentObj] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n<< /Length %d >>\nstream\n%sendstream\nendobj\n", contentObj, len(content), content)
	}

	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", totalObjects+1)
	for i := 1; i <= totalObjects; i++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[i])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjects+1, xrefPos)

	return buf.Bytes()
}

// sanitizePDFFileName cleans an optional user-supplied filename and ensures a .pdf extension.
func sanitizePDFFileName(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return topdfDefaultFileName
	}
	base := filepath.Base(trimmed)
	ext := strings.ToLower(filepath.Ext(base))
	if ext == ".pdf" {
		base = strings.TrimSuffix(base, filepath.Ext(base))
	}

	var b strings.Builder
	for _, r := range base {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ' || r == '.':
			b.WriteByte('_')
		}
	}
	cleaned := strings.Trim(b.String(), "_-")
	if cleaned == "" {
		return topdfDefaultFileName
	}
	if len(cleaned) > 64 {
		cleaned = cleaned[:64]
	}
	return cleaned + ".pdf"
}

func extractImageDocumentForPDF(msg *waE2E.Message) *waE2E.DocumentMessage {
	msg = unwrapMessage(msg)
	if msg == nil {
		return nil
	}
	isImage := func(doc *waE2E.DocumentMessage) bool {
		if doc == nil {
			return false
		}
		switch strings.ToLower(strings.TrimSpace(doc.GetMimetype())) {
		case "image/jpeg", "image/png", "image/webp", "image/gif":
			return true
		}
		switch strings.ToLower(filepath.Ext(doc.GetFileName())) {
		case ".jpg", ".jpeg", ".png", ".webp", ".gif":
			return true
		}
		return false
	}
	if doc := msg.GetDocumentMessage(); isImage(doc) {
		return doc
	}
	if quoted := extractQuotedMessage(msg); quoted != nil && isImage(quoted.GetDocumentMessage()) {
		return quoted.GetDocumentMessage()
	}
	return nil
}

func (s *Service) handleToPDF(ctx context.Context, evt *events.Message, arg string) {
	qctx := quoteContext(evt)
	fileArg := strings.TrimSpace(arg)

	// 1. Reply to a WhatsApp album: convert all cached images in the album into one PDF.
	if albumID, isAlbum := extractQuotedAlbumID(evt.Message); isAlbum {
		albumImgs := s.albumCache.get(evt.Info.Chat.String(), albumID)
		if len(albumImgs) == 0 {
			msg := applyPrefix("Foto di album ini belum atau sudah tidak tersimpan di cache bot (dikirim sebelum bot aktif atau sudah lewat 15 menit).\nSilakan kirim ulang album fotonya lalu reply dengan `.topdf`.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		downloaded := make([][]byte, 0, len(albumImgs))
		for i, imgMsg := range albumImgs {
			imgBytes, err := s.downloadMedia(ctx, imgMsg)
			if err != nil {
				s.log.Errorf("Failed to download album image #%d for topdf: %v", i+1, err)
				msg := applyPrefix(fmt.Sprintf("Gagal mengunduh foto #%d dari album. Silakan coba lagi.", i+1), s.cfg.ReplyPrefix)
				_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
				return
			}
			downloaded = append(downloaded, imgBytes)
		}
		s.sendCompiledPDF(ctx, evt, downloaded, fileArg)
		return
	}

	// 2. Direct image with .topdf caption, or reply to a single image.
	if imgMsg := extractImageMessage(evt.Message); imgMsg != nil {
		imgBytes, err := s.downloadMedia(ctx, imgMsg)
		if err != nil {
			s.log.Errorf("Failed to download image for topdf: %v", err)
			msg := applyPrefix("Gagal mengunduh gambar. Silakan coba lagi.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		s.sendCompiledPDF(ctx, evt, [][]byte{imgBytes}, fileArg)
		return
	}

	// 3. Image sent as a document retains the original WhatsApp file resolution.
	if doc := extractImageDocumentForPDF(evt.Message); doc != nil {
		imgBytes, err := s.downloadMedia(ctx, doc)
		if err != nil {
			s.log.Errorf("Failed to download image document for topdf: %v", err)
			msg := applyPrefix("Gagal mengunduh file gambar. Silakan coba lagi.", s.cfg.ReplyPrefix)
			_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
			return
		}
		s.sendCompiledPDF(ctx, evt, [][]byte{imgBytes}, fileArg)
		return
	}

	// 4. No image or album attached/replied: show clear usage.
	msg := applyPrefix("Untuk kualitas asli, kirim foto sebagai Dokumen, lalu reply dengan `.topdf [nama_file]`. Foto dan album biasa juga bisa digunakan.", s.cfg.ReplyPrefix)
	if _, err := s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx)); err != nil {
		s.log.Errorf("Failed to send topdf usage reply: %v", err)
	}
}

func (s *Service) sendCompiledPDF(ctx context.Context, evt *events.Message, images [][]byte, fileArg string) {
	qctx := quoteContext(evt)
	pdfBytes, err := imagesToPDF(images)
	if err != nil {
		markCommandFailed(ctx)
		s.log.Warnf("Image to PDF conversion failed: %v", err)
		msg := applyPrefix("Gagal mengonversi gambar ke PDF. Pastikan semua file berupa gambar yang valid.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}

	fileName := sanitizePDFFileName(fileArg)
	caption := applyPrefix(fmt.Sprintf("Berhasil menggabungkan %d halaman ke %s", len(images), fileName), s.cfg.ReplyPrefix)
	if err := s.sendDocumentReply(ctx, evt, pdfBytes, "application/pdf", fileName, caption); err != nil {
		markCommandFailed(ctx)
		s.log.Errorf("Failed to send PDF document: %v", err)
		msg := applyPrefix("Gagal mengirim file PDF. Silakan coba lagi.", s.cfg.ReplyPrefix)
		_, _ = s.sendMessage(ctx, evt.Info.Chat, buildTextReply(msg, qctx))
		return
	}
	s.log.Infof("Sent PDF document %s (%d pages, %d bytes) to %s", fileName, len(images), len(pdfBytes), evt.Info.Chat.String())
}
