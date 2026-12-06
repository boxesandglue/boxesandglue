// Package rendertest is the conformance suite every renderer must pass
// (specification FR-24).
package rendertest

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/render"
)

// Sample is a small document every renderer must be able to render.
func Sample() *ast.Document {
	t := func(s string) ast.Inlines { return ast.Inlines{&ast.Text{Value: s}} }
	return &ast.Document{
		Title: t("Sample"),
		Blocks: ast.Blocks{
			&ast.Paragraph{Content: ast.Inlines{&ast.Text{Value: "A <b> & \"quoted\" "}, &ast.Strong{Content: t("word")}}},
			&ast.Section{Level: 1, BlockMeta: ast.BlockMeta{ID: "s", Title: t("Section")}, Blocks: ast.Blocks{
				&ast.Paragraph{Content: t("Text.")},
			}},
		},
	}
}

func output(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	fsys := root.FS()
	files := map[string][]byte{}
	err = fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		files[p] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func render1(t *testing.T, mk func() render.Renderer, doc *ast.Document) (map[string][]byte, error) {
	t.Helper()
	dest := t.TempDir()
	h, err := render.NewDirHost(dest, "")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = h.Close() }()
	err = render.Run(context.Background(), mk(), render.Request{Document: doc}, h)
	return output(t, dest), err
}

// Run runs the suite against the renderer that mk makes.
func Run(t *testing.T, mk func() render.Renderer) {
	t.Helper()
	info, err := mk().Info(context.Background())
	if err != nil || info.Name == "" {
		t.Fatalf("Info: %+v, %v", info, err)
	}
	if err := render.NewRegistry().Register(mk()); err != nil {
		t.Errorf("the renderer cannot be registered: %v", err)
	}

	t.Run("renders the sample", func(t *testing.T) {
		files, err := render1(t, mk, Sample())
		if err != nil {
			t.Fatal(err)
		}
		if len(files) == 0 {
			t.Fatal("the renderer wrote no file")
		}
		for name, b := range files {
			if len(b) == 0 {
				t.Errorf("%s is empty", name)
			}
		}
	})

	t.Run("is deterministic", func(t *testing.T) {
		a, err := render1(t, mk, Sample())
		if err != nil {
			t.Fatal(err)
		}
		b, err := render1(t, mk, Sample())
		if err != nil {
			t.Fatal(err)
		}
		if len(a) != len(b) {
			t.Fatalf("%d files, then %d", len(a), len(b))
		}
		for name, x := range a {
			if !bytes.Equal(x, b[name]) {
				t.Errorf("%s differs between two runs", name)
			}
		}
	})

	t.Run("renders an empty document", func(t *testing.T) {
		if _, err := render1(t, mk, &ast.Document{}); err != nil {
			t.Errorf("an empty document: %v", err)
		}
	})

	t.Run("a cancelled context stops it and leaves nothing", func(t *testing.T) {
		dest := t.TempDir()
		h, _ := render.NewDirHost(dest, "")
		defer func() { _ = h.Close() }()
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		err := render.Run(ctx, mk(), render.Request{Document: Sample()}, h)
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
		if len(output(t, dest)) != 0 {
			t.Error("output left after cancellation")
		}
	})

	if _, ok := mk().(render.Themer); ok {
		t.Run("the default theme compiles and changes nothing", func(t *testing.T) {
			st := mk().(render.Themer)
			def, err := st.DefaultTheme(context.Background())
			if err != nil || len(def) == 0 {
				t.Fatalf("DefaultTheme: %d bytes, %v", len(def), err)
			}
			again, _ := st.DefaultTheme(context.Background())
			if !bytes.Equal(def, again) {
				t.Error("DefaultTheme is not deterministic")
			}
			if st.ThemeFormat() == "" || st.ThemeFormat()[0] != '.' {
				t.Errorf("ThemeFormat = %q, want an extension with the dot", st.ThemeFormat())
			}
			diags, err := st.CheckTheme(context.Background(), def)
			if err != nil {
				t.Fatalf("CheckTheme(default): %v", err)
			}
			for _, d := range diags {
				if d.Severity == render.SeverityError {
					t.Errorf("the default theme has an error: %+v", d)
				}
			}
			plain, err := render1(t, mk, Sample())
			if err != nil {
				t.Fatal(err)
			}
			dest := t.TempDir()
			h, _ := render.NewDirHost(dest, "")
			defer func() { _ = h.Close() }()
			if err := render.Run(context.Background(), mk(), render.Request{Document: Sample(), Theme: def}, h); err != nil {
				t.Fatal(err)
			}
			themed := output(t, dest)
			for name, b := range plain {
				if !bytes.Equal(b, themed[name]) {
					t.Errorf("%s differs with the default theme", name)
				}
			}
		})
	}

	t.Run("does not panic without a document", func(t *testing.T) {
		dest := t.TempDir()
		h, _ := render.NewDirHost(dest, "")
		defer func() { _ = h.Close() }()
		if err := mk().Render(context.Background(), render.Request{}, h); err == nil {
			t.Error("Render accepted a request with no document")
		}
	})
}
