package rendertest

import (
	"bytes"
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

// themedMini is mini with a theme: a first line "title: X" is the prefix of the output.
type themedMini struct{ mini }

func (themedMini) ThemeFormat() string { return ".theme" }
func (themedMini) DefaultTheme(context.Context) ([]byte, error) {
	return []byte("# the default theme\nprefix: \n"), nil
}
func (themedMini) CheckTheme(_ context.Context, b []byte) ([]render.Diagnostic, error) {
	if !bytes.Contains(b, []byte("prefix:")) {
		return []render.Diagnostic{{Severity: render.SeverityError, Code: "theme.missing", Message: "no prefix"}}, nil
	}
	return nil, nil
}

func (m themedMini) Render(ctx context.Context, req render.Request, h render.Host) error {
	if req.Document == nil {
		return errors.New("mini: no document")
	}
	prefix := ""
	if req.Theme != nil {
		if _, v, ok := bytes.Cut(req.Theme, []byte("prefix:")); ok {
			prefix = string(bytes.TrimSpace(bytes.SplitN(v, []byte("\n"), 2)[0]))
		}
	}
	w, err := h.Create(ctx, "out.mini")
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, prefix+ast.PlainText(req.Document.Title)+"\n"); err != nil {
		return err
	}
	return w.Close()
}

func TestSuiteChecksAThemedRenderer(t *testing.T) {
	Run(t, func() render.Renderer { return themedMini{} })
}
