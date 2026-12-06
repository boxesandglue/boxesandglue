package asg

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/asciidoc/parser"
)

func convert(t *testing.T, src string) (Node, []Note) {
	t.Helper()
	doc, _ := parser.Parse(context.Background(), "t.adoc", []byte(src), parser.Options{})
	return Document(doc)
}

// same compares a node with the JSON that is written by hand.
func same(t *testing.T, got any, want string) {
	t.Helper()
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var g, w any
	if err := json.Unmarshal(raw, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("bad expectation: %v", err)
	}
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got  %s\nwant %s", raw, want)
	}
}

func blocks(n Node) []Node { return n["blocks"].([]Node) }

func TestHeaderAndLocations(t *testing.T) { // A-1, A-2
	n, notes := convert(t, "= Title\n:toc:\n\nbody\n")
	same(t, n, `{"name":"document","type":"block","attributes":{"toc":""},
	 "header":{"title":[{"name":"text","type":"string","value":"Title","location":[{"line":1,"col":3},{"line":1,"col":7}]}],
	           "location":[{"line":1,"col":1},{"line":2,"col":5}]},
	 "blocks":[{"name":"paragraph","type":"block","inlines":[{"name":"text","type":"string","value":"body","location":[{"line":4,"col":1},{"line":4,"col":4}]}],
	            "location":[{"line":4,"col":1},{"line":4,"col":4}]}],
	 "location":[{"line":1,"col":1},{"line":4,"col":4}]}`)
	if len(notes) != 0 {
		t.Errorf("notes %v", notes)
	}
	n, _ = convert(t, "")
	same(t, n, `{"name":"document","type":"block","location":[{"line":1,"col":1},{"line":1,"col":0}]}`)
}

func TestSections(t *testing.T) { // A-3: generated ids stay out, written ones go in
	n, _ := convert(t, "== One\n\n[#mine]\n== Two\n\n[discrete]\n=== Float\n")
	s := blocks(n)
	if _, ok := s[0]["id"]; ok || s[0]["name"] != "section" || s[0]["level"] != 1 {
		t.Errorf("generated id: %v", s[0])
	}
	if s[1]["id"] != "mine" {
		t.Errorf("written id: %v", s[1])
	}
	h := blocks(s[1])[0]
	if h["name"] != "heading" || h["level"] != 2 {
		t.Errorf("discrete: %v", h)
	}
}

func TestVerbatimForms(t *testing.T) { // A-3
	n, _ := convert(t, "----\na\n b\n----\n\n[listing]\nc\n\n  d\n\n[pass]\n++++\n<x>\n++++\n")
	b := blocks(n)
	same(t, b[0], `{"name":"listing","type":"block","form":"delimited","delimiter":"----",
	 "inlines":[{"name":"text","type":"string","value":"a\n b","location":[{"line":2,"col":1},{"line":3,"col":2}]}],
	 "location":[{"line":1,"col":1},{"line":4,"col":4}]}`)
	if b[1]["form"] != "paragraph" || b[2]["form"] != "indented" || b[2]["name"] != "literal" {
		t.Errorf("forms: %v %v", b[1], b[2])
	}
	if in := b[3]["inlines"].([]Node)[0]; in["name"] != "raw" || b[3]["delimiter"] != "++++" {
		t.Errorf("pass: %v", b[3])
	}
}

func TestParentBlocks(t *testing.T) { // A-3
	n, _ := convert(t, "[NOTE]\n====\ninside\n====\n\n****\nside\n****\n\n[verse]\n____\nline one\n____\n")
	b := blocks(n)
	if b[0]["name"] != "admonition" || b[0]["variant"] != "note" || b[0]["delimiter"] != "====" || len(blocks(b[0])) != 1 {
		t.Errorf("admonition: %v", b[0])
	}
	if b[1]["name"] != "sidebar" || b[1]["form"] != "delimited" {
		t.Errorf("sidebar: %v", b[1])
	}
	if b[2]["name"] != "verse" || b[2]["inlines"].([]Node)[0]["value"] != "line one" {
		t.Errorf("verse: %v", b[2])
	}
}

func TestLists(t *testing.T) { // A-3
	n, _ := convert(t, "* a\n+\nmore\n")
	b := blocks(n)
	item := b[0]["items"].([]Node)[0]
	if b[0]["variant"] != "unordered" || item["marker"] != "*" || len(item["blocks"].([]Node)) != 1 {
		t.Errorf("list: %v", b[0])
	}
	n, _ = convert(t, "term::\nother::\ndesc\n")
	b = blocks(n)
	d := b[0]["items"].([]Node)[0]
	if b[0]["name"] != "dlist" || len(d["terms"].([][]Node)) != 2 || d["name"] != "dlistItem" {
		t.Errorf("dlist: %v", b[0])
	}
	n, _ = convert(t, ". one\n")
	if v := blocks(n)[0]["variant"]; v != "ordered" {
		t.Errorf("ordered: %v", v)
	}
}

func TestBreaksMacrosAndMetadata(t *testing.T) { // A-3
	n, notes := convert(t, "'''\n\n<<<\n\n.Title\n[#id.r1%opt,key=v]\nimage::a.png[]\n\nfoo::bar[]\n\n|===\n|a\n|===\n")
	b := blocks(n)
	if b[0]["name"] != "break" || b[0]["variant"] != "thematic" || b[1]["variant"] != "page" {
		t.Errorf("breaks %v %v", b[0], b[1])
	}
	img := b[2]
	md := img["metadata"].(Node)
	if img["name"] != "image" || img["form"] != "macro" || img["target"] != "a.png" || img["id"] != "id" ||
		!reflect.DeepEqual(md["roles"], []string{"r1"}) || !reflect.DeepEqual(md["options"], []string{"opt"}) ||
		md["attributes"].(Node)["key"] != "v" || len(img["title"].([]Node)) != 1 {
		t.Errorf("image: %v", img)
	}
	if len(b) != 4 || len(notes) != 1 || notes[0].Code != "asg.omitted" || !strings.Contains(notes[0].String(), "tables") {
		t.Errorf("blocks %d, notes %v", len(b), notes)
	}
}

func TestInlines(t *testing.T) { // A-4, A-5
	n, notes := convert(t, "*s* __e__ `c` #m# https://x.org[X] <<id,T>> mail@x.org H~2~O x^2^ footnote:[n] ((v)) (((h))) +++raw+++ a +\nb")
	in := blocks(n)[0]["inlines"].([]Node)
	var names []string
	for _, x := range in {
		name := x["name"].(string)
		if v, ok := x["variant"]; ok {
			name += ":" + v.(string)
		}
		if f, ok := x["form"]; ok {
			name += ":" + f.(string)
		}
		if name == "text" {
			continue
		}
		names = append(names, name)
	}
	want := "span:strong:constrained span:emphasis:unconstrained span:code:constrained span:mark:constrained ref:link ref:xref ref:link raw"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("inlines %s\nwant     %s", got, want)
	}
	if len(notes) != 1 || !strings.Contains(notes[0].Message, "footnote") {
		t.Errorf("notes %v", notes)
	}
	var sb strings.Builder
	for _, x := range in {
		if v, ok := x["value"]; ok {
			sb.WriteString(v.(string))
		}
	}
	if got := sb.String(); !strings.Contains(got, "H2O") || !strings.Contains(got, "x2") || !strings.Contains(got, "v") || strings.Contains(got, "h)") {
		t.Errorf("flattened text %q", got)
	}
}

func TestInlinesAlone(t *testing.T) {
	out, notes := Inlines(ast.Inlines{&ast.Text{Span: ast.Span{Start: ast.Position{Line: 1, Col: 1}, End: ast.Position{Line: 1, Col: 3}}, Value: "ab"},
		&ast.UI{Name: "btn", Items: []string{"OK"}}, &ast.Image{Target: "a.png"}})
	if len(out) != 2 || out[1]["value"] != "OK" || len(notes) != 1 {
		t.Errorf("%v %v", out, notes)
	}
	same(t, out[0], `{"name":"text","type":"string","value":"ab","location":[{"line":1,"col":1},{"line":1,"col":2}]}`)
}

func TestIncludedLinesCarryTheirFile(t *testing.T) {
	c := &conv{file: "main.adoc"}
	l := c.loc(ast.Span{Start: ast.Position{File: "main.adoc", Line: 1, Col: 1}, End: ast.Position{File: "part.adoc", Line: 2, Col: 4}})
	same(t, l, `[{"line":1,"col":1},{"line":2,"col":3,"file":["part.adoc"]}]`)
}

func TestNoteString(t *testing.T) {
	n := Note{Span: ast.Span{Start: ast.Position{File: "f", Line: 2, Col: 3}}, Code: "c", Message: "m"}
	if n.String() != "f:2:3: c: m" {
		t.Error(n.String())
	}
}

// FuzzDocument checks that any input gives an ASG that is valid JSON.
func FuzzDocument(f *testing.F) {
	for _, s := range []string{"= T\n\n* a\n+\n----\nx\n----\n", "[NOTE]\n====\n*x* <<a>>\n====\n", "term::\nd\n\n|===\n|a\n|===\n", "'''\n<<<\nimage::a.png[]"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		doc, _ := parser.Parse(context.Background(), "f.adoc", []byte(s), parser.Options{})
		n, _ := Document(doc)
		raw, err := json.Marshal(n)
		if err != nil || !json.Valid(raw) {
			t.Fatalf("invalid JSON: %v", err)
		}
	})
}
