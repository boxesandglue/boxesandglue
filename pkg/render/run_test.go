package render

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

type fn func(ctx context.Context, req Request, h Host) error

func (f fn) Info(context.Context) (Info, error)                  { return Info{Name: "fn"}, nil }
func (f fn) Render(ctx context.Context, r Request, h Host) error { return f(ctx, r, h) }

func runWith(t *testing.T, f fn, req Request) (string, error) {
	t.Helper()
	dest := t.TempDir()
	h, err := NewDirHost(dest, "")
	if err != nil {
		t.Fatal(err)
	}
	return dest, Run(context.Background(), f, req, h)
}

func TestRunCommitsOnSuccess(t *testing.T) {
	dest, err := runWith(t, func(ctx context.Context, _ Request, h Host) error {
		w, err := h.Create(ctx, "a.txt")
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, "ok")
		return err
	}, Request{Document: &ast.Document{}})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(dest + "/a.txt"); string(b) != "ok" {
		t.Errorf("a.txt = %q", b)
	}
}

// INV-7: a failed conversion leaves no partial output.
func TestRunLeavesNothingOnError(t *testing.T) {
	dest, err := runWith(t, func(ctx context.Context, _ Request, h Host) error {
		w, _ := h.Create(ctx, "a.txt")
		_, _ = io.WriteString(w, "half")
		return errors.New("boom")
	}, Request{Document: &ast.Document{}})
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
	if ents, _ := os.ReadDir(dest); len(ents) != 0 {
		t.Errorf("%d entries left", len(ents))
	}
}

// FR-23: the command recovers at the renderer boundary.
func TestRunRecoversAPanic(t *testing.T) {
	dest, err := runWith(t, func(ctx context.Context, _ Request, h Host) error {
		_, _ = h.Create(ctx, "a.txt")
		panic("bad")
	}, Request{Document: &ast.Document{}})
	if err == nil || !strings.Contains(err.Error(), "panicked") {
		t.Fatalf("err = %v", err)
	}
	if ents, _ := os.ReadDir(dest); len(ents) != 0 {
		t.Errorf("%d entries left", len(ents))
	}
}

func TestRunRefusesAMissingDocument(t *testing.T) {
	if _, err := runWith(t, func(context.Context, Request, Host) error { return nil }, Request{}); err == nil {
		t.Error("a request with no document was accepted")
	}
}

func TestRunHonoursCancellation(t *testing.T) {
	dest := t.TempDir()
	h, _ := NewDirHost(dest, "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := Run(ctx, fn(func(context.Context, Request, Host) error { called = true; return nil }), Request{Document: &ast.Document{}}, h)
	if !errors.Is(err, context.Canceled) || called {
		t.Errorf("err = %v, renderer called = %t", err, called)
	}
}
