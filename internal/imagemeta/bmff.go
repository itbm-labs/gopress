package imagemeta

import (
	"bytes"
	"encoding/binary"
	"slices"
)

// HEIC, AVIF, MP4, and QuickTime files consist of boxes (ISO/IEC 14496-12). Other boxes
// refer to positions in the file, so this code overwrites metadata and does not move data.

func isBMFF(data []byte) bool { return len(data) >= 12 && string(data[4:8]) == "ftyp" }

type box struct {
	kind    string
	header  []byte // the size and type fields
	payload []byte
}

// boxes splits data into boxes. The parts of each box are slices of data.
func boxes(data []byte) ([]box, error) {
	var out []box
	for len(data) >= 8 {
		header, size := uint64(8), uint64(binary.BigEndian.Uint32(data))
		switch size {
		case 0: // the box continues to the end
			size = uint64(len(data))
		case 1:
			if len(data) < 16 {
				return nil, ErrDamaged
			}
			header, size = 16, binary.BigEndian.Uint64(data[8:])
		}
		if size < header || size > uint64(len(data)) {
			return nil, ErrDamaged
		}
		out = append(out, box{string(data[4:8]), data[:header], data[header:size]})
		data = data[size:]
	}
	return out, nil
}

func stripBMFF(data []byte) ([]byte, error) {
	data = bytes.Clone(data)
	top, err := boxes(data)
	if err != nil {
		return nil, err
	}
	hasMovie := slices.ContainsFunc(top, func(b box) bool { return b.kind == "moov" })
	for _, b := range top {
		switch b.kind {
		case "moov":
			err = eraseUserData(b.payload)
		case "meta":
			if err = eraseItems(data, b.payload); err != nil && hasMovie {
				// Videos can have another kind of box here. They play without it.
				erase(b)
				err = nil
			}
		case "uuid", "udta": // XMP in videos, and vendor data
			erase(b)
		}
		if err != nil {
			return nil, err
		}
	}
	return data, nil
}

// erase turns a box into free space of the same size.
func erase(b box) {
	copy(b.header[4:8], "free")
	clear(b.payload)
}

// eraseUserData removes the descriptions of a movie and of its tracks, where cameras
// store the location and the owner.
func eraseUserData(movie []byte) error {
	parts, err := boxes(movie)
	if err != nil {
		return err
	}
	for _, b := range parts {
		switch b.kind {
		case "udta", "meta", "uuid":
			erase(b)
		case "trak":
			if err := eraseUserData(b.payload); err != nil {
				return err
			}
		}
	}
	return nil
}

// eraseItems overwrites the EXIF and XMP items of an image.
func eraseItems(file, meta []byte) error {
	if len(meta) < 4 {
		return ErrDamaged
	}
	parts, err := boxes(meta[4:])
	if err != nil {
		return err
	}
	var ids []uint32
	var locations, inline []byte
	for _, b := range parts {
		switch b.kind {
		case "iinf":
			if ids, err = metadataItems(b.payload); err != nil {
				return err
			}
		case "iloc":
			locations = b.payload
		case "idat":
			inline = b.payload
		}
	}
	if len(ids) == 0 {
		return nil
	}
	return eraseExtents(file, inline, locations, ids)
}

// metadataItems returns the IDs of the items that hold EXIF or XMP metadata.
func metadataItems(iinf []byte) ([]uint32, error) {
	r := reader{data: iinf}
	version := r.uint(1)
	r.skip(3)
	if version == 0 {
		r.skip(2)
	} else {
		r.skip(4)
	}
	if r.failed {
		return nil, ErrDamaged
	}
	entries, err := boxes(r.data)
	if err != nil {
		return nil, err
	}
	var ids []uint32
	for _, entry := range entries {
		r := reader{data: entry.payload}
		version := r.uint(1)
		r.skip(3)
		if entry.kind != "infe" || version < 2 {
			continue
		}
		size := 2
		if version > 2 {
			size = 4
		}
		id := uint32(r.uint(size))
		r.skip(2)
		kind := r.uint(4)
		if r.failed {
			return nil, ErrDamaged
		}
		isXMP := kind == 0x6d696d65 && bytes.Contains(r.data, []byte("application/rdf+xml")) // "mime"
		if kind == 0x45786966 || isXMP {                                                     // "Exif"
			ids = append(ids, id)
		}
	}
	return ids, nil
}

func eraseExtents(file, inline, iloc []byte, ids []uint32) error {
	r := reader{data: iloc}
	version := r.uint(1)
	r.skip(3)
	sizes := r.uint(2)
	offsetSize, lengthSize, baseSize, indexSize := int(sizes>>12), int(sizes>>8&15), int(sizes>>4&15), int(sizes&15)
	idSize := 2
	if version == 2 {
		idSize = 4
	}
	if version == 0 {
		indexSize = 0
	}
	for range r.uint(idSize) {
		id := uint32(r.uint(idSize))
		method := uint64(0)
		if version > 0 {
			method = r.uint(2) & 15
		}
		r.skip(2)
		base := r.uint(baseSize)
		for range r.uint(2) {
			r.skip(indexSize)
			start := base + r.uint(offsetSize)
			length := r.uint(lengthSize)
			if r.failed {
				return ErrDamaged
			}
			if !slices.Contains(ids, id) {
				continue
			}
			area := file
			if method == 1 {
				area = inline
			}
			if method > 1 || start > uint64(len(area)) || length > uint64(len(area))-start {
				return ErrDamaged
			}
			if length == 0 {
				length = uint64(len(area)) - start
			}
			clear(area[start : start+length])
		}
		if r.failed {
			return ErrDamaged
		}
	}
	if r.failed {
		return ErrDamaged
	}
	return nil
}

// reader reads big-endian numbers. After a read past the end, it sets failed and returns 0.
type reader struct {
	data   []byte
	failed bool
}

func (r *reader) skip(size int) { r.uint(size) }

func (r *reader) uint(size int) uint64 {
	if size > len(r.data) {
		r.failed = true
		return 0
	}
	var v uint64
	for _, b := range r.data[:size] {
		v = v<<8 | uint64(b)
	}
	r.data = r.data[size:]
	return v
}
