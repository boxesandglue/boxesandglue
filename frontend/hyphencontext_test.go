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
		"DRAUßEN":      {"D R A U hyphen", "germandbls E N"},
		"STRA\u00adßE": {"S T R A hyphen", "germandbls E"},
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
	} {
		lines := hyphenContextLines(t, word, "600pt")
		if len(lines) != 1 || lines[0] != want {
			t.Errorf("%q: lines %q, want %q", word, lines, want)
		}
	}
}
