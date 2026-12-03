package documents

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	_ "image/png" // register the PNG decoder for scanned pages

	"familyjournal/backend/internal/httpx"

	"github.com/go-pdf/fpdf"
)

const (
	// MaxScanPages limits the pages of one scan.
	MaxScanPages = 40
	// maxPagePixels guards against decompression bombs (about 50 megapixels).
	maxPagePixels = 50_000_000
	a4W, a4H      = 210.0, 297.0
	pageMargin    = 5.0
)

// BuildScanPDF merges JPEG or PNG page images into one A4 PDF. Each page is placed
// on its own A4 page (portrait or landscape following the image), scaled to fit
// with the aspect ratio kept and centred. Images are re-encoded as JPEG on a white
// background so transparent or interlaced PNGs work as well.
func BuildScanPDF(pages [][]byte, title string) ([]byte, error) {
	if len(pages) == 0 {
		return nil, httpx.Invalid("at least one page is required")
	}
	if len(pages) > MaxScanPages {
		return nil, httpx.Invalid(fmt.Sprintf("at most %d pages", MaxScanPages))
	}
	pdf := fpdf.New("P", "mm", "A4", "")
	pdf.SetMargins(0, 0, 0)
	pdf.SetAutoPageBreak(false, 0)
	pdf.SetTitle(title, true)
	pdf.SetCreator("Family Journal", true)
	for i, data := range pages {
		jpg, w, h, err := normalizePage(data)
		if err != nil {
			return nil, httpx.Invalid(fmt.Sprintf("page %d: %v", i+1, err))
		}
		orientation, pw, ph := "P", a4W, a4H
		if w > h {
			orientation, pw, ph = "L", a4H, a4W
		}
		pdf.AddPageFormat(orientation, fpdf.SizeType{Wd: a4W, Ht: a4H})
		x, y, dw, dh := fit(float64(w), float64(h), pw-2*pageMargin, ph-2*pageMargin)
		name := fmt.Sprintf("page%d", i)
		opt := fpdf.ImageOptions{ImageType: "JPG"}
		pdf.RegisterImageOptionsReader(name, opt, bytes.NewReader(jpg))
		pdf.ImageOptions(name, pageMargin+x, pageMargin+y, dw, dh, false, opt, 0, "")
	}
	var buf bytes.Buffer
	if err := pdf.Output(&buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// fit scales w×h into the box bw×bh keeping the aspect ratio and returns the offset
// that centres it and the drawn size.
func fit(w, h, bw, bh float64) (x, y, dw, dh float64) {
	scale := bw / w
	if s := bh / h; s < scale {
		scale = s
	}
	dw, dh = w*scale, h*scale
	return (bw - dw) / 2, (bh - dh) / 2, dw, dh
}

func normalizePage(data []byte) ([]byte, int, int, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("not a JPEG or PNG image")
	}
	if format != "jpeg" && format != "png" {
		return nil, 0, 0, fmt.Errorf("unsupported image type %s", format)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxPagePixels {
		return nil, 0, 0, fmt.Errorf("image is too large")
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, fmt.Errorf("cannot decode image")
	}
	b := img.Bounds()
	canvas := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(canvas, canvas.Bounds(), &image.Uniform{C: color.White}, image.Point{}, draw.Src)
	draw.Draw(canvas, canvas.Bounds(), img, b.Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, canvas, &jpeg.Options{Quality: 85}); err != nil {
		return nil, 0, 0, err
	}
	return out.Bytes(), b.Dx(), b.Dy(), nil
}
