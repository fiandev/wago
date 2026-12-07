package wa

import (
	"bytes"
	"encoding/binary"
	"encoding/json"

	"github.com/google/uuid"

	"github.com/fiandev/wago/internal/model"
)

const (
	vp8xFlagEXIF  byte = 0x08
	vp8xFlagAlpha byte = 0x10
)

type riffChunk struct {
	fourcc  [4]byte
	payload []byte
}

type stickerExifPayload struct {
	StickerPackID        string   `json:"sticker-pack-id"`
	StickerPackName      string   `json:"sticker-pack-name"`
	StickerPackPublisher string   `json:"sticker-pack-publisher"`
	Emojis               []string `json:"emojis,omitempty"`
}

// ApplyStickerWatermark embeds WhatsApp sticker pack metadata (EXIF chunk) into a WebP image.
// If no metadata is requested, the input bytes are returned unchanged.
func ApplyStickerWatermark(data []byte, pack, author, packID *string, emojis []string) ([]byte, error) {
	hasPack := pack != nil && *pack != ""
	hasAuthor := author != nil && *author != ""
	hasPackID := packID != nil && *packID != ""
	if !hasPack && !hasAuthor && !hasPackID && len(emojis) == 0 {
		return data, nil
	}
	if !isWebP(data) {
		return nil, &model.BadRequestError{Message: "Sticker watermark requires WebP image input"}
	}

	resolvedPackID := ""
	if packID != nil {
		resolvedPackID = *packID
	}
	if resolvedPackID == "" {
		resolvedPackID = uuid.NewString()
	}
	packName := ""
	if pack != nil {
		packName = *pack
	}
	publisher := ""
	if author != nil {
		publisher = *author
	}

	exif, err := buildWhatsAppStickerEXIF(resolvedPackID, packName, publisher, emojis)
	if err != nil {
		return nil, err
	}
	return injectWebPEXIF(data, exif)
}

func isWebP(data []byte) bool {
	return len(data) >= 12 && string(data[0:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

func buildWhatsAppStickerEXIF(packID, packName, publisher string, emojis []string) ([]byte, error) {
	payload := stickerExifPayload{
		StickerPackID:        packID,
		StickerPackName:      packName,
		StickerPackPublisher: publisher,
		Emojis:               emojis,
	}
	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	header := []byte{
		0x49, 0x49, 0x2A, 0x00, 0x08, 0x00, 0x00, 0x00,
		0x01, 0x00, 0x41, 0x57, 0x07, 0x00,
	}
	out := make([]byte, 0, len(header)+8+len(jsonBytes))
	out = append(out, header...)
	var lenBuf [4]byte
	binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(jsonBytes)))
	out = append(out, lenBuf[:]...)
	binary.LittleEndian.PutUint32(lenBuf[:], 0x16)
	out = append(out, lenBuf[:]...)
	out = append(out, jsonBytes...)
	return out, nil
}

func injectWebPEXIF(webp, exif []byte) ([]byte, error) {
	chunks, err := parseRIFFChunks(webp)
	if err != nil {
		return nil, err
	}
	filtered := make([]riffChunk, 0, len(chunks)+2)
	for _, c := range chunks {
		if string(c.fourcc[:]) != "EXIF" {
			filtered = append(filtered, c)
		}
	}
	chunks = filtered

	if len(chunks) > 0 && string(chunks[0].fourcc[:]) == "VP8X" {
		if len(chunks[0].payload) < 10 {
			return nil, &model.BadRequestError{Message: "Malformed VP8X chunk"}
		}
		chunks[0].payload[0] |= vp8xFlagEXIF
	} else {
		w, h, hasAlpha, err := inferWebPCanvasInfo(chunks)
		if err != nil {
			return nil, err
		}
		vp8x := buildVP8XChunk(w, h, hasAlpha)
		chunks = append([]riffChunk{{fourcc: [4]byte{'V', 'P', '8', 'X'}, payload: vp8x}}, chunks...)
	}
	chunks = append(chunks, riffChunk{fourcc: [4]byte{'E', 'X', 'I', 'F'}, payload: exif})
	return serializeRIFFWebP(chunks), nil
}

func parseRIFFChunks(webp []byte) ([]riffChunk, error) {
	var chunks []riffChunk
	pos := 12
	for pos+8 <= len(webp) {
		var fourcc [4]byte
		copy(fourcc[:], webp[pos:pos+4])
		size := int(binary.LittleEndian.Uint32(webp[pos+4 : pos+8]))
		pos += 8
		if pos+size > len(webp) {
			return nil, &model.BadRequestError{Message: "Truncated WebP chunk"}
		}
		payload := make([]byte, size)
		copy(payload, webp[pos:pos+size])
		chunks = append(chunks, riffChunk{fourcc: fourcc, payload: payload})
		pos += size + (size % 2)
	}
	return chunks, nil
}

func inferWebPCanvasInfo(chunks []riffChunk) (uint32, uint32, bool, error) {
	hasAlphaChunk := false
	for _, c := range chunks {
		if string(c.fourcc[:]) == "ALPH" {
			hasAlphaChunk = true
			break
		}
	}
	for _, c := range chunks {
		tag := string(c.fourcc[:])
		if tag == "VP8L" && len(c.payload) >= 5 && c.payload[0] == 0x2F {
			bits := binary.LittleEndian.Uint32(c.payload[1:5])
			w := (bits & 0x3FFF) + 1
			h := ((bits >> 14) & 0x3FFF) + 1
			alpha := ((bits >> 28) & 1) != 0
			return w, h, alpha, nil
		}
		if tag == "VP8 " && len(c.payload) >= 10 && c.payload[3] == 0x9D && c.payload[4] == 0x01 && c.payload[5] == 0x2A {
			w := uint32(binary.LittleEndian.Uint16(c.payload[6:8]) & 0x3FFF)
			h := uint32(binary.LittleEndian.Uint16(c.payload[8:10]) & 0x3FFF)
			return w, h, hasAlphaChunk, nil
		}
	}
	return 0, 0, false, &model.BadRequestError{Message: "Unable to read WebP dimensions"}
}

func buildVP8XChunk(width, height uint32, hasAlpha bool) []byte {
	w := uint32(0)
	if width > 0 {
		w = width - 1
	}
	h := uint32(0)
	if height > 0 {
		h = height - 1
	}
	flags := vp8xFlagEXIF
	if hasAlpha {
		flags |= vp8xFlagAlpha
	}
	return []byte{
		flags, 0x00, 0x00, 0x00,
		byte(w), byte(w >> 8), byte(w >> 16),
		byte(h), byte(h >> 8), byte(h >> 16),
	}
}

func serializeRIFFWebP(chunks []riffChunk) []byte {
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	buf.Write([]byte{0, 0, 0, 0})
	buf.WriteString("WEBP")
	var lenBuf [4]byte
	for _, c := range chunks {
		buf.Write(c.fourcc[:])
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(len(c.payload)))
		buf.Write(lenBuf[:])
		buf.Write(c.payload)
		if len(c.payload)%2 == 1 {
			buf.WriteByte(0x00)
		}
	}
	out := buf.Bytes()
	binary.LittleEndian.PutUint32(out[4:8], uint32(len(out)-8))
	return out
}
