package pdf

import (
	"io"
	"testing"
)

// TestNotoFixturesCoverTheirScripts checks that the Noto fixtures in
// testdata/fonts map a sample of their script, so that tests of bidi text
// and of scripts beyond Latin do not silently fall back to .notdef.
func TestNotoFixturesCoverTheirScripts(t *testing.T) {
	tests := []struct {
		file, sample string
	}{
		{"NotoSans-Regular.ttf", "Hello, wörld éàü"},
		{"NotoSerif-Regular.ttf", "Hello, wörld éàü"},
		{"NotoSansArabic-Regular.ttf", "مرحبا بالعالم"},
		{"NotoNaskhArabic-Regular.ttf", "مرحبا بالعالم"},
		{"NotoSansHebrew-Regular.ttf", "שלום עולם"},
		{"NotoSerifHebrew-Regular.ttf", "שלום עולם"},
		{"NotoSansDevanagari-Regular.ttf", "नमस्ते दुनिया"},
		{"NotoSansThai-Regular.ttf", "สวัสดีชาวโลก"},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			face, err := NewPDFWriter(io.Discard).LoadFace("../../testdata/fonts/"+tc.file, 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range tc.sample {
				if r == ' ' || r == ',' {
					continue
				}
				if g := face.Codepoints([]rune{r}); len(g) == 0 || g[0] == 0 {
					t.Errorf("%U is not mapped", r)
				}
			}
		})
	}
}
