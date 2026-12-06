package clitest

import (
	"context"
	"testing"

	"github.com/dihedron/galley/pkg/render"
	"github.com/dihedron/galley/pkg/render/rendertest"
)

func TestFakesAreRenderers(t *testing.T) {
	env, _, _ := New()
	for _, name := range []string{"plain", "themed"} {
		r, err := env.Renderer(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Render(context.Background(), render.Request{}, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestThemedFakeCompilesItsOwnDefault(t *testing.T) {
	s := Themed{}
	def, _ := s.DefaultTheme(context.Background())
	if diags, err := s.CheckTheme(context.Background(), def); err != nil || len(diags) != 0 {
		t.Errorf("the default theme: %v, %v", diags, err)
	}
	if _, err := s.CheckTheme(context.Background(), []byte{0}); err == nil {
		t.Error("a binary file compiled")
	}
	if s.ThemeFormat() != ".yaml" {
		t.Errorf("ThemeFormat = %q", s.ThemeFormat())
	}
	_ = rendertest.Sample
}

func TestThemedFakeReportsUnknownKeys(t *testing.T) {
	diags, err := Themed{}.CheckTheme(context.Background(), []byte("# c\ncolor: red\nfont: x\n"))
	if err != nil || len(diags) != 1 || diags[0].Span.Start.Line != 3 {
		t.Errorf("diags = %+v, %v", diags, err)
	}
}
