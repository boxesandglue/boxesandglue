package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

// The loaders read files that a document author supplies: they must return
// an error for bad input, never panic, hang or exhaust memory.

func seedFiles(f *testing.F, patterns ...string) {
	f.Helper()
	for _, p := range patterns {
		names, err := filepath.Glob(p)
		if err != nil {
			f.Fatal(err)
		}
		for _, n := range names {
			b, err := os.ReadFile(n)
			if err != nil {
				f.Fatal(err)
			}
			f.Add(b)
		}
	}
}

// FuzzLoadImage covers the image decoders (PNG, JPEG) and the PDF import
// that LoadImageFromReader falls back to for data no image decoder knows.
func FuzzLoadImage(f *testing.F) {
	seedFiles(f, "testdata/png/*.png", "../readme-sample.png")
	var jpg bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 4, 4))
	img.SetGray(1, 1, color.Gray{Y: 200})
	if err := jpeg.Encode(&jpg, img, nil); err != nil {
		f.Fatal(err)
	}
	f.Add(jpg.Bytes())
	f.Add([]byte("%PDF-1.4\n1 0 obj\n<< /Type /Catalog /Pages 2 0 R >>\nendobj\n2 0 obj\n<< /Type /Pages /Kids [] /Count 0 >>\nendobj\ntrailer\n<< /Root 1 0 R >>\n%%EOF"))
	f.Fuzz(func(t *testing.T, data []byte) {
		pw := NewPDFWriter(&bytes.Buffer{})
		imgf, err := pw.LoadImageFromReader(bytes.NewReader(data), "/MediaBox", 1)
		if err != nil {
			return
		}
		_ = imgf.Close()
	})
}

// FuzzNewFaceFromData covers the font parser and the subsetting set-up.
func FuzzNewFaceFromData(f *testing.F) {
	seedFiles(f, "../frontend/testdata/*.ttf", "../backend/document/testdata/*.ttf")
	f.Fuzz(func(t *testing.T, data []byte) {
		pw := NewPDFWriter(&bytes.Buffer{})
		_, _ = pw.NewFaceFromData(data, 0)
	})
}
