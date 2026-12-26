package jobs

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"path"
	"strings"

	"go.laravel.com/model"
	"go.laravel.com/storage"
	"golang.org/x/image/draw"

	"github.com/itbm-labs/gopress/models"
)

// ProcessMediaAttachment decodes an uploaded image attachment off the request path,
// computes its dimensions and dominant color, and generates responsive variants
// (thumbnail, medium, large) on the configured disk. The variants carry no EXIF
// metadata. The original file is stored as uploaded.
type ProcessMediaAttachment struct {
	Attachment models.Post `queue:"model"`
}

func (j ProcessMediaAttachment) Handle(ctx context.Context) error {
	att := j.Attachment
	if att.PostType != "attachment" {
		return nil
	}
	diskName := att.MetaString("disk")
	if diskName == "" {
		diskName = "public"
	}
	origPath := att.MetaString("path")
	if origPath == "" || !strings.HasPrefix(att.MimeType, "image/") {
		return nil
	}

	disk := storage.Use(diskName)
	raw, err := disk.Get(ctx, origPath)
	if err != nil {
		return fmt.Errorf("read uploaded media %s: %w", origPath, err)
	}

	img, format, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		// Formats without a decoder, such as AVIF, keep only their original file.
		return nil
	}

	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	dominant := sampleDominantHex(img)

	if att.Meta.V == nil {
		att.Meta.V = map[string]any{}
	}
	att.Meta.V["width"] = width
	att.Meta.V["height"] = height
	att.Meta.V["dominant_color"] = dominant

	dir := path.Dir(origPath)
	ext := path.Ext(origPath)
	base := strings.TrimSuffix(path.Base(origPath), ext)

	targets := []struct {
		name string
		maxW int
		crop bool
	}{
		{"thumbnail", 150, true},
		{"medium", 480, false},
		{"large", 1024, false},
	}

	sizes := map[string]any{}
	for _, t := range targets {
		if width <= t.maxW && !t.crop {
			continue
		}
		var dstW, dstH int
		src := bounds
		if t.crop {
			dstW, dstH = t.maxW, t.maxW
			src = centerSquare(bounds)
		} else {
			dstW = t.maxW
			dstH = max(int(float64(height)*float64(t.maxW)/float64(width)), 1)
		}

		dst := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		draw.CatmullRom.Scale(dst, dst.Bounds(), img, src, draw.Over, nil)

		var outBuf bytes.Buffer
		outExt := ".jpg"
		if format == "png" {
			outExt = ".png"
			if err := png.Encode(&outBuf, dst); err != nil {
				continue
			}
		} else {
			if err := jpeg.Encode(&outBuf, dst, &jpeg.Options{Quality: 84}); err != nil {
				continue
			}
		}

		variantPath := path.Join(dir, fmt.Sprintf("%s-%s%s", base, t.name, outExt))
		if err := disk.Put(ctx, variantPath, outBuf.Bytes()); err != nil {
			return fmt.Errorf("store variant %s: %w", variantPath, err)
		}
		variantURL, _ := disk.URL(ctx, variantPath)
		sizes[t.name] = map[string]any{
			"path":   variantPath,
			"url":    variantURL,
			"width":  dstW,
			"height": dstH,
		}
	}

	att.Meta.V["sizes"] = sizes
	att.Meta.V["processed"] = true
	return model.Save(ctx, &att)
}

// centerSquare returns the largest square in the middle of r.
func centerSquare(r image.Rectangle) image.Rectangle {
	side := min(r.Dx(), r.Dy())
	corner := r.Min.Add(image.Pt((r.Dx()-side)/2, (r.Dy()-side)/2))
	return image.Rectangle{Min: corner, Max: corner.Add(image.Pt(side, side))}
}

func sampleDominantHex(img image.Image) string {
	b := img.Bounds()
	if b.Empty() {
		return "#64748b"
	}
	var rSum, gSum, bSum, count uint64
	stepX := max(b.Dx()/16, 1)
	stepY := max(b.Dy()/16, 1)
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, _ := img.At(x, y).RGBA()
			rSum += uint64(r >> 8)
			gSum += uint64(g >> 8)
			bSum += uint64(bl >> 8)
			count++
		}
	}
	if count == 0 {
		return "#64748b"
	}
	return fmt.Sprintf("#%02x%02x%02x", rSum/count, gSum/count, bSum/count)
}
