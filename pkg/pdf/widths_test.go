package pdf

import (
	"io"
	"os"
	"strconv"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// TestWidthsCFFNot1000Upem checks that /W is in 1/1000 of text space for a
// CFF font whose units per em are not 1000. The fixture has 2048 units per
// em; unscaled widths made every glyph advance four times too far.
func TestWidthsCFFNot1000Upem(t *testing.T) {
	const fontFile = "../../testdata/fonts/NotoSansLatinCFF2048-Regular.otf"
	if _, err := os.Stat(fontFile); err != nil {
		t.Skipf("font fixture missing: %v", err)
	}
	pw := NewPDFWriter(io.Discard)
	face, err := pw.LoadFace(fontFile, 0)
	if err != nil {
		t.Fatal(err)
	}
	f := face.OTFace()
	if !f.IsCFF() || f.Upem() == 1000 {
		t.Fatalf("fixture must be CFF with upem != 1000, got CFF=%v upem=%d", f.IsCFF(), f.Upem())
	}
	gid := face.Codepoints([]rune{'A'})[0]
	w := widthsPDF(face, []ot.GlyphID{1}, map[ot.GlyphID]ot.GlyphID{1: ot.GlyphID(gid)})
	adv := float64(f.HorizontalAdvance(ot.GlyphID(gid))) * 1000 / float64(f.Upem())
	want := "[1[" + strconv.FormatFloat(adv, 'f', -1, 64) + "]]"
	if w != want {
		t.Errorf("widthsPDF = %s, want %s", w, want)
	}
}

// TestWidthsVariableInstance checks that a face with variation settings
// declares the advances of its instance in /W and AdvanceWidth, the
// advances the shaper gives the glyphs, and not those of the default
// instance in hmtx. With the default widths, the content stream corrects
// every glyph, and text extraction tears words apart. The two axes and
// avar of the fixture also check that the axes are normalized like
// HarfBuzz; the advances are from hb-shape --variations=wght=700,wdth=75.
func TestWidthsVariableInstance(t *testing.T) {
	const fontFile = "../text/textshape/harfbuzz-tests/fonts/NotoSans-VF.abc.ttf"
	if _, err := os.Stat(fontFile); err != nil {
		t.Skipf("font fixture missing: %v", err)
	}
	pw := NewPDFWriter(io.Discard)
	face, err := pw.LoadFace(fontFile, 0)
	if err != nil {
		t.Fatal(err)
	}
	identity := map[ot.GlyphID]ot.GlyphID{1: 1, 2: 2, 3: 3}
	glyphs := []ot.GlyphID{1, 2, 3}
	if w, want := widthsPDF(face, glyphs, identity), "[1[561 615 480]]"; w != want {
		t.Errorf("default: widthsPDF = %s, want %s", w, want)
	}

	face.SetVariationSettings(map[string]float64{"wght": 700, "wdth": 75})
	if w, want := widthsPDF(face, glyphs, identity), "[1[506 540 434]]"; w != want {
		t.Errorf("wght=700 wdth=75: widthsPDF = %s, want %s", w, want)
	}
	if got := face.AdvanceWidth(3); got != 0.434 {
		t.Errorf("wght=700 wdth=75: AdvanceWidth(3) = %v, want 0.434", got)
	}

	// The shaper shapes the instance too.
	buf := ot.NewBuffer()
	buf.AddString("abc")
	buf.GuessSegmentProperties()
	face.Shaper.Shape(buf, nil)
	for i, want := range []int16{506, 540, 434} {
		if got := buf.Pos[i].XAdvance; got != want {
			t.Errorf("shaped advance %d = %d, want %d", i, got, want)
		}
	}
}
