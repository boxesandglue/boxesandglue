package ot

import "testing"

// GlyphHasInk is true for a glyph that paints anything: COLR layers, a
// color bitmap, an SVG document or an outline with an area. A space has
// none in an ordinary font, TrueType or CFF.
func TestGlyphHasInk(t *testing.T) {
	for _, tc := range []struct {
		font string
		gid  GlyphID
		want bool
		what string
	}{
		{"Roboto-Regular.ttf", 4, false, "space (glyf)"},
		{"Roboto-Regular.ttf", 37, true, "A (glyf)"},
		{"SourceSansPro-Regular.otf", 1, false, "space (CFF)"},
		{"SourceSansPro-Regular.otf", 2, true, "A (CFF)"},
		{"chromacheck-colr.ttf", 1, true, "COLR base glyph"},
		{"chromacheck-svg.ttf", 1, true, "SVG glyph"},
		{"NotoColorEmoji.subset.ttf", 1, true, "CBDT glyph"},
	} {
		face, err := NewFace(loadFont(t, tc.font))
		if err != nil {
			t.Fatalf("%s: %v", tc.font, err)
		}
		if got := face.GlyphHasInk(tc.gid); got != tc.want {
			t.Errorf("%s, %s (gid %d): ink %t, want %t", tc.font, tc.what, tc.gid, got, tc.want)
		}
	}
}
