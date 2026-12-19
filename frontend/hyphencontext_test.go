package frontend

import (
	"os"
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
	"github.com/boxesandglue/textshape/ot"
)

// cormorantSubset has the capitals of the words below, ß, the hyphen and
// the contextual alternates of Cormorant Garamond: after a capital, calt
// turns ß into germandbls.calt, a capital form.
const cormorantSubset = "../qa/fonts/upem/fonts/CormorantGaramond-Regular-subset.ttf"

// hyphenContextLines sets text in the Cormorant subset at 60pt on the
// width in German and returns the glyph names of each line.
func hyphenContextLines(t *testing.T, text string, width string) []string {
	t.Helper()
	data, err := os.ReadFile(cormorantSubset)
	if err != nil {
		t.Fatal(err)
	}
	otf, err := ot.ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	fe, err := NewForWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	ff := fe.NewFontFamily("cormorant")
	if err := ff.AddMember(&FontSource{Location: cormorantSubset}, FontWeight400, FontStyleNormal); err != nil {
		t.Fatal(err)
	}
	l, err := GetLanguage("de")
	if err != nil {
		t.Fatal(err)
	}
	fe.Doc.DefaultLanguage = l
	te := NewText()
	te.Settings[SettingHAlign] = HAlignLeft
	te.Items = []any{text}
	vl, _, err := fe.FormatParagraph(te, bag.MustSP(width), FontSize(bag.MustSP("60pt")), Family(ff))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for n := vl.List; n != nil; n = n.Next() {
		hl, ok := n.(*node.HList)
		if !ok {
			continue
		}
		var names []string
		for g := hl.List; g != nil; g = g.Next() {
			if v, ok := g.(*node.Glyph); ok {
				names = append(names, otf.GetGlyphName(ot.GlyphID(v.Codepoint)))
			}
		}
		lines = append(lines, strings.Join(names, " "))
	}
	return lines
}

// A line that ends at a hyphenation point is shaped with the glyphs before
// the break that depend on each other, not with the last one alone: in
// MAßSTAB the ß after the capitals is the capital form, also before the
// hyphen. Shaped alone, "ß-" would give the lowercase ß. The patterns
// break maß-stab, the soft hyphen FUß-BALL.
func TestHyphenKeepsContextBeforeBreak(t *testing.T) {
	for word, want := range map[string][]string{
		"MAßSTAB":       {"M A germandbls.calt hyphen", "S T A B"},
		"FUß\u00adBALL": {"F U germandbls.calt hyphen", "B A L L"},
	} {
		lines := hyphenContextLines(t, word, "170pt")
		if strings.Join(lines, " / ") != strings.Join(want, " / ") {
			t.Errorf("%q: lines %q, want %q", word, lines, want)
		}
	}
}

// The line after a hyphenation point starts as if the text started there,
// as HarfBuzz, browsers and TeX set it: the ß at the start of the line has
// no capital before it and is the lowercase form. The patterns break
// drau-ßen.
func TestHyphenShapesLineStartAgain(t *testing.T) {
	for word, want := range map[string][]string{
		"DRAUßEN":       {"D R A U hyphen", "germandbls E N"},
		"STRA\u00adßE":  {"S T R A hyphen", "germandbls E"},
		"DRAU\u00adßEN": {"D R A U hyphen", "germandbls E N"},
	} {
		lines := hyphenContextLines(t, word, "170pt")
		if strings.Join(lines, " / ") != strings.Join(want, " / ") {
			t.Errorf("%q: lines %q, want %q", word, lines, want)
		}
	}
}

// Without a break the word keeps the glyphs of its shaping.
func TestHyphenContextWithoutBreak(t *testing.T) {
	for word, want := range map[string]string{
		"MAßSTAB": "M A germandbls.calt S T A B",
		"DRAUßEN": "D R A U germandbls.calt E N",
		"FUßBALL": "F U germandbls.calt B A L L",
		// A soft hyphen keeps the context, see
		// TestSoftHyphenWithoutBreakKeepsShaping.
		"STRA\u00adßE": "S T R A germandbls.calt E",
	} {
		lines := hyphenContextLines(t, word, "600pt")
		if len(lines) != 1 || lines[0] != want {
			t.Errorf("%q: lines %q, want %q", word, lines, want)
		}
	}
}

// softHyphenLine sets text in the family at 40pt on the width and returns
// each line as its characters, glyphs separated by "|" and kerns as "k".
func softHyphenLines(t *testing.T, location, text, width string) []string {
	t.Helper()
	fe, err := NewForWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	ff := fe.NewFontFamily("f")
	if err := ff.AddMember(&FontSource{Location: location}, FontWeight400, FontStyleNormal); err != nil {
		t.Fatal(err)
	}
	te := NewText()
	te.Settings[SettingHAlign] = HAlignLeft
	te.Items = []any{text}
	vl, _, err := fe.FormatParagraph(te, bag.MustSP(width), FontSize(bag.MustSP("40pt")), Family(ff))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for n := vl.List; n != nil; n = n.Next() {
		hl, ok := n.(*node.HList)
		if !ok {
			continue
		}
		var parts []string
		for g := hl.List; g != nil; g = g.Next() {
			switch v := g.(type) {
			case *node.Glyph:
				parts = append(parts, v.Components)
			case *node.Kern:
				parts = append(parts, "k"+v.Kern.String())
			}
		}
		lines = append(lines, strings.Join(parts, "|"))
	}
	return lines
}

// A soft hyphen that does not break leaves the word as the shaper sets it
// without one: the glyphs on both sides keep their context, their kern and
// a ligature across it, as in HarfBuzz, which skips the soft hyphen.
func TestSoftHyphenWithoutBreakKeepsShaping(t *testing.T) {
	for _, c := range []struct{ font, plain, soft string }{
		{"../qa/fonts/upem/fonts/texgyreheros-regular.otf", "person", "per\u00adson"},
		{"../qa/fonts/upem/fonts/texgyreheros-regular.otf", "Taverne", "T\u00adaverne"},
		{"../qa/fonts/upem/fonts/CrimsonPro-Regular.ttf", "office", "off\u00adice"},
		{"../qa/fonts/upem/fonts/CrimsonPro-Regular.ttf", "office", "of\u00adfice"},
		{cormorantSubset, "STRAßE", "STRA\u00adßE"},
	} {
		want := softHyphenLines(t, c.font, c.plain, "600pt")
		got := softHyphenLines(t, c.font, c.soft, "600pt")
		if strings.Join(got, " / ") != strings.Join(want, " / ") {
			t.Errorf("%q: %q, want %q as %q", c.soft, got, want, c.plain)
		}
	}
}

// A soft hyphen inside a ligature breaks it apart, as a hyphenation point
// inside a ligature does: off-ice, the f_i ligature split.
func TestSoftHyphenInsideLigatureBreaks(t *testing.T) {
	lines := softHyphenLines(t, "../qa/fonts/upem/fonts/CrimsonPro-Regular.ttf", "off\u00adice", "60pt")
	var text []string
	for _, l := range lines {
		var b strings.Builder
		for p := range strings.SplitSeq(l, "|") {
			if !strings.HasPrefix(p, "k") {
				b.WriteString(p)
			}
		}
		text = append(text, b.String())
	}
	if strings.Join(text, " / ") != "off- / ice" {
		t.Errorf("lines %q, want off- / ice", lines)
	}
}
