package text

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/render"
	"github.com/dihedron/galley/pkg/render/rendertest"
)

func doc() *ast.Document {
	t := func(s string) ast.Inlines { return ast.Inlines{&ast.Text{Value: s}} }
	return &ast.Document{
		Title: t("A book"),
		Blocks: ast.Blocks{
			&ast.Paragraph{Content: ast.Inlines{&ast.Text{Value: "Preamble with "}, &ast.Strong{Content: t("bold")}, &ast.Text{Value: "."}}},
			&ast.Section{Level: 1, BlockMeta: ast.BlockMeta{Title: t("Intro")}, Blocks: ast.Blocks{
				&ast.Paragraph{Content: t("First.")},
				&ast.Section{Level: 2, BlockMeta: ast.BlockMeta{Title: t("Deeper")}, Blocks: ast.Blocks{
					&ast.Paragraph{Content: ast.Inlines{&ast.Emphasis{Content: ast.Inlines{&ast.Monospace{Content: t("code")}}}}},
				}},
			}},
		},
	}
}

func TestRendersTheDocumentAsPlainText(t *testing.T) {
	dest := t.TempDir()
	h, err := render.NewDirHost(dest, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := render.Run(context.Background(), New(), render.Request{Document: doc()}, h); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dest, "document.txt"))
	if err != nil {
		t.Fatal(err)
	}
	want := "A book\n\nPreamble with bold.\n\n# Intro\n\nFirst.\n\n## Deeper\n\ncode\n"
	if string(got) != want {
		t.Errorf("output:\n%q\nwant:\n%q", got, want)
	}
}

func TestTheOutputNameIsAnOption(t *testing.T) {
	dest := t.TempDir()
	h, _ := render.NewDirHost(dest, "")
	req := render.Request{Document: doc(), Options: map[string]string{"output": "sub/x.txt"}}
	if err := render.Run(context.Background(), New(), req, h); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dest, "sub", "x.txt")); err != nil {
		t.Error(err)
	}
}

func TestConformance(t *testing.T) {
	rendertest.Run(t, func() render.Renderer { return New() })
}

// weird is a block the renderer does not know.
type weird struct{ *ast.Paragraph }

func (weird) Kind() string { return "weird" }

func TestAnUnknownBlockIsReportedNotDropped(t *testing.T) {
	d := &ast.Document{Blocks: ast.Blocks{weird{&ast.Paragraph{}}, &ast.Paragraph{Content: ast.Inlines{&ast.Text{Value: "kept"}}}}}
	h, _ := render.NewDirHost(t.TempDir(), "")
	if err := render.Run(context.Background(), New(), render.Request{Document: d}, h); err != nil {
		t.Fatal(err)
	}
	got := h.Diagnostics()
	if len(got) != 1 || got[0].Code != "text.unsupported" || got[0].Severity != render.SeverityWarning {
		t.Errorf("diagnostics = %+v", got)
	}
}

func TestInfo(t *testing.T) {
	info, err := New().Info(context.Background())
	if err != nil || info.Name != "text" || len(info.Extensions) != 1 || info.Extensions[0] != ".txt" || len(info.Options) != 1 {
		t.Errorf("Info = %+v, %v", info, err)
	}
}

func TestRendersBlocksAndLists(t *testing.T) {
	p := func(s string) *ast.Paragraph { return &ast.Paragraph{Content: ast.Inlines{&ast.Text{Value: s}}} }
	item := func(bs ...ast.Block) *ast.ListItem { return &ast.ListItem{Blocks: bs} }
	d := &ast.Document{Blocks: ast.Blocks{
		&ast.BlockNode{Name: "listing", Lines: "x := 1"},
		&ast.BlockNode{Name: "admonition", BlockMeta: ast.BlockMeta{Style: "NOTE"}, Blocks: ast.Blocks{p("careful")}},
		&ast.BlockNode{Name: "sidebar", Blocks: ast.Blocks{p("aside")}},
		&ast.List{Variant: "unordered", Items: []*ast.ListItem{
			item(p("a\nb"), &ast.List{Variant: "ordered", Items: []*ast.ListItem{item(p("n1")), item(p("n2"))}}, &ast.BlockNode{Name: "listing", Lines: "code"}),
			item(p("c")),
		}},
		&ast.List{Variant: "description", Items: []*ast.ListItem{
			{Terms: []ast.Inlines{{&ast.Text{Value: "term"}}}, Blocks: ast.Blocks{p("def")}},
			{Terms: []ast.Inlines{{&ast.Text{Value: "bare"}}}},
		}},
		&ast.Table{
			Header: []*ast.Row{{Cells: []*ast.Cell{{Blocks: ast.Blocks{p("h1")}}, {Blocks: ast.Blocks{p("h2")}}}}},
			Body:   []*ast.Row{{Cells: []*ast.Cell{{Blocks: ast.Blocks{p("a\nb")}}, {Blocks: ast.Blocks{&ast.BlockNode{Name: "literal", Lines: "l"}}}}}},
			Footer: []*ast.Row{{Cells: []*ast.Cell{{}, {Blocks: ast.Blocks{p("9")}}}}},
		},
		&ast.Break{Variant: "thematic"},
		&ast.Macro{Name: "image", Target: "a.png"},
	}}
	dest := t.TempDir()
	h, _ := render.NewDirHost(dest, "")
	if err := render.Run(context.Background(), New(), render.Request{Document: d}, h); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(filepath.Join(dest, "document.txt"))
	want := "x := 1\n\nNOTE:\n\ncareful\n\naside\n\n* a\n  b\n  1. n1\n  2. n2\n  code\n* c\n\nterm:\n  def\nbare:\n\nh1 | h2\n---\na b | l\n---\n | 9\n\n---\n\n[image: a.png]\n"
	if string(got) != want {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}
