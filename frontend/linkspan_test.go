package frontend

import (
	"io"
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/document"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// lineLinks returns, per line of vl, what each link on that line encloses
// ("|" between two links of one line). It fails if a line has a stop without
// a start before it on the same line or a start without a stop, or if a stop
// closes a start of another line, since the shipout draws the link area from
// the start to the stop.
func lineLinks(t *testing.T, vl *node.VList) []string {
	t.Helper()
	var out []string
	for n := vl.List; n != nil; n = n.Next() {
		line, ok := n.(*node.HList)
		if !ok {
			continue
		}
		var links []string
		var cur *strings.Builder
		var start *node.StartStop
		for e := line.List; e != nil; e = e.Next() {
			switch v := e.(type) {
			case *node.Glyph:
				if cur != nil {
					cur.WriteString(v.Components)
				}
			case *node.Glue:
				if cur != nil {
					cur.WriteString(" ")
				}
			case *node.StartStop:
				if v.StartNode == nil && v.Action == node.ActionHyperlink {
					if start != nil {
						t.Fatalf("line %d: a link starts inside another", len(out)+1)
					}
					start, cur = v, &strings.Builder{}
				} else if v.StartNode != nil && v.StartNode.Action == node.ActionHyperlink {
					if v.StartNode != start {
						t.Fatalf("line %d: a stop closes a start that is not on the line", len(out)+1)
					}
					links = append(links, cur.String())
					start, cur = nil, nil
				}
			}
		}
		if start != nil {
			t.Fatalf("line %d: a link is still open at the end of the line", len(out)+1)
		}
		out = append(out, strings.Join(links, "|"))
	}
	return out
}

func linkSpanText(t *testing.T) (*Document, *FontFamily) {
	t.Helper()
	fe, err := NewForWriter(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ff := fe.NewFontFamily("test")
	if err := ff.AddMember(&FontSource{Location: "../qa/fonts/upem/fonts/texgyreheros-regular.otf"}, FontWeight400, FontStyleNormal); err != nil {
		t.Fatal(err)
	}
	return fe, ff
}

// A link that runs over a line end gets a pair per line: the shipout draws
// one rectangle from the start to the stop, which covered the gap between the
// lines and missed the link text. The parts enclose the ink only, the spaces
// at the line edges stay outside.
func TestLinkOverLineEndIsSplit(t *testing.T) {
	fe, ff := linkSpanText(t)
	link := NewText()
	link.Settings[SettingHyperlink] = document.Hyperlink{URI: "https://example.com"}
	link.Items = []any{"aaa bbb ccc ddd eee fff"}
	te := NewText()
	te.Settings[SettingFontFamily] = ff
	te.Settings[SettingSize] = bag.MustSP("10pt")
	te.Items = []any{"xx ", link, " yy"}
	// About three words fit on a line.
	vl, _, err := fe.FormatParagraph(te, bag.MustSP("60pt"))
	if err != nil {
		t.Fatal(err)
	}
	lines := lineLinks(t, vl)
	if len(lines) < 3 {
		t.Fatalf("got %d lines, want at least 3 to test a link over two line ends", len(lines))
	}
	got := strings.Join(lines, " / ")
	for _, l := range lines {
		if strings.HasPrefix(l, " ") || strings.HasSuffix(l, " ") {
			t.Errorf("a part of the link encloses a space at the line edge: %q", got)
		}
	}
	all := strings.ReplaceAll(strings.ReplaceAll(got, " / ", " "), "|", " ")
	if !strings.Contains(all, "aaa bbb ccc ddd eee fff") {
		t.Errorf("the parts enclose %q, want all of the link text", got)
	}
}

// The starts on the lines after the first are copies that say they continue
// the link, so that the shipout gives all parts one structure element.
func TestLinkPartsAreMarkedContinued(t *testing.T) {
	fe, ff := linkSpanText(t)
	link := NewText()
	link.Settings[SettingHyperlink] = document.Hyperlink{URI: "https://example.com"}
	link.Items = []any{"aaa bbb ccc ddd eee fff"}
	te := NewText()
	te.Settings[SettingFontFamily] = ff
	te.Settings[SettingSize] = bag.MustSP("10pt")
	te.Items = []any{"xx ", link}
	vl, _, err := fe.FormatParagraph(te, bag.MustSP("60pt"))
	if err != nil {
		t.Fatal(err)
	}
	var marks []bool
	var value any
	for n := vl.List; n != nil; n = n.Next() {
		line, ok := n.(*node.HList)
		if !ok {
			continue
		}
		for e := line.List; e != nil; e = e.Next() {
			if s, ok := e.(*node.StartStop); ok && s.StartNode == nil && s.Action == node.ActionHyperlink {
				cont, _ := s.Attributes[document.AttrLinkContinued].(bool)
				marks = append(marks, cont)
				if value == nil {
					value = s.Value
				} else if s.Value != value {
					t.Errorf("a part has a Hyperlink of its own")
				}
			}
		}
	}
	if len(marks) < 2 {
		t.Fatalf("the link has %d parts, want at least 2", len(marks))
	}
	if marks[0] {
		t.Errorf("the first part is marked as continued")
	}
	for i, m := range marks[1:] {
		if !m {
			t.Errorf("part %d is not marked as continued", i+2)
		}
	}
}

// A link on one line keeps its single pair.
func TestLinkOnOneLineUnchanged(t *testing.T) {
	fe, ff := linkSpanText(t)
	link := NewText()
	link.Settings[SettingHyperlink] = document.Hyperlink{URI: "https://example.com"}
	link.Items = []any{"bb"}
	te := NewText()
	te.Settings[SettingFontFamily] = ff
	te.Settings[SettingSize] = bag.MustSP("10pt")
	te.Items = []any{"aa ", link, " cc"}
	vl, _, err := fe.FormatParagraph(te, bag.MustSP("300pt"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(lineLinks(t, vl), " / "); got != "bb" {
		t.Errorf("links %q, want %q", got, "bb")
	}
}
