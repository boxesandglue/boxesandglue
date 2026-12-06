package parser

import (
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// F-3: stem blocks.
func TestStemBlocks(t *testing.T) {
	for _, tc := range []struct{ src, notation, lines string }{
		{"[stem]\n++++\nx^2\n++++", "asciimath", "x^2"},
		{"[latexmath]\n++++\n\\alpha\n++++", "latexmath", "\\alpha"},
		{"[asciimath]\n++++\na+b\n++++", "asciimath", "a+b"},
		{":stem: latexmath\n\n[stem]\n++++\nx\n++++", "latexmath", "x"},
		{":stem: tex\n\n[stem]\n++++\nx\n++++", "latexmath", "x"},
		{"[stem]\nx + y\nz", "asciimath", "x + y\nz"},
		{"[latexmath]\nx", "latexmath", "x"},
	} {
		doc, d := parse(t, tc.src, Options{})
		b, ok := doc.Blocks[len(doc.Blocks)-1].(*ast.BlockNode)
		if !ok || b.Name != "stem" || b.Attributes["notation"] != tc.notation || b.Lines != tc.lines || len(d) != 0 {
			t.Errorf("%q: %#v %v", tc.src, doc.Blocks, d)
		}
	}
	doc, _ := parse(t, "[pass]\n++++\nx\n++++", Options{})
	if b := doc.Blocks[0].(*ast.BlockNode); b.Name != "pass" {
		t.Errorf("a pass block stays a pass block: %s", b.Name)
	}
}

// F-2: an indented paragraph after a blank line belongs to the list item.
func TestLiteralAfterListItem(t *testing.T) {
	doc, d := parse(t, ". Open a terminal:\n\n $ bundle\n\n. Next\n\nafter", Options{})
	if got := shape(doc.Blocks); got != "ol([p[Open a terminal:] literal<$ bundle>] [p[Next]]) p[after]" {
		t.Errorf("shape %q (%v)", got, d)
	}
	// no blank line: the indented line is text of the item
	doc, _ = parse(t, ". One\n  two\n", Options{})
	if got := shape(doc.Blocks); got != "ol([p[One⏎two]])" {
		t.Errorf("shape %q", got)
	}
}

// F-1: an attribute list before the document title belongs to the title.
func TestMetadataBeforeDocumentTitle(t *testing.T) {
	doc, d := parse(t, "[#start.role]\n= Document Title\n:a: b\n\ntext", Options{})
	if ast.PlainText(doc.Title) != "Document Title" || len(doc.Blocks) != 1 || len(d) != 0 {
		t.Errorf("title %q, blocks %v, %v", ast.PlainText(doc.Title), doc.Blocks, d)
	}
	if _, ok := doc.Blocks[0].(*ast.Paragraph); !ok || doc.Attributes["a"] != "b" {
		t.Errorf("blocks %#v attrs %v", doc.Blocks, doc.Attributes)
	}
	// no title: the list stays with the first block
	doc, _ = parse(t, "[quote]\nq", Options{})
	if b, ok := doc.Blocks[0].(*ast.BlockNode); !ok || b.Name != "quote" {
		t.Errorf("blocks %#v", doc.Blocks)
	}
}

// G-1: description lists with several terms and an anchor before the term.
func TestDescriptionTerms(t *testing.T) {
	doc, d := parse(t, "CPU::\nProcessor::\nThe brain.\n\nRAM:: memory\n", Options{})
	l := doc.Blocks[0].(*ast.List)
	if len(d) != 0 || len(l.Items) != 2 || len(l.Items[0].Terms) != 2 || ast.PlainText(l.Items[0].Terms[1]) != "Processor" ||
		ast.PlainText(l.Items[0].Blocks[0].(*ast.Paragraph).Content) != "The brain." {
		t.Errorf("items %d, %v", len(l.Items), d)
	}
	doc, _ = parse(t, "[[def]]single:: A special.\n\nnext:: more", Options{})
	l = doc.Blocks[0].(*ast.List)
	if len(l.Items) != 2 {
		t.Fatalf("items %d", len(l.Items))
	}
	if _, ok := l.Items[0].Terms[0][0].(*ast.Anchor); !ok {
		t.Errorf("term %#v", l.Items[0].Terms[0])
	}
}

// G-2: the columns of a table come from the first line that is not blank.
func TestImplicitColumnsSkipBlankLines(t *testing.T) {
	doc, d := parse(t, "|===\n\n| A | B\n\n| C | D\n|===\n", Options{})
	tb := doc.Blocks[0].(*ast.Table)
	if len(d) != 0 || len(tb.Columns) != 2 || len(tb.Body) != 2 {
		t.Errorf("%d columns, %d rows, %v", len(tb.Columns), len(tb.Body), d)
	}
}
