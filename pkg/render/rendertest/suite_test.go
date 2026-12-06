package rendertest

import (
	"context"
	"errors"
	"io"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/render"
)

// mini is the smallest renderer that passes the suite.
type mini struct{}

func (mini) Info(context.Context) (render.Info, error) {
	return render.Info{Name: "mini", Extensions: []string{".mini"}}, nil
}

func (mini) Render(ctx context.Context, req render.Request, h render.Host) error {
	if req.Document == nil {
		return errors.New("mini: no document")
	}
	w, err := h.Create(ctx, "out.mini")
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, ast.PlainText(req.Document.Title)+"\n"); err != nil {
		return err
	}
	return w.Close()
}

func TestSuiteAcceptsAConformingRenderer(t *testing.T) {
	Run(t, func() render.Renderer { return mini{} })
}
