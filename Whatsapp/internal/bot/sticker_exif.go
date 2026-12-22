package bot

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
)

const (
	defaultStickerPackID        = "id.pibot.sticker"
	defaultStickerPackName      = "sticker by"
	defaultStickerPackPublisher = "Pibot.id"
)

type webpChunk struct {
	id   [4]byte
	data []byte
}

type stickerPackMetadata struct {
	PackID        string   `json:"sticker-pack-id"`
	PackName      string   `json:"sticker-pack-name"`
	PackPublisher string   `json:"sticker-pack-publisher"`
	Emojis        []string `json:"emojis,omitempty"`
}

// withDefaultStickerEXIF embeds the default Pibot.id WhatsApp sticker pack metadata into a WebP image.
func withDefaultStickerEXIF(webpData []byte) ([]byte, error) {
	return injectStickerPackEXIF(webpData, defaultStickerPackID, defaultStickerPackName, defaultStickerPackPublisher)
}

func (s *Service) stickerPackMetadata() (string, string) {
	if s != nil {
		if guard := s.currentGuard(); guard != nil {
			return guard.Policy.EffectiveStickerPack()
		}
	}
	return defaultStickerPackName, defaultStickerPackPublisher
}

// applyStickerPackEXIF applies the bot's configured sticker pack metadata if customized.
func (s *Service) applyStickerPackEXIF(webpData []byte) []byte {
	name, pub := s.stickerPackMetadata()
	if name == defaultStickerPackName && pub == defaultStickerPackPublisher {
		return webpData
	}
	out, err := injectStickerPackEXIF(webpData, defaultStickerPackID, name, pub)
	if err != nil {
		return webpData
	}
	return out
}

// injectStickerPackEXIF inserts or replaces the WhatsApp EXIF metadata chunk in a RIFF WebP container.
func injectStickerPackEXIF(webpData []byte, packID, packName, publisher string) ([]byte, error) {
	chunks, err := parseWebPChunks(webpData)
	if err != nil {
		return nil, err
	}

	filtered := make([]webpChunk, 0, len(chunks)+2)
	hasALPH := false
	for _, ch := range chunks {
		if ch.id == [4]byte{'E', 'X', 'I', 'F'} {
			continue
		}
		if ch.id == [4]byte{'A', 'L', 'P', 'H'} {
			hasALPH = true
		}
		filtered = append(filtered, ch)
	}
	if len(filtered) == 0 {
		return nil, fmt.Errorf("webp has no image chunks")
	}

	if filtered[0].id == [4]byte{'V', 'P', '8', 'X'} {
		if len(filtered[0].data) < 10 {
			return nil, fmt.Errorf("invalid VP8X chunk length: %d", len(filtered[0].data))
		}
		vp8x := append([]byte(nil), filtered[0].data...)
		vp8x[0] |= 0x08 // Set EXIF bit.
		filtered[0].data = vp8x
	} else {
		vp8x, err := buildVP8XChunk(filtered, hasALPH)
		if err != nil {
			return nil, err
		}
		filtered = append([]webpChunk{vp8x}, filtered...)
	}

	exifPayload, err := buildWhatsAppStickerEXIF(packID, packName, publisher)
	if err != nil {
		return nil, err
	}
	filtered = append(filtered, webpChunk{
		id:   [4]byte{'E', 'X', 'I', 'F'},
		data: exifPayload,
	})

	return encodeWebPChunks(filtered), nil
}

func parseWebPChunks(data []byte) ([]webpChunk, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WEBP" {
		return nil, fmt.Errorf("invalid RIFF/WEBP header")
	}

	var chunks []webpChunk
	pos := 12
	for pos+8 <= len(data) {
		var id [4]byte
		copy(id[:], data[pos:pos+4])
		size := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		pos += 8
		if size < 0 || pos+size > len(data) {
			return nil, fmt.Errorf("truncated webp chunk %q", string(id[:]))
		}
		payload := make([]byte, size)
		copy(payload, data[pos:pos+size])
		chunks = append(chunks, webpChunk{id: id, data: payload})
		pos += size
		if size%2 == 1 && pos < len(data) {
			pos++
		}
	}
	return chunks, nil
}

func buildVP8XChunk(chunks []webpChunk, hasALPH bool) (webpChunk, error) {
	var wMinus1, hMinus1 uint32
	hasAlpha := hasALPH
	found := false

	for _, ch := range chunks {
		switch ch.id {
		case [4]byte{'V', 'P', '8', 'L'}:
			if len(ch.data) < 5 || ch.data[0] != 0x2f {
				return webpChunk{}, fmt.Errorf("invalid VP8L header")
			}
			bits := binary.LittleEndian.Uint32(ch.data[1:5])
			wMinus1 = bits & 0x3FFF
			hMinus1 = (bits >> 14) & 0x3FFF
			if (bits & (1 << 28)) != 0 {
				hasAlpha = true
			}
			found = true
		case [4]byte{'V', 'P', '8', ' '}:
			if len(ch.data) < 10 || ch.data[3] != 0x9d || ch.data[4] != 0x01 || ch.data[5] != 0x2a {
				return webpChunk{}, fmt.Errorf("invalid VP8 header")
			}
			w := uint32(binary.LittleEndian.Uint16(ch.data[6:8]) & 0x3FFF)
			h := uint32(binary.LittleEndian.Uint16(ch.data[8:10]) & 0x3FFF)
			if w == 0 || h == 0 {
				return webpChunk{}, fmt.Errorf("invalid VP8 dimensions %dx%d", w, h)
			}
			wMinus1 = w - 1
			hMinus1 = h - 1
			found = true
		}
		if found {
			break
		}
	}

	if !found {
		return webpChunk{}, fmt.Errorf("cannot determine webp dimensions for VP8X")
	}

	payload := make([]byte, 10)
	payload[0] = 0x08 // EXIF flag
	if hasAlpha {
		payload[0] |= 0x10 // Alpha flag
	}
	payload[4] = byte(wMinus1)
	payload[5] = byte(wMinus1 >> 8)
	payload[6] = byte(wMinus1 >> 16)
	payload[7] = byte(hMinus1)
	payload[8] = byte(hMinus1 >> 8)
	payload[9] = byte(hMinus1 >> 16)

	return webpChunk{
		id:   [4]byte{'V', 'P', '8', 'X'},
		data: payload,
	}, nil
}

func buildWhatsAppStickerEXIF(packID, packName, publisher string) ([]byte, error) {
	meta := stickerPackMetadata{
		PackID:        packID,
		PackName:      packName,
		PackPublisher: publisher,
		Emojis:        []string{"✨"},
	}
	jsonBytes, err := json.Marshal(meta)
	if err != nil {
		return nil, fmt.Errorf("marshal sticker exif json: %w", err)
	}

	header := []byte{
		0x49, 0x49, 0x2A, 0x00, // Little-endian TIFF
		0x08, 0x00, 0x00, 0x00, // Offset to first IFD
		0x01, 0x00, // 1 IFD entry
		0x41, 0x57, // Tag 0x5741
		0x07, 0x00, // Type UNDEFINED
		0x00, 0x00, 0x00, 0x00, // Length (filled below)
		0x16, 0x00, 0x00, 0x00, // Offset to value (22)
	}
	binary.LittleEndian.PutUint32(header[14:18], uint32(len(jsonBytes)))

	out := make([]byte, 0, len(header)+len(jsonBytes))
	out = append(out, header...)
	out = append(out, jsonBytes...)
	return out, nil
}

func encodeWebPChunks(chunks []webpChunk) []byte {
	riffPayloadSize := 4 // "WEBP"
	for _, ch := range chunks {
		riffPayloadSize += 8 + len(ch.data)
		if len(ch.data)%2 == 1 {
			riffPayloadSize++
		}
	}

	var buf bytes.Buffer
	buf.Grow(8 + riffPayloadSize)
	buf.WriteString("RIFF")
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(riffPayloadSize))
	buf.Write(lenBuf[:])
	buf.WriteString("WEBP")

	for _, ch := range chunks {
		buf.Write(ch.id[:])
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(ch.data)))
		buf.Write(lenBuf[:])
		buf.Write(ch.data)
		if len(ch.data)%2 == 1 {
			buf.WriteByte(0)
		}
	}
	return buf.Bytes()
}
