package frontend

import (
	"bytes"
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/document"
)

// actualTextPDF sets te as a paragraph of width hsize on a page and returns
// the uncompressed PDF.
func actualTextPDF(t *testing.T, format document.Format, hsize string, items ...any) string {
	t.Helper()
	var buf bytes.Buffer
	f, err := initDocument(&buf)
	if err != nil {
		t.Fatal(err)
	}
	f.Doc.CompressLevel = 0
	f.Doc.Format = format
	ff := f.NewFontFamily("test")
	if err := ff.AddMember(&FontSource{Location: "../qa/fonts/upem/fonts/texgyreheros-regular.otf"}, FontWeight400, FontStyleNormal); err != nil {
		t.Fatal(err)
	}
	te := NewText()
	te.Settings[SettingFontFamily] = ff
	te.Settings[SettingSize] = bag.MustSP("10pt")
	te.Items = items
	vl, _, err := f.FormatParagraph(te, bag.MustSP(hsize))
	if err != nil {
		t.Fatal(err)
	}
	page := f.Doc.NewPage()
	page.OutputAt(bag.MustSP("1cm"), bag.MustSP("20cm"), vl)
	page.Shipout()
	if err := f.Finish(); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// actualTextSpan returns a child Text that shows shown and stands for
// actual.
func actualTextSpan(actual string, shown ...any) *Text {
	te := NewText()
	te.Settings[SettingActualText] = actual
	te.Items = shown
	return te
}

// spans returns the /ActualText strings of the marked-content spans in pdf,
// in order, and fails when a BDC and its EMC do not pair up.
func spans(t *testing.T, pdf string) []string {
	t.Helper()
	var ret []string
	const open = "/Span <</ActualText "
	depth := 0
	for _, line := range strings.Split(pdf, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, open):
			ret = append(ret, strings.TrimSuffix(strings.TrimPrefix(line, open), ">> BDC"))
			depth++
		case strings.HasSuffix(line, "BDC") || strings.HasSuffix(line, "BMC"):
			depth++
		case line == "EMC":
			depth--
		}
		if depth < 0 {
			t.Fatalf("EMC without BDC in\n%s", pdf)
		}
	}
	if depth != 0 {
		t.Fatalf("%d marked-content sequences not closed", depth)
	}
	return ret
}

// TestActualTextSpanAroundGlyphs checks SettingActualText: the glyphs of the
// Text are in a span with its text, the glyphs around it are not.
func TestActualTextSpanAroundGlyphs(t *testing.T) {
	for _, format := range []document.Format{document.FormatPDF, document.FormatPDFUA} {
		t.Run(format.String(), func(t *testing.T) {
			pdf := actualTextPDF(t, format, "200pt", "T", actualTextSpan("e", "E"), "X")
			got := spans(t, pdf)
			if len(got) != 1 || got[0] != "(e)" {
				t.Errorf("spans %q, want one with e", got)
			}
		})
	}
}

// TestActualTextSpanCut checks a span that a word space cuts: the text
// is read once, at the start, the rest of the span stands for nothing. A
// Text inside takes the span of the outer one.
func TestActualTextSpanCut(t *testing.T) {
	inner := actualTextSpan("x", "X")
	pdf := actualTextPDF(t, document.FormatPDF, "200pt", actualTextSpan("ab cx", "AB C", inner), " d")
	got := spans(t, pdf)
	// The whole text, then an empty one for the glyphs after the space.
	want := []string{"(ab cx)", "()"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("spans %q, want %q", got, want)
	}
}

// TestActualTextNotInherited checks that a child Text does not inherit the
// setting of its parent: its glyphs are marked once, by the parent.
func TestActualTextNotInherited(t *testing.T) {
	fe, ff := lineModelDocument(t)
	child := NewText()
	child.Items = []any{"C"}
	te := NewText()
	te.Settings[SettingFontFamily] = ff
	te.Settings[SettingSize] = bag.MustSP("10pt")
	te.Items = []any{actualTextSpan("ab", "A", child)}
	if _, _, err := fe.Mknodes(te); err != nil {
		t.Fatal(err)
	}
	if _, ok := child.Settings[SettingActualText]; ok {
		t.Error("the child inherited SettingActualText")
	}
}
