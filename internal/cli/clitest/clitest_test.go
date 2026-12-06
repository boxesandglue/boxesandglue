package clitest

import (
	"context"
	"testing"

	"github.com/dihedron/galley/pkg/render"
	"github.com/dihedron/galley/pkg/render/rendertest"
)

func TestFakesAreRenderers(t *testing.T) {
	env, _, _ := New()
	for _, name := range []string{"plain", "styled"} {
		r, err := env.Renderer(name)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Render(context.Background(), render.Request{}, nil); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestStyledFakeCompilesItsOwnDefault(t *testing.T) {
	s := Styled{}
	def, _ := s.DefaultStyle(context.Background())
	if diags, err := s.CheckStyle(context.Background(), def); err != nil || len(diags) != 0 {
		t.Errorf("the default style: %v, %v", diags, err)
	}
	if _, err := s.CheckStyle(context.Background(), []byte{0}); err == nil {
		t.Error("a binary file compiled")
	}
	if s.StyleFormat() != ".yaml" {
		t.Errorf("StyleFormat = %q", s.StyleFormat())
	}
	_ = rendertest.Sample
}
