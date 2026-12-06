package parser

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

func parse(t *testing.T, src string, o Options) (*ast.Document, []Diagnostic) {
	t.Helper()
	return Parse(context.Background(), "doc.adoc", []byte(src), o)
}

// outline renders the tree as one line per block: "§1 title", "¶ text".
func outline(bs ast.Blocks) string {
	var sb strings.Builder
	var walk func(bs ast.Blocks, depth int)
	walk = func(bs ast.Blocks, depth int) {
		for _, b := range bs {
			ind := strings.Repeat(" ", depth)
			switch b := b.(type) {
			case *ast.Section:
				sb.WriteString(ind + "§" + string(rune('0'+b.Level)) + " " + ast.PlainText(b.Title) + " #" + b.ID + "\n")
				walk(b.Blocks, depth+1)
			case *ast.Paragraph:
				sb.WriteString(ind + "¶ " + strings.ReplaceAll(ast.PlainText(b.Content), "\n", "⏎") + "\n")
			}
		}
	}
	walk(bs, 0)
	return sb.String()
}

func TestHeader(t *testing.T) {
	doc, d := parse(t, "// c\n\n= The Title\nJane Doe\nv1.0\n:a: one\n:B: two\n\nbody", Options{})
	if ast.PlainText(doc.Title) != "The Title" {
		t.Errorf("title = %q", ast.PlainText(doc.Title))
	}
	for k, want := range map[string]string{"author": "Jane Doe", "revision": "v1.0", "a": "one", "b": "two"} {
		if doc.Attributes[k] != want {
			t.Errorf("attribute %s = %q, want %q", k, doc.Attributes[k], want)
		}
	}
	if outline(doc.Blocks) != "¶ body\n" || len(d) != 0 {
		t.Errorf("blocks %q diagnostics %v", outline(doc.Blocks), d)
	}
}

func TestNoHeader(t *testing.T) {
	doc, _ := parse(t, "just text", Options{})
	if doc.Title != nil || outline(doc.Blocks) != "¶ just text\n" {
		t.Errorf("doc = %+v", doc)
	}
	doc, _ = parse(t, "", Options{})
	if len(doc.Blocks) != 0 {
		t.Error("blocks from nothing")
	}
}

func TestEntries(t *testing.T) {
	doc, _ := parse(t, "= T\n:a: 1\n:b: 2\n:!a:\n:c!:\n:long: one \\\ntwo\n\ntext", Options{Attributes: map[string]string{"c": "x", "d": "y"}})
	if _, ok := doc.Attributes["a"]; ok {
		t.Error("a should be unset")
	}
	if _, ok := doc.Attributes["c"]; ok {
		t.Error("c should be unset")
	}
	if doc.Attributes["b"] != "2" || doc.Attributes["d"] != "y" || doc.Attributes["long"] != "one two" {
		t.Errorf("attributes = %v", doc.Attributes)
	}
	// an entry in the body affects the lines after it, the header copy stays
	doc, _ = parse(t, "= T\n:a: 1\n\npara\n\n:a: 2\n\npara 2", Options{})
	if doc.Attributes["a"] != "1" {
		t.Errorf("header attributes changed: %v", doc.Attributes)
	}
}

func TestInitialAttributeUnset(t *testing.T) {
	doc, _ := parse(t, "text", Options{Attributes: map[string]string{"x!": "", "y": "1"}})
	if _, ok := doc.Attributes["x"]; ok || doc.Attributes["y"] != "1" {
		t.Errorf("attributes = %v", doc.Attributes)
	}
}

func TestSections(t *testing.T) {
	src := "= T\n\nintro\n\n== A\n\na text\n\n=== A1\n\ndeep\n\n== B\n\nb text\n"
	doc, d := parse(t, src, Options{})
	want := "¶ intro\n§1 A #_a\n ¶ a text\n §2 A1 #_a1\n  ¶ deep\n§1 B #_b\n ¶ b text\n"
	if got := outline(doc.Blocks); got != want || len(d) != 0 {
		t.Errorf("outline:\n%s\nwant:\n%s\ndiagnostics %v", got, want, d)
	}
}

func TestSectionProblems(t *testing.T) {
	_, d := parse(t, "== A\n\n==== skipped\n\ntext", Options{})
	if len(d) != 1 || d[0].Code != "section.sequence" {
		t.Errorf("skip: %v", d)
	}
	doc, d := parse(t, "text\n\n= Zero\n\nx", Options{})
	if len(d) != 1 || d[0].Code != "section.level0" || doc.Blocks[1].(*ast.Section).Level != 0 {
		t.Errorf("level 0: %v", d)
	}
	_, d = parse(t, "text\n\n= Zero\n\nx", Options{Doctype: "book"})
	if len(d) != 0 {
		t.Errorf("level 0 in a book: %v", d)
	}
	// F-1: a special section at level 0 in a book is a chapter-level section
	for _, style := range []string{"preface", "appendix", "colophon", "chapter"} {
		doc, d = parse(t, "= T\n\n["+style+"]\n= Special\n\n=== Sub\n\nx", Options{Doctype: "book"})
		sec, ok := doc.Blocks[0].(*ast.Section)
		if !ok || sec.Level != 1 || len(d) != 0 {
			t.Errorf("%s at level 0 in a book: %v", style, d)
		}
	}
	doc, _ = parse(t, "= T\n\n[appendix]\n= Special\n\nx", Options{})
	if sec := doc.Blocks[0].(*ast.Section); sec.Level != 0 {
		t.Errorf("outside a book the level stays: %d", sec.Level)
	}
	doc, d = parse(t, ":leveloffset: 10\n\n== A", Options{})
	if len(d) != 1 || doc.Blocks[0].(*ast.Section).Level != 5 {
		t.Errorf("clamp: %v", d)
	}
	doc, d = parse(t, "== Top\n\n:leveloffset: +1\n\n== A\n\n:leveloffset: -1\n\n== B", Options{})
	if len(d) != 0 || len(doc.Blocks) != 2 || doc.Blocks[0].(*ast.Section).Blocks[0].(*ast.Section).Level != 2 {
		t.Errorf("leveloffset: %v %s", d, outline(doc.Blocks))
	}
	_, d = parse(t, "======= seven", Options{})
	_ = d // seven "=" is not a title: it is text
	doc, _ = parse(t, "======= seven", Options{})
	if outline(doc.Blocks) != "¶ ======= seven\n" {
		t.Errorf("outline %q", outline(doc.Blocks))
	}
}

func TestSectionIDs(t *testing.T) {
	doc, _ := parse(t, "== Hello, World!\n\n== Hello, World!\n\n== Hello, World!\n\n== Ünï  cødé\n\n== ---", Options{})
	var ids []string
	for _, b := range doc.Blocks {
		ids = append(ids, b.(*ast.Section).ID)
	}
	if got := strings.Join(ids, " "); got != "_hello_world _hello_world_2 _hello_world_3 _ünï_cødé __" && got != "_hello_world _hello_world_2 _hello_world_3 _ünï_cødé _" {
		t.Errorf("ids = %q", got)
	}
}

func TestParagraphs(t *testing.T) {
	src := "one\ntwo\n// dropped\nthree\n\n\n// between\n\n////\nblock\ncomment\n////\n\nfour"
	doc, d := parse(t, src, Options{})
	if got := outline(doc.Blocks); got != "¶ one⏎two⏎three\n¶ four\n" || len(d) != 0 {
		t.Errorf("outline %q diagnostics %v", got, d)
	}
	_, d = parse(t, "////\nnever closed", Options{})
	if len(d) != 1 {
		t.Errorf("open comment: %v", d)
	}
}

func TestBlockMetadata(t *testing.T) {
	src := ".A title\n[[anchor,Ref]]\n[abc#x.r1.r2%o1%o2,k=v,q=\"a b\"]\ntext\n\n[#only]\nmore"
	doc, d := parse(t, src, Options{})
	p := doc.Blocks[0].(*ast.Paragraph)
	if ast.PlainText(p.Title) != "A title" || p.Style != "abc" || p.ID != "x" || p.Reftext != "Ref" ||
		strings.Join(p.Roles, ",") != "r1,r2" || strings.Join(p.Options, ",") != "o1,o2" ||
		p.Attributes["k"] != "v" || p.Attributes["q"] != "a b" {
		t.Errorf("meta = %+v", p.BlockMeta)
	}
	if q := doc.Blocks[1].(*ast.Paragraph); q.ID != "only" {
		t.Errorf("second = %+v", q.BlockMeta)
	}
	if len(d) != 0 {
		t.Errorf("diagnostics %v", d)
	}
	doc, _ = parse(t, "[[a,Ref]]\ntext", Options{})
	if p := doc.Blocks[0].(*ast.Paragraph); p.ID != "a" || p.Reftext != "Ref" {
		t.Errorf("anchor = %+v", p.BlockMeta)
	}
	_, d = parse(t, "text\n\n.dangling", Options{})
	if len(d) != 1 || d[0].Code != "block.metadata" {
		t.Errorf("dangling: %v", d)
	}
	doc, _ = parse(t, "[[sec]]\n== Titled\n\n.T\n[x]\n=== Deep", Options{})
	if s := doc.Blocks[0].(*ast.Section); s.ID != "sec" {
		t.Errorf("section id %q", s.ID)
	}
}

func TestSpans(t *testing.T) {
	doc, _ := parse(t, "= T\n\n== S\n\nl1\nl2\n", Options{})
	s := doc.Blocks[0].(*ast.Section)
	p := s.Blocks[0].(*ast.Paragraph)
	if s.Span.Start.Line != 3 || s.Span.Start.File != "doc.adoc" || s.Span.Start.Col != 1 {
		t.Errorf("section span %+v", s.Span)
	}
	if p.Span.Start.Line != 5 || p.Span.End.Line != 6 {
		t.Errorf("paragraph span %+v", p.Span)
	}
}

func TestPreprocessorIsDrivenByTheAttributes(t *testing.T) {
	doc, _ := parse(t, ":x:\n\nifdef::x[]\nyes\nendif::[]\n\nifndef::x[]\nno\nendif::[]", Options{})
	if got := outline(doc.Blocks); got != "¶ yes\n" {
		t.Errorf("outline %q", got)
	}
}

func TestIncludeThroughRoot(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(dir+"/part.adoc", []byte("== Included\n\ntext"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	doc, d := parse(t, "== Top\n\ninclude::part.adoc[leveloffset=+1]\nafter", Options{Root: root})
	if got := outline(doc.Blocks); got != "§1 Top #_top\n §2 Included #_included\n  ¶ text\n  ¶ after\n" || len(d) != 0 {
		t.Errorf("outline %q diagnostics %v", got, d)
	}
	if p := doc.Blocks[0].(*ast.Section).Blocks[0].(*ast.Section); p.Span.Start.File != "part.adoc" {
		t.Errorf("origin %q", p.Span.Start.File)
	}
}

func TestPreprocessorDiagnosticsAreReturned(t *testing.T) {
	_, d := parse(t, "endif::[]", Options{})
	if len(d) != 1 || d[0].Code != "cond.unmatched" {
		t.Errorf("diagnostics %v", d)
	}
}

func TestLimits(t *testing.T) {
	_, d := parse(t, strings.Repeat("p\n\n", 20), Options{MaxBlocks: 5})
	if len(d) == 0 {
		t.Error("blocks not limited")
	}
	_, d = parse(t, ":a: "+strings.Repeat("x", 100), Options{MaxAttrValue: 10})
	if len(d) == 0 {
		t.Error("attribute value not limited")
	}
	_, d = parse(t, strings.Repeat("x", 100), Options{MaxLine: 10})
	if len(d) == 0 {
		t.Error("line not limited")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	doc, d := Parse(ctx, "d", []byte("a\n\nb"), Options{})
	if doc == nil || len(d) == 0 {
		t.Errorf("cancelled: %v", d)
	}
}

func TestInlineMarkupAndAttributes(t *testing.T) {
	src := "= The *Big* {who}\n:who: Book\n\n== About {who}\n\nSome *bold*\nand _soft_ text, `code`.\n\n:who: Other\n\nBy {who}. +\nNext.\n\n.A *titled* block\nbody"
	doc, d := parse(t, src, Options{})
	if len(d) != 0 {
		t.Errorf("diagnostics %v", d)
	}
	// the title is read when it is met: {who} is not yet defined
	if got := ast.PlainText(doc.Title); got != "The Big {who}" {
		t.Errorf("title %q", got)
	}
	sec := doc.Blocks[0].(*ast.Section)
	if got := ast.PlainText(sec.Title); got != "About Book" {
		t.Errorf("section title %q", got)
	}
	p := sec.Blocks[0].(*ast.Paragraph)
	if len(p.Content) != 7 {
		t.Fatalf("content has %d nodes", len(p.Content))
	}
	// "_soft_" is on the second line: line 7, column 5
	em := p.Content[3].(*ast.Emphasis)
	if em.Span.Start.Line != 7 || em.Span.Start.Col != 5 {
		t.Errorf("emphasis span %v", em.Span)
	}
	q := sec.Blocks[1].(*ast.Paragraph)
	if got := ast.PlainText(q.Content); got != "By Other.\nNext." {
		t.Errorf("second paragraph %q", got)
	}
	r := sec.Blocks[2].(*ast.Paragraph)
	if _, ok := r.Title[1].(*ast.Strong); !ok || r.Title[1].Pos().Start.Col != 4 {
		t.Errorf("block title %+v", r.Title)
	}
}
