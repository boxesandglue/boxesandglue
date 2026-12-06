package ast

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func sample() *Document {
	sp := func(l int) Span {
		return Span{Start: Position{File: "a.adoc", Line: l, Col: 1}, End: Position{File: "a.adoc", Line: l, Col: 9}}
	}
	return &Document{
		Span:       sp(1),
		Attributes: map[string]string{"toc": "", "author": "Ada"},
		Title:      Inlines{&Text{Span: sp(1), Value: "A book"}},
		Blocks: Blocks{
			&Section{
				Span: sp(3), Level: 1,
				BlockMeta: BlockMeta{ID: "intro", Roles: []string{"lead"}, Attributes: map[string]string{"k": "v"},
					Title: Inlines{&Text{Span: sp(3), Value: "Intro"}}},
				Blocks: Blocks{
					&BlockNode{Span: sp(4), Name: "listing", Lines: "x := 1", BlockMeta: BlockMeta{Style: "source"}},
					&BlockNode{Span: sp(4), Name: "admonition", BlockMeta: BlockMeta{Style: "NOTE"}, Blocks: Blocks{&Paragraph{Span: sp(4)}}},
					&List{Span: sp(4), Variant: "ordered", Marker: ".", Items: []*ListItem{
						{Span: sp(4), Blocks: Blocks{&Paragraph{Span: sp(4)}, &List{Span: sp(4), Variant: "unordered", Marker: "*", Items: []*ListItem{{Span: sp(4)}}}}},
						{Span: sp(4), Terms: []Inlines{{&Text{Span: sp(4), Value: "t"}}}},
					}},
					&Table{Span: sp(4), Format: "psv", Columns: []Column{{Width: 1, Align: "left"}, {Style: "asciidoc"}},
						Header: []*Row{{Cells: []*Cell{{Span: sp(4), Blocks: Blocks{&Paragraph{Span: sp(4)}}}}}},
						Body:   []*Row{{Cells: []*Cell{{Span: sp(4), ColSpan: 2, RowSpan: 2, Align: "center", VAlign: "middle"}}}}},
					&Break{Span: sp(4), Variant: "page"},
					&Macro{Span: sp(4), Name: "image", Target: "a.png"},
					&Paragraph{Span: sp(5), Content: Inlines{
						&Text{Span: sp(5), Value: "Some "},
						&Strong{Span: sp(5), Content: Inlines{&Text{Span: sp(5), Value: "bold"}}},
						&Emphasis{Span: sp(5), Content: Inlines{&Monospace{Span: sp(5), Content: Inlines{&Text{Span: sp(5), Value: "code"}}}}},
						&LineBreak{Span: sp(5)},
						&Mark{Span: sp(5), Roles: []string{"r"}, Content: Inlines{&Superscript{Content: Inlines{&Text{Value: "2"}}}, &Subscript{Content: Inlines{&Text{Value: "i"}}}}},
						&Link{Span: sp(5), Target: "https://x.org", Attributes: map[string]string{"window": "_blank"}, Content: Inlines{&Text{Value: "x"}}},
						&Xref{Span: sp(5), Target: "id", Content: Inlines{&Text{Value: "see"}}},
						&Anchor{Span: sp(5), ID: "a", Reftext: "A"},
						&Image{Span: sp(5), Target: "a.png", Alt: "Alt", Attributes: map[string]string{"width": "3"}},
						&Footnote{Span: sp(5), ID: "n", Content: Inlines{&Text{Value: "note"}}},
						&IndexTerm{Span: sp(5), Terms: []string{"a", "b"}, Visible: true},
						&Passthrough{Span: sp(5), Value: "<b>", Subs: "q"},
						&Stem{Span: sp(5), Notation: "latexmath", Value: "x^2"},
						&UI{Span: sp(5), Name: "menu", Items: []string{"F", "S"}},
					}},
				},
			},
		},
	}
}

func TestJSONRoundTrip(t *testing.T) {
	doc := sample()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(b)
	if err != nil {
		t.Fatalf("Decode: %v\n%s", err, b)
	}
	if !reflect.DeepEqual(got, doc) {
		t.Errorf("round trip changed the tree:\n got %+v\nwant %+v", got, doc)
	}
	again, _ := json.Marshal(got)
	if string(again) != string(b) {
		t.Errorf("encoding is not stable:\n%s\n%s", b, again)
	}
}

func TestJSONNamesTheNodeType(t *testing.T) {
	b, _ := json.Marshal(&Paragraph{Content: Inlines{&Text{Value: "x"}}})
	for _, want := range []string{`"type":"paragraph"`, `"type":"text"`, `"value":"x"`} {
		if !strings.Contains(string(b), want) {
			t.Errorf("%s lacks %s", b, want)
		}
	}
}

func TestDecodeRefusesWhatItDoesNotKnow(t *testing.T) {
	for name, in := range map[string]string{
		"unknown block":   `{"type":"document","blocks":[{"type":"nope"}]}`,
		"unknown inline":  `{"type":"document","blocks":[{"type":"paragraph","content":[{"type":"nope"}]}]}`,
		"no type":         `{"type":"document","blocks":[{}]}`,
		"inline as block": `{"type":"document","blocks":[{"type":"text","value":"x"}]}`,
		"block as inline": `{"type":"document","blocks":[{"type":"paragraph","content":[{"type":"paragraph"}]}]}`,
		"not a document":  `{"type":"paragraph"}`,
		"not json":        `{`,
	} {
		if _, err := Decode([]byte(in)); err == nil {
			t.Errorf("%s: Decode accepted %s", name, in)
		}
	}
}

// A hostile tree must not exhaust the stack.
func TestDecodeLimitsNesting(t *testing.T) {
	in := `{"type":"document","blocks":[` + strings.Repeat(`{"type":"section","level":1,"blocks":[`, MaxDepth+10) +
		strings.Repeat(`]}`, MaxDepth+10) + `]}`
	if _, err := Decode([]byte(in)); err == nil {
		t.Error("a tree deeper than MaxDepth was accepted")
	}
}

func TestKindsAndSpans(t *testing.T) {
	doc := sample()
	if doc.Kind() != "document" || doc.Blocks[0].Kind() != "section" {
		t.Errorf("kinds: %q %q", doc.Kind(), doc.Blocks[0].Kind())
	}
	if got := doc.Blocks[0].Pos().Start.Line; got != 3 {
		t.Errorf("section starts at line %d, want 3", got)
	}
	if s := (Position{File: "a.adoc", Line: 3, Col: 2}).String(); s != "a.adoc:3:2" {
		t.Errorf("Position.String = %q", s)
	}
}

func TestPlainText(t *testing.T) {
	p := sample().Blocks[0].(*Section).Blocks[6].(*Paragraph)
	if got := PlainText(p.Content); got != "Some boldcode\n2ixseeAltb<b>x^2F\u00a0› S" {
		t.Errorf("PlainText = %q", got)
	}
}
