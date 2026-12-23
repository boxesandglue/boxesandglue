package frontend

import (
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

const raggedStretchText = "Grundlage sind Ihr Leistungsverzeichnis und die Formatvorlage, die Gestaltungsrichtlinie, die Farbpalette, das bestehende Template sowie Ihre Klarstellungen zu den Bieterfragen. Maßgeblich ist die Formatvorlage mit der Druckfassung als Sichtreferenz; die Richtlinie ziehe ich ergänzend heran. Ich entwickle das Template daher als neue Dokumentklasse auf Basis aktueller, gepflegter Pakete."

// raggedStretchLines sets raggedStretchText in German, 10pt, 180pt wide, with
// the alignment and SettingRaggedStretch given, and returns its lines.
func raggedStretchLines(t *testing.T, align HorizontalAlignment, stretch bag.ScaledPoint, text string) []*node.HList {
	t.Helper()
	fe, ff := lineModelDocument(t)
	l, err := GetLanguage("de")
	if err != nil {
		t.Fatal(err)
	}
	fe.Doc.DefaultLanguage = l
	te := NewText()
	te.Settings[SettingFontFamily] = ff
	te.Settings[SettingSize] = bag.MustSP("10pt")
	te.Settings[SettingHAlign] = align
	if stretch > 0 {
		te.Settings[SettingRaggedStretch] = stretch
	}
	te.Items = append(te.Items, text)
	vl, _, err := fe.FormatParagraph(te, bag.MustSP("180pt"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []*node.HList
	for e := vl.List; e != nil; e = e.Next() {
		if hl, ok := e.(*node.HList); ok {
			lines = append(lines, hl)
		}
	}
	return lines
}

// hyphenatedLines counts the lines that end in a hyphen.
func hyphenatedLines(lines []*node.HList) int {
	n := 0
	for _, hl := range lines {
		var last *node.Glyph
		for e := hl.List; e != nil; e = e.Next() {
			if g, ok := e.(*node.Glyph); ok {
				last = g
			}
		}
		if last != nil && last.Components == "-" {
			n++
		}
	}
	return n
}

// With infinite stretch at the line end a ragged paragraph never hyphenates:
// every line is perfect. Finite stretch (ragged2e) makes a short line loose,
// so the line breaker hyphenates where that evens out the right edge.
func TestRaggedStretchHyphenates(t *testing.T) {
	if got := hyphenatedLines(raggedStretchLines(t, HAlignLeft, 0, raggedStretchText)); got != 0 {
		t.Errorf("infinite stretch: %d hyphenated lines, want 0", got)
	}
	if got := hyphenatedLines(raggedStretchLines(t, HAlignLeft, bag.MustSP("20pt"), raggedStretchText)); got == 0 {
		t.Error("finite stretch: no hyphenated line, want some")
	}
}

// The spaces of a paragraph with finite ragged stretch do not stretch: all of
// a line's slack goes to its end.
func TestRaggedStretchRigidSpaces(t *testing.T) {
	lines := raggedStretchLines(t, HAlignLeft, bag.MustSP("20pt"), raggedStretchText)
	var space bag.ScaledPoint
	for i, hl := range lines {
		for e := hl.List; e != nil; e = e.Next() {
			g, ok := e.(*node.Glue)
			if !ok || g.Subtype != node.GlueDefault || g.Width == 0 {
				continue
			}
			if space == 0 {
				space = g.Width
			} else if g.Width != space {
				t.Fatalf("line %d: space %s, want %s", i, g.Width, space)
			}
		}
	}
	if space == 0 {
		t.Fatal("no space found")
	}
}

// The last line of a centered or right aligned paragraph stays centered or
// right aligned: the fil glue at the paragraph's end must not outweigh the
// finite stretch and set it at the start.
func TestRaggedStretchLastLine(t *testing.T) {
	const tol = 2 * bag.Factor
	lines := raggedStretchLines(t, HAlignCenter, bag.MustSP("20pt"), raggedStretchText)
	last := lines[len(lines)-1]
	left, right := gapsOf(last)
	if d := left - right; d > tol || d < -tol {
		t.Errorf("center: last line gaps %s and %s, want equal", left, right)
	}
	lines = raggedStretchLines(t, HAlignRight, bag.MustSP("20pt"), raggedStretchText)
	last = lines[len(lines)-1]
	if _, right := gapsOf(last); right > tol {
		t.Errorf("right: last line ends %s before the edge, want 0", right)
	}
	// A line before a forced break as well.
	lines = raggedStretchLines(t, HAlignRight, bag.MustSP("20pt"), "kurz\nund noch eine Zeile")
	if _, right := gapsOf(lines[0]); right > tol {
		t.Errorf("right: line before a forced break ends %s before the edge, want 0", right)
	}
}

// The natural width of a line leaves out the edge glue with finite stretch,
// as it leaves out glue of infinite stretch, or a table cell with ragged text
// would measure as wide as its column.
func TestRaggedStretchNaturalWidth(t *testing.T) {
	for _, align := range []HorizontalAlignment{HAlignLeft, HAlignRight, HAlignCenter} {
		lines := raggedStretchLines(t, align, bag.MustSP("20pt"), raggedStretchText)
		hl := lines[0]
		left, right := gapsOf(hl)
		if got, want := naturalWidthWithoutStretch(hl), hl.Width-left-right; got != want {
			t.Errorf("align %d: natural width %s, want %s", align, got, want)
		}
	}
}
