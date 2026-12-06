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
