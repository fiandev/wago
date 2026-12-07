package wa

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestApplyStickerWatermark(t *testing.T) {
	vp8l := []byte{0x2F, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	var sz [4]byte
	binary.LittleEndian.PutUint32(sz[:], uint32(4+8+len(vp8l)))
	buf.Write(sz[:])
	buf.WriteString("WEBP")
	buf.WriteString("VP8L")
	binary.LittleEndian.PutUint32(sz[:], uint32(len(vp8l)))
	buf.Write(sz[:])
	buf.Write(vp8l)
	webp := buf.Bytes()

	// No metadata -> unchanged
	unchanged, err := ApplyStickerWatermark(webp, nil, nil, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !bytes.Equal(unchanged, webp) {
		t.Fatal("expected unchanged bytes when no metadata is given")
	}

	pack := "Pack"
	author := "Author"
	out, err := ApplyStickerWatermark(webp, &pack, &author, nil, []string{"🔥"})
	if err != nil {
		t.Fatalf("ApplyStickerWatermark: %v", err)
	}
	if !bytes.Contains(out, []byte("VP8X")) || !bytes.Contains(out, []byte("EXIF")) || !bytes.Contains(out, []byte("Pack")) {
		t.Fatal("expected VP8X and EXIF chunks with pack name")
	}
}
