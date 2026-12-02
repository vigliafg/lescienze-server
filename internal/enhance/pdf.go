package enhance

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/draw"
	"image/jpeg"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// PDFProvider returns the source PDF of an article.
type PDFProvider interface {
	PDF(ctx context.Context, articleID int64) ([]byte, string, error)
}

// PageImage is one rendered page extracted from the source PDF.
type PageImage struct {
	Index int
	MIME  string
	Data  []byte
}

// FigureRef is a figure located by the vision model on a page.
type FigureRef struct {
	Page      int        `json:"page"`
	BBox      [4]float64 `json:"bbox"`
	Caption   string     `json:"caption"`
	Relevance float64    `json:"relevance"`
}

// extractPages writes the PDF to dir and extracts page images with pdfimages.
func extractPages(ctx context.Context, tool string, pdf []byte, dir string, maxPages int) ([]PageImage, error) {
	pdfPath := filepath.Join(dir, "article.pdf")
	if err := os.WriteFile(pdfPath, pdf, 0o600); err != nil {
		return nil, err
	}
	prefix := filepath.Join(dir, "page")
	args := []string{"-j", "-f", "1", "-l", strconv.Itoa(maxPages), pdfPath, prefix}
	if out, err := exec.CommandContext(ctx, tool, args...).CombinedOutput(); err != nil {
		return nil, fmt.Errorf("pdfimages: %w (%s)", err, strings.TrimSpace(string(out)))
	}

	files, _ := filepath.Glob(prefix + "-*.jpg")
	if len(files) == 0 {
		// Alcuni PDF non hanno flussi JPEG: provo il formato nativo.
		args = []string{"-all", "-f", "1", "-l", strconv.Itoa(maxPages), pdfPath, prefix}
		if out, err := exec.CommandContext(ctx, tool, args...).CombinedOutput(); err != nil {
			return nil, fmt.Errorf("pdfimages: %w (%s)", err, strings.TrimSpace(string(out)))
		}
		jpgs, _ := filepath.Glob(prefix + "-*.jpg")
		pngs, _ := filepath.Glob(prefix + "-*.png")
		files = append(jpgs, pngs...)
	}
	if len(files) == 0 {
		return nil, fmt.Errorf("nessuna pagina estratta dal PDF")
	}
	sort.Strings(files)

	out := make([]PageImage, 0, len(files))
	for i, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		mime := "image/jpeg"
		if strings.HasSuffix(strings.ToLower(f), ".png") {
			mime = "image/png"
		}
		if len(data) > 12<<20 {
			continue
		}
		out = append(out, PageImage{Index: i + 1, MIME: mime, Data: data})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("pagine non leggibili")
	}
	return out, nil
}

// cropPage cuts a normalized bounding box and returns a JPEG reference.
func cropPage(p PageImage, bbox [4]float64) (string, []byte, int, int, error) {
	img, _, err := image.Decode(bytes.NewReader(p.Data))
	if err != nil {
		return "", nil, 0, 0, err
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	x0 := int(bbox[0] * float64(w))
	y0 := int(bbox[1] * float64(h))
	x1 := int(bbox[2] * float64(w))
	y1 := int(bbox[3] * float64(h))
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > w {
		x1 = w
	}
	if y1 > h {
		y1 = h
	}
	if x1-x0 < 64 || y1-y0 < 64 {
		return "", nil, 0, 0, fmt.Errorf("ritaglio troppo piccolo")
	}
	rect := image.Rect(x0, y0, x1, y1)
	dst := image.NewRGBA(image.Rect(0, 0, rect.Dx(), rect.Dy()))
	draw.Draw(dst, dst.Bounds(), img, rect.Min, draw.Src)
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 90}); err != nil {
		return "", nil, 0, 0, err
	}
	return "image/jpeg", buf.Bytes(), rect.Dx(), rect.Dy(), nil
}

func aspectFor(w, h int) string {
	if w <= 0 || h <= 0 {
		return "1:1"
	}
	r := float64(w) / float64(h)
	switch {
	case r < 0.72:
		return "9:16"
	case r < 0.85:
		return "2:3"
	case r < 0.95:
		return "3:4"
	case r <= 1.05:
		return "1:1"
	case r <= 1.25:
		return "4:3"
	case r <= 1.45:
		return "3:2"
	default:
		return "16:9"
	}
}
