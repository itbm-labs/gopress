// Package imagemeta removes metadata, such as the location of a photo, from media files
// without a change to the picture itself.
package imagemeta

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/draw"
)

// ErrDamaged is the error for a file that does not follow its format.
var ErrDamaged = errors.New("the file is damaged")

var (
	exifHeader   = []byte("Exif\x00\x00")
	iccHeader    = []byte("ICC_PROFILE\x00")
	pngSignature = []byte("\x89PNG\r\n\x1a\n")
)

// Strip returns data without its EXIF, XMP, and IPTC metadata, and without the user data
// of videos. It keeps color profiles and the orientation, which viewers need to show the
// picture correctly. Files of other formats stay the same.
func Strip(data []byte) ([]byte, error) {
	switch {
	case isJPEG(data):
		return stripJPEG(data)
	case bytes.HasPrefix(data, pngSignature):
		return stripPNG(data)
	case isWebP(data):
		return stripWebP(data)
	case isBMFF(data):
		return stripBMFF(data)
	}
	return data, nil
}

// Orientation returns the EXIF orientation of a JPEG, PNG, or WebP image, from 1 to 8.
// It returns 1, which is the normal orientation, when the image has none.
func Orientation(data []byte) int {
	var exif []byte
	find := func(part []byte) {
		if exif == nil {
			exif = part
		}
	}
	switch {
	case isJPEG(data):
		_, _ = walkJPEG(data, func(marker byte, payload []byte) bool {
			if marker == 0xE1 && bytes.HasPrefix(payload, exifHeader) {
				find(payload)
			}
			return true
		})
	case bytes.HasPrefix(data, pngSignature):
		_ = walkPNG(data, func(kind string, payload, _ []byte) {
			if kind == "eXIf" {
				find(payload)
			}
		})
	case isWebP(data):
		_ = walkWebP(data, func(kind string, payload, _ []byte) {
			if kind == "EXIF" {
				find(payload)
			}
		})
	}
	return tiffOrientation(bytes.TrimPrefix(exif, exifHeader))
}

// Upright returns img turned and mirrored as an EXIF orientation asks.
func Upright(img image.Image, orientation int) image.Image {
	if orientation < 2 || orientation > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	src := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(src, src.Bounds(), img, b.Min, draw.Src)
	outW, outH := w, h
	if orientation >= 5 {
		outW, outH = h, w
	}
	out := image.NewRGBA(image.Rect(0, 0, outW, outH))
	for y := range h {
		for x := range w {
			dx, dy := x, y
			switch orientation {
			case 2:
				dx = w - 1 - x
			case 3:
				dx, dy = w-1-x, h-1-y
			case 4:
				dy = h - 1 - y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = h-1-y, x
			case 7:
				dx, dy = h-1-y, w-1-x
			case 8:
				dx, dy = y, w-1-x
			}
			out.SetRGBA(dx, dy, src.RGBAAt(x, y))
		}
	}
	return out
}

// tiffOrientation reads the orientation tag from the first directory of a TIFF structure.
func tiffOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var order binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		order = binary.LittleEndian
	case "MM":
		order = binary.BigEndian
	default:
		return 1
	}
	start := uint64(order.Uint32(tiff[4:]))
	if start+2 > uint64(len(tiff)) {
		return 1
	}
	entries := tiff[start+2:]
	for range order.Uint16(tiff[start:]) {
		if len(entries) < 12 {
			break
		}
		if order.Uint16(entries) == 0x0112 {
			if o := int(order.Uint16(entries[8:])); o >= 1 && o <= 8 {
				return o
			}
			break
		}
		entries = entries[12:]
	}
	return 1
}

// orientationTIFF returns a TIFF structure that holds only an orientation.
func orientationTIFF(orientation int) []byte {
	return []byte{
		'M', 'M', 0, 42, 0, 0, 0, 8, // header
		0, 1, // one entry: tag 0x0112, one SHORT
		0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, byte(orientation), 0, 0,
		0, 0, 0, 0, // no other directory
	}
}

func isJPEG(data []byte) bool { return bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}) }

// walkJPEG calls keep for each segment and returns the file without the segments for
// which keep returns false, and without the data after the end of the picture. Phones put
// more pictures and videos there, with their own metadata.
func walkJPEG(data []byte, keep func(marker byte, payload []byte) bool) ([]byte, error) {
	out := append(make([]byte, 0, len(data)), data[:2]...)
	pos := 2
	for {
		if pos >= len(data) || data[pos] != 0xFF {
			return nil, ErrDamaged
		}
		for pos < len(data) && data[pos] == 0xFF { // fill bytes can come before a marker
			pos++
		}
		if pos >= len(data) {
			return nil, ErrDamaged
		}
		marker := data[pos]
		pos++
		if marker == 0xD9 {
			return append(out, 0xFF, 0xD9), nil
		}
		if marker == 0x01 || marker >= 0xD0 && marker <= 0xD7 {
			out = append(out, 0xFF, marker)
			continue
		}
		if pos+2 > len(data) {
			return nil, ErrDamaged
		}
		end := pos + int(binary.BigEndian.Uint16(data[pos:]))
		if end < pos+2 || end > len(data) {
			return nil, ErrDamaged
		}
		if keep(marker, data[pos+2:end]) {
			out = append(out, 0xFF, marker)
			out = append(out, data[pos:end]...)
		}
		pos = end
		if marker != 0xDA {
			continue
		}
		// Compressed data follows a start-of-scan segment, up to the next real marker.
		scan := pos
		for pos+1 < len(data) && (data[pos] != 0xFF || data[pos+1] == 0 || data[pos+1] == 0xFF || data[pos+1] >= 0xD0 && data[pos+1] <= 0xD7) {
			pos++
		}
		if pos+1 >= len(data) {
			// Viewers show the picture of a file that is cut off here.
			return append(out, data[scan:]...), nil
		}
		out = append(out, data[scan:pos]...)
	}
}

func stripJPEG(data []byte) ([]byte, error) {
	orientation := Orientation(data)
	out, err := walkJPEG(data, func(marker byte, payload []byte) bool {
		switch {
		case marker == 0xE0 || marker == 0xEE: // JFIF and Adobe color information
			return true
		case marker == 0xE2:
			return bytes.HasPrefix(payload, iccHeader)
		}
		return marker != 0xFE && (marker < 0xE1 || marker > 0xEF)
	})
	if err != nil || orientation == 1 {
		return out, err
	}
	payload := append(bytes.Clone(exifHeader), orientationTIFF(orientation)...)
	segment := binary.BigEndian.AppendUint16([]byte{0xFF, 0xE1}, uint16(len(payload)+2))
	segment = append(segment, payload...)
	return bytes.Join([][]byte{out[:2], segment, out[2:]}, nil), nil
}

// walkPNG calls visit for each chunk with its type, its payload, and all its bytes.
func walkPNG(data []byte, visit func(kind string, payload, chunk []byte)) error {
	rest := data[len(pngSignature):]
	for len(rest) >= 12 {
		size := uint64(binary.BigEndian.Uint32(rest)) + 12
		if size > uint64(len(rest)) {
			return ErrDamaged
		}
		kind := string(rest[4:8])
		visit(kind, rest[8:size-4], rest[:size])
		if kind == "IEND" {
			return nil
		}
		rest = rest[size:]
	}
	return ErrDamaged
}

func stripPNG(data []byte) ([]byte, error) {
	orientation := Orientation(data)
	out := append(make([]byte, 0, len(data)), pngSignature...)
	err := walkPNG(data, func(kind string, _, chunk []byte) {
		switch kind {
		case "eXIf", "tEXt", "zTXt", "iTXt", "tIME":
			return
		}
		out = append(out, chunk...)
		if kind == "IHDR" && orientation != 1 {
			body := append([]byte("eXIf"), orientationTIFF(orientation)...)
			out = binary.BigEndian.AppendUint32(out, uint32(len(body)-4))
			out = append(out, body...)
			out = binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(body))
		}
	})
	return out, err
}

func isWebP(data []byte) bool {
	return len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP"
}

// walkWebP calls visit for each chunk with its type, its payload, and all its bytes.
func walkWebP(data []byte, visit func(kind string, payload, chunk []byte)) error {
	end := uint64(binary.LittleEndian.Uint32(data[4:])) + 8
	if end < 12 || end > uint64(len(data)) {
		return ErrDamaged
	}
	rest := data[12:end]
	for len(rest) >= 8 {
		size := uint64(binary.LittleEndian.Uint32(rest[4:]))
		padded := 8 + size + size%2
		if 8+size > uint64(len(rest)) {
			return ErrDamaged
		}
		padded = min(padded, uint64(len(rest)))
		visit(string(rest[:4]), rest[8:8+size], rest[:padded])
		rest = rest[padded:]
	}
	return nil
}

func stripWebP(data []byte) ([]byte, error) {
	const flagEXIF, flagXMP = 0x08, 0x04
	orientation := Orientation(data)
	out := append(make([]byte, 0, len(data)), data[:12]...)
	extended := false
	err := walkWebP(data, func(kind string, payload, chunk []byte) {
		switch kind {
		case "EXIF", "XMP ":
			return
		case "VP8X":
			if len(payload) > 0 {
				extended = true
				chunk = bytes.Clone(chunk)
				chunk[8] &^= flagEXIF | flagXMP
				if orientation != 1 {
					chunk[8] |= flagEXIF
				}
			}
		}
		out = append(out, chunk...)
	})
	if err != nil {
		return nil, err
	}
	if extended && orientation != 1 {
		if len(out)%2 == 1 {
			out = append(out, 0)
		}
		tiff := orientationTIFF(orientation)
		out = append(out, "EXIF"...)
		out = binary.LittleEndian.AppendUint32(out, uint32(len(tiff)))
		out = append(out, tiff...)
	}
	binary.LittleEndian.PutUint32(out[4:], uint32(len(out)-8))
	return out, nil
}
