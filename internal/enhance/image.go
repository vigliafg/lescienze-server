package enhance

import (
	"bytes"
	"image"
	"image/jpeg"
	_ "image/png"
)

// normalizeImage re-encodes generated images as JPEG to keep the HTML and the
// Markdown export small. Unknown formats are returned unchanged.
// shrinkJPEG reduces a page scan for the vision model. The bounding boxes are
// normalized, so the smaller image is enough and cuts latency and tokens.
func shrinkJPEG(data []byte, maxWidth int) []byte {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return data
	}
	b := img.Bounds()
	if b.Dx() <= maxWidth || b.Dx() == 0 {
		return data
	}
	nw := maxWidth
	nh := b.Dy() * maxWidth / b.Dx()
	if nh < 1 {
		nh = 1
	}
	dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		sy := b.Min.Y + y*b.Dy()/nh
		for x := 0; x < nw; x++ {
			sx := b.Min.X + x*b.Dx()/nw
			dst.Set(x, y, img.At(sx, sy))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, dst, &jpeg.Options{Quality: 82}); err != nil {
		return data
	}
	return buf.Bytes()
}

func normalizeImage(mime string, data []byte) (string, []byte) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return mime, data
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 86}); err != nil {
		return mime, data
	}
	if buf.Len() == 0 {
		return mime, data
	}
	return "image/jpeg", buf.Bytes()
}
