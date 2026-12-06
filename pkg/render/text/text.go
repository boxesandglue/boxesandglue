// Package text is the plain-text renderer: the reference implementation of
// render.Renderer and the test double of the conformance suite.
package text

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/render"
)

const defaultOutput = "document.txt"

type renderer struct{}

// New returns the text renderer.
func New() render.Renderer { return renderer{} }

// Info implements render.Renderer.
func (renderer) Info(context.Context) (render.Info, error) {
	return render.Info{
		Name:       "text",
		Version:    "1",
		Extensions: []string{".txt"},
		Options: []render.OptionInfo{
			{Name: "output", Description: "name of the output file", Default: defaultOutput},
		},
	}, nil
}

// Render implements render.Renderer: the title, then the blocks, one blank
// line between them; a section title is its level in "#", then the title.
func (renderer) Render(ctx context.Context, req render.Request, host render.Host) error {
	if req.Document == nil {
		return errors.New("text: the request has no document")
	}
	var parts []string
	if title := ast.PlainText(req.Document.Title); title != "" {
		parts = append(parts, title)
	}
	if err := blocks(ctx, host, req.Document.Blocks, &parts); err != nil {
		return err
	}
	name := req.Options["output"]
	if name == "" {
		name = defaultOutput
	}
	w, err := host.Create(ctx, name)
	if err != nil {
		return err
	}
	text := strings.Join(parts, "\n\n")
	if text != "" {
		text += "\n"
	}
	if _, err := w.Write([]byte(text)); err != nil {
		w.Close()
		return fmt.Errorf("text: %w", err)
	}
	return w.Close()
}

func blocks(ctx context.Context, host render.Host, bs ast.Blocks, parts *[]string) error {
	for _, b := range bs {
		if err := ctx.Err(); err != nil {
			return err
		}
		switch b := b.(type) {
		case *ast.Paragraph:
			*parts = append(*parts, ast.PlainText(b.Content))
		case *ast.Section:
			*parts = append(*parts, strings.Repeat("#", max(b.Level, 1))+" "+ast.PlainText(b.Title))
			if err := blocks(ctx, host, b.Blocks, parts); err != nil {
				return err
			}
		default:
			// FR-15: say so, and do not drop the content silently
			host.Report(render.Diagnostic{
				Severity: render.SeverityWarning, Code: "text.unsupported",
				Message: fmt.Sprintf("the text renderer does not support %q", b.Kind()), Span: b.Pos(),
			})
		}
	}
	return nil
}
