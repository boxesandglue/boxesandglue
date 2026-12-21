package frontend

import (
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// inlineBoxParagraph returns a paragraph with the test font and the items.
func inlineBoxParagraph(ff *FontFamily, items ...any) *Text {
	te := NewText()
	te.Settings[SettingFontFamily] = ff
	te.Settings[SettingSize] = bag.MustSP("10pt")
	te.Items = items
	return te
}

// inlineBoxSpan returns an inline box with the items and the settings,
// given as pairs of key and value.
func inlineBoxSpan(settings map[SettingType]any, items ...any) *Text {
	te := NewText()
	for k, v := range settings {
		te.Settings[k] = v
	}
	te.Items = items
	return te
}

// edgeOrigins returns the origin of every kern for the edge of an inline
// box in the node list, in list order.
func edgeOrigins(head node.Node) []string {
	var ret []string
	for n := head; n != nil; n = n.Next() {
		if k, ok := n.(*node.Kern); ok && isInlineEdge(k) {
			ret = append(ret, k.Attributes["origin"].(string))
		}
	}
	return ret
}

// TestInlineBoxMargins checks CSS 2.1 §8.3 and §10.3.1: the horizontal
// margins of an inline box apply at its start and its end, and a negative
// margin moves the text next to it closer.
func TestInlineBoxMargins(t *testing.T) {
	fe, ff := lineModelDocument(t)
	width := func(te *Text) bag.ScaledPoint {
		t.Helper()
		head, _, err := fe.Mknodes(te)
		if err != nil {
			t.Fatal(err)
		}
		wd, _, _ := node.Dimensions(head, nil, node.Horizontal)
		return wd
	}
	pt := bag.MustSP
	plain := width(inlineBoxParagraph(ff, "A", inlineBoxSpan(nil, "B"), "C"))
	for _, tc := range []struct {
		name     string
		settings map[SettingType]any
		diff     bag.ScaledPoint
	}{
		{"margin-left", map[SettingType]any{SettingMarginLeft: pt("10pt")}, pt("10pt")},
		{"negative margin-left", map[SettingType]any{SettingMarginLeft: pt("-5pt")}, pt("-5pt")},
		{"negative margin-right", map[SettingType]any{SettingMarginRight: pt("-5pt")}, pt("-5pt")},
		{"margin and padding", map[SettingType]any{SettingMarginLeft: pt("-2pt"), SettingPaddingLeft: pt("3pt"), SettingMarginRight: pt("4pt")}, pt("5pt")},
		// Padding cannot be negative (CSS 2.1 §8.4).
		{"negative padding", map[SettingType]any{SettingPaddingLeft: pt("-5pt")}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := width(inlineBoxParagraph(ff, "A", inlineBoxSpan(tc.settings, "B"), "C"))
			if got-plain != tc.diff {
				t.Errorf("width changes by %s, want %s", got-plain, tc.diff)
			}
		})
	}
}

// TestInlineBoxEdgesOnce checks that the padding of an inline box with
// mixed content comes once at each end, not around each of its strings.
func TestInlineBoxEdgesOnce(t *testing.T) {
	fe, ff := lineModelDocument(t)
	pad := bag.MustSP("10pt")
	span := inlineBoxSpan(map[SettingType]any{
		SettingPaddingLeft:  pad,
		SettingPaddingRight: pad,
		SettingMarginLeft:   pad,
		SettingMarginRight:  pad,
	}, "B", inlineBoxSpan(nil, "C"), "D")
	head, _, err := fe.Mknodes(inlineBoxParagraph(ff, "A", span, "E"))
	if err != nil {
		t.Fatal(err)
	}
	got := edgeOrigins(head)
	want := []string{"margin left", "padding left", "padding right", "margin right"}
	if len(got) != len(want) {
		t.Fatalf("got kerns %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got kerns %q, want %q", got, want)
		}
	}
}

// TestInlineBoxEdgesAroundBackground checks that the background of an
// inline box covers its padding, but not its margin.
func TestInlineBoxEdgesAroundBackground(t *testing.T) {
	fe, ff := lineModelDocument(t)
	pt := bag.MustSP
	span := inlineBoxSpan(map[SettingType]any{
		SettingBackgroundColor: fe.GetColor("yellow"),
		SettingPaddingLeft:     pt("1pt"),
		SettingPaddingRight:    pt("1pt"),
		SettingMarginLeft:      pt("2pt"),
		SettingMarginRight:     pt("2pt"),
	}, "B")
	head, _, err := fe.Mknodes(inlineBoxParagraph(ff, "A", span, "C"))
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for n := head; n != nil; n = n.Next() {
		switch v := n.(type) {
		case *node.Kern:
			if isInlineEdge(v) {
				got = append(got, v.Attributes["origin"].(string))
			}
		case *node.StartStop:
			if v.StartNode == nil {
				got = append(got, "background start")
			} else {
				got = append(got, "background stop")
			}
		}
	}
	want := []string{"margin left", "background start", "padding left", "padding right", "background stop", "margin right"}
	if len(got) != len(want) {
		t.Fatalf("got %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

// TestInlineBoxEdgesRTL checks that a right to left inline box starts at
// its right side: the right padding comes first in the logical order, and
// after the reordering of the line every edge is on its physical side.
func TestInlineBoxEdgesRTL(t *testing.T) {
	fe, ff := lineModelDocument(t)
	pt := bag.MustSP
	span := inlineBoxSpan(map[SettingType]any{
		SettingDirection:    DirectionRTL,
		SettingPaddingLeft:  pt("1pt"),
		SettingPaddingRight: pt("2pt"),
	}, "זח")
	te := inlineBoxParagraph(ff, "אבג ", span, " דהו")
	te.Settings[SettingDirection] = DirectionRTL
	head, _, err := fe.Mknodes(te)
	if err != nil {
		t.Fatal(err)
	}
	got := edgeOrigins(head)
	if len(got) != 2 || got[0] != "padding right" || got[1] != "padding left" {
		t.Errorf("logical order %q, want [padding right, padding left]", got)
	}
	if got := visualLine(t, fe, te); got != "והד |חז| גבא" {
		t.Errorf("got %q", got)
	}
}

// TestInlineBoxEmpty checks CSS 2.1 §9.4.2: an empty inline box with
// margins or padding takes up its space.
func TestInlineBoxEmpty(t *testing.T) {
	fe, ff := lineModelDocument(t)
	pt := bag.MustSP
	head, _, err := fe.Mknodes(inlineBoxParagraph(ff, "A", inlineBoxSpan(map[SettingType]any{
		SettingMarginLeft:  pt("2pt"),
		SettingPaddingLeft: pt("3pt"),
	}), "B"))
	if err != nil {
		t.Fatal(err)
	}
	got := edgeOrigins(head)
	if len(got) != 2 || got[0] != "margin left" || got[1] != "padding left" {
		t.Errorf("got kerns %q, want [margin left, padding left]", got)
	}
}

// TestInlineBoxMarginAtParagraphEdge checks that the margin of an inline
// box at the start of a paragraph stays while the white space next to it
// is removed.
func TestInlineBoxMarginAtParagraphEdge(t *testing.T) {
	fe, ff := lineModelDocument(t)
	pt := bag.MustSP
	span := inlineBoxSpan(map[SettingType]any{
		SettingMarginLeft:  pt("4pt"),
		SettingMarginRight: pt("4pt"),
	}, " one ")
	vl, _, err := fe.FormatParagraph(inlineBoxParagraph(ff, span), pt("200pt"))
	if err != nil {
		t.Fatal(err)
	}
	hl := vl.List.(*node.HList)
	got := edgeOrigins(hl.List)
	if len(got) != 2 || got[0] != "margin left" || got[1] != "margin right" {
		t.Errorf("got kerns %q, want [margin left, margin right]", got)
	}
}
