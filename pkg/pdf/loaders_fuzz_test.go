package pdf

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
	"github.com/dihedron/galley/pkg/text/textshape/subset"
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
	seedFiles(f, "testdata/png/*.png", "../readme-sample.png", "../../internal/gofpdi/testdata/sample.pdf", "../../internal/pdfdisassembler/testdata/fixtures/minimal/input.pdf", "../../internal/pdfdisassembler/testdata/fixtures/page-inheritance/input.pdf")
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
	seedFiles(f, "../typeset/frontend/testdata/*.ttf", "../typeset/document/testdata/*.ttf")
	f.Fuzz(func(t *testing.T, data []byte) {
		pw := NewPDFWriter(&bytes.Buffer{})
		_, _ = pw.NewFaceFromData(data, 0)
	})
}

// FuzzSubset covers the font subsetter, the largest parser surface: a font
// that parses, and the characters to keep.
func FuzzSubset(f *testing.F) {
	seedFiles(f, "../typeset/frontend/testdata/*.ttf", "../typeset/document/testdata/*.ttf")
	f.Fuzz(func(t *testing.T, data []byte) {
		font, err := ot.ParseFont(data, 0)
		if err != nil {
			return
		}
		input := newPDFSubsetInput()
		for _, r := range "Hello, wörld 123" {
			input.AddUnicode(r)
		}
		plan, err := subset.CreatePlan(font, input)
		if err != nil {
			return
		}
		if out, err := plan.Execute(); err == nil {
			_, _ = ot.ParseFont(out, 0)
		}
	})
}
