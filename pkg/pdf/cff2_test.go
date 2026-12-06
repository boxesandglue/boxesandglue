package pdf

import (
	"bytes"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
	"github.com/dihedron/galley/pkg/text/textshape/subset"
)

const cff2FontFile = "../text/textshape/harfbuzz-tests/fonts/NotoSansCJK-VF.abc.otf"

// embedCFF2 loads the CFF2 test font, sets "ABC" with the given variation
// settings and writes the font to a PDF. It returns the PDF and the font
// subset the PDF embeds.
func embedCFF2(t *testing.T, variations map[string]float64) (string, *ot.Face, *ot.Face) {
	t.Helper()
	if _, err := os.Stat(cff2FontFile); err != nil {
		t.Skipf("font fixture missing: %v", err)
	}
	var buf bytes.Buffer
	pw := NewPDFWriter(&buf)
	face, err := pw.LoadFace(cff2FontFile, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !face.face.IsCFF() || !face.face.IsCFF2() {
		t.Fatalf("fixture must be CFF2, got IsCFF=%v IsCFF2=%v", face.face.IsCFF(), face.face.IsCFF2())
	}
	face.SetVariationSettings(variations)
	face.RegisterChars(face.Codepoints([]rune("ABC")))
	if err := face.finish(); err != nil {
		t.Fatal(err)
	}

	// The subset finish embeds, rebuilt from the same input.
	glyphs := []ot.GlyphID{0, 1, 2, 3}
	input := face.subsetInput(glyphs)
	input.Flags |= subset.FlagRetainGIDs
	plan, err := subset.CreatePlan(face.face.Font, input)
	if err != nil {
		t.Fatal(err)
	}
	data, err := plan.Execute()
	if err != nil {
		t.Fatal(err)
	}
	font, err := ot.ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	sub, err := ot.NewFace(font)
	if err != nil {
		t.Fatal(err)
	}
	return buf.String(), face.face, sub
}

// TestEmbedCFF2 checks that a CFF2 font (variable OpenType/CFF) is
// embedded as a CID-keyed CFF font: PDF knows only CFF version 1, so the
// font is instanced at its default location and downgraded. Before, the
// font was refused, and before that, embedded as TrueType without glyphs.
func TestEmbedCFF2(t *testing.T) {
	pdfData, src, sub := embedCFF2(t, nil)

	for _, want := range []string{"/FontFile3", "/Subtype /CIDFontType0C", "/Subtype /CIDFontType0"} {
		if !strings.Contains(pdfData, want) {
			t.Errorf("PDF lacks %s", want)
		}
	}
	for _, unwanted := range []string{"/FontFile2", "/CIDFontType2", "/CIDToGIDMap"} {
		if strings.Contains(pdfData, unwanted) {
			t.Errorf("PDF has %s, the font was embedded as TrueType", unwanted)
		}
	}

	if !sub.Font.HasTable(ot.TagCFF) || sub.Font.HasTable(ot.TagCFF2) {
		t.Fatalf("subset has CFF=%v CFF2=%v, want CFF only", sub.Font.HasTable(ot.TagCFF), sub.Font.HasTable(ot.TagCFF2))
	}
	cffData, err := sub.Font.TableData(ot.TagCFF)
	if err != nil {
		t.Fatal(err)
	}
	cff, err := ot.ParseCFF(cffData)
	if err != nil {
		t.Fatal(err)
	}
	if !cff.TopDict.IsCID {
		t.Error("downgraded CFF is not CID-keyed, CIDFontType0C needs CID = GID")
	}

	// At the default location the instance has the outlines of the CFF2
	// font, which the viewer would otherwise not see at all.
	for gid := ot.GlyphID(1); gid <= 3; gid++ {
		want, ok := src.GlyphOutline(gid)
		if !ok {
			t.Fatalf("glyph %d: no CFF2 outline in the source", gid)
		}
		got, ok := sub.GlyphOutline(gid)
		if !ok {
			t.Errorf("glyph %d: embedded font has no outline", gid)
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("glyph %d: embedded outline differs from the CFF2 outline at the default location", gid)
		}
	}
}

// TestEmbedCFF2Instance checks that variation settings reach the
// embedded CFF2 font: the downgraded instance at wght=700 has other
// outlines than the one at the default (wght=100).
func TestEmbedCFF2Instance(t *testing.T) {
	_, _, regular := embedCFF2(t, nil)
	pdfData, _, bold := embedCFF2(t, map[string]float64{"wght": 700})
	if !strings.Contains(pdfData, "/FontFile3") {
		t.Error("PDF lacks /FontFile3")
	}
	if !bold.Font.HasTable(ot.TagCFF) {
		t.Fatal("instance at wght=700 has no CFF table")
	}
	for gid := ot.GlyphID(1); gid <= 3; gid++ {
		r, _ := regular.GlyphOutline(gid)
		b, ok := bold.GlyphOutline(gid)
		if !ok {
			t.Errorf("glyph %d: instance at wght=700 has no outline", gid)
			continue
		}
		if reflect.DeepEqual(r, b) {
			t.Errorf("glyph %d: instance at wght=700 has the default outline", gid)
		}
	}
}
