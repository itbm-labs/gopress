package imagemeta_test

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"testing"

	"github.com/itbm-labs/gopress/internal/imagemeta"
)

const secret = "GPS 51.5N 0.1W"

// exif returns a TIFF structure with an orientation, followed by a location.
func exif(orientation byte) []byte {
	return append([]byte{'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, orientation, 0, 0, 0, 0, 0, 0, 0}, secret...)
}

func picture() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 4, 2))
	img.Set(0, 0, color.White)
	return img
}

func segment(marker byte, payload string) []byte {
	return append(binary.BigEndian.AppendUint16([]byte{0xFF, marker}, uint16(len(payload)+2)), payload...)
}

func strip(t *testing.T, data []byte) []byte {
	t.Helper()
	out, err := imagemeta.Strip(data)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(out, []byte(secret)) {
		t.Error("the metadata is still in the file")
	}
	return out
}

func TestJPEG(t *testing.T) {
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, picture(), nil); err != nil {
		t.Fatal(err)
	}
	plain := buf.Bytes()
	data := bytes.Join([][]byte{
		plain[:2],
		segment(0xE1, "Exif\x00\x00"+string(exif(6))),
		segment(0xE1, "http://ns.adobe.com/xap/1.0/\x00"+secret),
		segment(0xE2, "ICC_PROFILE\x00\x01\x01profile"),
		segment(0xE2, "MPF\x00"+secret),
		segment(0xED, "Photoshop 3.0\x00"+secret),
		segment(0xFE, secret),
		plain[2:],
		[]byte(secret), // such as the video of a motion photo
	}, nil)

	out := strip(t, data)
	if !bytes.Contains(out, []byte("ICC_PROFILE")) {
		t.Error("the color profile is gone")
	}
	if got := imagemeta.Orientation(out); got != 6 {
		t.Errorf("orientation = %d, want 6", got)
	}
	if _, err := jpeg.Decode(bytes.NewReader(out)); err != nil {
		t.Errorf("decode: %v", err)
	}
	if again := strip(t, plain); !bytes.Equal(again, plain) {
		t.Error("a file without metadata changed")
	}
	if _, err := imagemeta.Strip(data[:40]); err == nil {
		t.Error("accepted a damaged file")
	}
}

func TestPNG(t *testing.T) {
	var buf bytes.Buffer
	if err := png.Encode(&buf, picture()); err != nil {
		t.Fatal(err)
	}
	chunk := func(kind string, payload []byte) []byte {
		body := append([]byte(kind), payload...)
		out := append(binary.BigEndian.AppendUint32(nil, uint32(len(payload))), body...)
		return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(body))
	}
	plain := buf.Bytes()
	const headerEnd = 8 + 25
	out := strip(t, bytes.Join([][]byte{plain[:headerEnd], chunk("eXIf", exif(3)), chunk("tEXt", []byte(secret)), plain[headerEnd:]}, nil))
	if got := imagemeta.Orientation(out); got != 3 {
		t.Errorf("orientation = %d, want 3", got)
	}
	if _, err := png.Decode(bytes.NewReader(out)); err != nil {
		t.Errorf("decode: %v", err)
	}
}

func TestWebP(t *testing.T) {
	chunk := func(kind string, payload []byte) []byte {
		out := append(binary.LittleEndian.AppendUint32([]byte(kind), uint32(len(payload))), payload...)
		if len(payload)%2 == 1 {
			out = append(out, 0)
		}
		return out
	}
	body := bytes.Join([][]byte{
		[]byte("WEBP"), chunk("VP8X", []byte{0x0C, 0, 0, 0, 3, 0, 0, 1, 0, 0}), chunk("VP8 ", []byte("pixels")),
		chunk("EXIF", exif(8)), chunk("XMP ", []byte(secret+"!")),
	}, nil)
	out := strip(t, append(binary.LittleEndian.AppendUint32([]byte("RIFF"), uint32(len(body))), body...))
	if got := imagemeta.Orientation(out); got != 8 {
		t.Errorf("orientation = %d, want 8", got)
	}
	if out[20] != 0x08 || int(binary.LittleEndian.Uint32(out[4:]))+8 != len(out) {
		t.Errorf("wrong flags %#x or file size", out[20])
	}
}

func bmff(kind string, parts ...[]byte) []byte {
	payload := bytes.Join(parts, nil)
	return append(append(binary.BigEndian.AppendUint32(nil, uint32(len(payload)+8)), kind...), payload...)
}

func TestHEIC(t *testing.T) {
	ftyp := bmff("ftyp", []byte("heic\x00\x00\x00\x00"))
	infe := func(id byte, kind, rest string) []byte {
		return bmff("infe", []byte{2, 0, 0, 0, 0, id, 0, 0}, []byte(kind), []byte("\x00"+rest))
	}
	build := func(offset uint32) []byte {
		at := func(id byte, start uint32, size int) []byte {
			out := binary.BigEndian.AppendUint32([]byte{0, id, 0, 0, 0, 1}, start)
			return binary.BigEndian.AppendUint32(out, uint32(size))
		}
		meta := bmff("meta", make([]byte, 4),
			bmff("iinf", []byte{0, 0, 0, 0, 0, 3}, infe(1, "hvc1", ""), infe(2, "Exif", ""), infe(3, "mime", "application/rdf+xml\x00")),
			bmff("iloc", []byte{0, 0, 0, 0, 0x44, 0, 0, 3},
				at(1, offset, 6), at(2, offset+6, len(secret)), at(3, offset+6+uint32(len(secret)), len(secret))),
		)
		return bytes.Join([][]byte{ftyp, meta, bmff("mdat", []byte("pixels"+secret+secret))}, nil)
	}
	offset := uint32(len(build(0)) - 6 - 2*len(secret))
	data := build(offset)
	out := strip(t, data)
	if len(out) != len(data) || !bytes.Contains(out, []byte("pixels")) {
		t.Error("the picture changed")
	}
}

func TestMP4(t *testing.T) {
	data := bytes.Join([][]byte{
		bmff("ftyp", []byte("isom\x00\x00\x00\x00")),
		bmff("moov", bmff("mvhd", []byte("times")), bmff("trak", bmff("udta", []byte(secret))), bmff("meta", []byte(secret))),
		bmff("mdat", []byte("frames")),
	}, nil)
	out := strip(t, data)
	if len(out) != len(data) || !bytes.Contains(out, []byte("times")) || !bytes.Contains(out, []byte("frames")) {
		t.Error("the video changed")
	}
}

func TestUpright(t *testing.T) {
	for orientation, want := range map[int]image.Point{
		1: {0, 0}, 2: {3, 0}, 3: {3, 1}, 4: {0, 1}, 5: {0, 0}, 6: {1, 0}, 7: {1, 3}, 8: {0, 3},
	} {
		out := imagemeta.Upright(picture(), orientation)
		if r, _, _, _ := out.At(want.X, want.Y).RGBA(); r == 0 {
			t.Errorf("orientation %d: the top left corner is not at %v", orientation, want)
		}
		if tall := out.Bounds().Dy() == 4; tall != (orientation >= 5) {
			t.Errorf("orientation %d: size %v", orientation, out.Bounds())
		}
	}
}

func FuzzStrip(f *testing.F) {
	f.Add([]byte("\xFF\xD8\xFF\xE1\x00\x04ab\xFF\xD9"))
	f.Add([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\x00IEND\x00\x00\x00\x00"))
	f.Add([]byte("RIFF\x0c\x00\x00\x00WEBPVP8X\x00\x00\x00\x00"))
	f.Add(bytes.Join([][]byte{bmff("ftyp", []byte("heic")), bmff("meta", make([]byte, 4), bmff("iinf", make([]byte, 6)), bmff("iloc", make([]byte, 8)))}, nil))
	f.Fuzz(func(_ *testing.T, data []byte) {
		_, _ = imagemeta.Strip(data)
		_ = imagemeta.Orientation(data)
	})
}
