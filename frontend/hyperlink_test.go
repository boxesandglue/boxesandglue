package frontend

import (
	"io"
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/document"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// linkedText returns what the links in the paragraph te enclose, a glyph as
// its text and any other box as "□", one string per link.
func linkedText(t *testing.T, fe *Document, te *Text) []string {
	t.Helper()
	vl, _, err := fe.FormatParagraph(te, bag.MustSP("300pt"))
	if err != nil {
		t.Fatal(err)
	}
	var links []string
	var cur *strings.Builder
	var walk func(n node.Node)
	walk = func(n node.Node) {
		for ; n != nil; n = n.Next() {
			switch v := n.(type) {
			case *node.HList:
				if o, _ := v.Attributes["origin"].(string); o == "line" {
					walk(v.List)
				} else if cur != nil {
					cur.WriteString("□")
				}
			case *node.Glyph:
				if cur != nil {
					cur.WriteString(v.Components)
				}
			case *node.StartStop:
				if v.Action == node.ActionHyperlink {
					cur = &strings.Builder{}
				} else if v.StartNode != nil && v.StartNode.Action == node.ActionHyperlink {
					links = append(links, cur.String())
					cur = nil
				}
			}
		}
	}
	walk(vl.List)
	return links
}

// A link ends with its text: a text without the link or a box right after it
// is not part of it, a text with the same link continues it.
func TestLinkEndsWithItsText(t *testing.T) {
	fe, err := NewForWriter(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	ff := fe.NewFontFamily("test")
	if err := ff.AddMember(&FontSource{Location: "../qa/fonts/upem/fonts/texgyreheros-regular.otf"}, FontWeight400, FontStyleNormal); err != nil {
		t.Fatal(err)
	}
	hl := document.Hyperlink{URI: "https://example.com"}
	link := func(s string) *Text {
		te := NewText()
		te.Settings[SettingHyperlink] = hl
		te.Items = append(te.Items, s)
		return te
	}
	plain := func(s string) *Text {
		te := NewText()
		te.Settings[SettingColor] = "red"
		te.Items = append(te.Items, s)
		return te
	}
	box := func() node.Node {
		r := node.NewRule()
		r.Width, r.Height = bag.MustSP("5pt"), bag.MustSP("5pt")
		return node.Hpack(r)
	}
	for _, tc := range []struct {
		name  string
		items []any
		want  string
	}{
		{"text after", []any{"a ", link("bc"), plain("de"), " f"}, "bc"},
		{"box after", []any{"a ", link("bc"), box(), " f"}, "bc"},
		{"same link after", []any{"a ", link("bc"), link("de"), " f"}, "bcde"},
		{"string after", []any{"a ", link("bc"), "de"}, "bc"},
		{"at the end", []any{"a ", link("bc")}, "bc"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			te := NewText()
			te.Settings[SettingFontFamily] = ff
			te.Settings[SettingSize] = bag.MustSP("10pt")
			te.Items = tc.items
			if got := strings.Join(linkedText(t, fe, te), ","); got != tc.want {
				t.Errorf("the link encloses %q, want %q", got, tc.want)
			}
		})
	}
}
