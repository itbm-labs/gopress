package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"maps"
	"path"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/storage"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"

	"github.com/itbm-labs/gopress/internal/imagemeta"
	"github.com/itbm-labs/gopress/models"
)

// ProcessMediaAttachment decodes an uploaded image attachment off the request path,
// computes its dimensions and dominant color, and generates responsive variants
// (thumbnail, medium, large) on the configured disk. The variants are upright: they
// carry no EXIF metadata that would tell a viewer to turn them.
type ProcessMediaAttachment struct {
	Attachment models.Post `queue:"model"`
}

// maxImagePixels limits the size of the images that the job decodes. A decoded pixel
// takes at least 4 bytes, and a small file can claim to have billions of them.
const maxImagePixels = 60_000_000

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

	config, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || config.Width <= 0 || config.Height <= 0 || config.Width > maxImagePixels/config.Height {
		// Formats without a decoder, such as AVIF, keep only their original file.
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}

	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	orientation := imagemeta.Orientation(raw)
	sideways := orientation >= 5
	if sideways {
		width, height = height, width
	}
	opaque := isOpaque(img)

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
	storageBytes := int64(len(raw))
	for _, t := range targets {
		if width <= t.maxW && !t.crop {
			continue
		}
		var dstW, dstH int
		src := bounds
		if t.crop {
			src = centerSquare(bounds)
			dstW = min(t.maxW, src.Dx())
			dstH = dstW
		} else {
			dstW = t.maxW
			dstH = max(int(float64(height)*float64(t.maxW)/float64(width)), 1)
		}

		scaled := image.NewRGBA(image.Rect(0, 0, dstW, dstH))
		if sideways {
			scaled = image.NewRGBA(image.Rect(0, 0, dstH, dstW))
		}
		draw.CatmullRom.Scale(scaled, scaled.Bounds(), img, src, draw.Over, nil)
		dst := imagemeta.Upright(scaled, orientation)

		var outBuf bytes.Buffer
		outExt := ".jpg"
		if !opaque {
			// JPEG has no transparency, so it would turn transparent areas black.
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
		storageBytes += int64(outBuf.Len())
		variantURL, _ := disk.URL(ctx, variantPath)
		sizes[t.name] = map[string]any{
			"path":   variantPath,
			"url":    variantURL,
			"width":  dstW,
			"height": dstH,
		}
	}

	// People can edit the details of the attachment while the job runs, so read them again.
	latest, err := model.Find[models.Post](ctx, att.ID)
	if notFound := new(db.NotFoundError); errors.As(err, &notFound) {
		for _, size := range sizes {
			_ = disk.Delete(ctx, size.(map[string]any)["path"].(string))
		}
		return nil
	}
	if err != nil {
		return err
	}
	meta := map[string]any{}
	maps.Copy(meta, latest.Meta.V)
	maps.Copy(meta, map[string]any{
		"width":          width,
		"height":         height,
		"dominant_color": sampleDominantHex(img),
		"sizes":          sizes,
		"processed":      true,
	})
	return model.Update(ctx, &latest, db.Values{
		"meta":          db.JSON[map[string]any]{V: meta},
		"storage_bytes": storageBytes,
	})
}

func isOpaque(img image.Image) bool {
	checker, ok := img.(interface{ Opaque() bool })
	return ok && checker.Opaque()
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
