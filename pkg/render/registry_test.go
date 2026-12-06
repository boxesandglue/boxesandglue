package render

import (
	"context"
	"testing"
)

type fake struct{ info Info }

func (f fake) Info(context.Context) (Info, error)          { return f.info, nil }
func (f fake) Render(context.Context, Request, Host) error { return nil }

func TestRegistry(t *testing.T) {
	reg := NewRegistry()
	a := fake{Info{Name: "html5", Extensions: []string{".html", ".htm"}}}
	b := fake{Info{Name: "pdf", Extensions: []string{".pdf"}}}
	for _, r := range []Renderer{b, a} {
		if err := reg.Register(r); err != nil {
			t.Fatal(err)
		}
	}
	if err := reg.Register(a); err == nil {
		t.Error("a second renderer of the same name was accepted")
	}
	if err := reg.Register(fake{}); err == nil {
		t.Error("a renderer with no name was accepted")
	}
	if got := reg.Names(); len(got) != 2 || got[0] != "html5" || got[1] != "pdf" {
		t.Errorf("Names = %v, want sorted", got)
	}
	if r, ok := reg.Lookup("pdf"); !ok || r == nil {
		t.Error("Lookup(pdf) failed")
	}
	if _, ok := reg.Lookup("nope"); ok {
		t.Error("Lookup(nope) found one")
	}
	if r, ok := reg.ByExtension("HTM"); !ok {
		t.Error("ByExtension(HTM) failed")
	} else if i, _ := r.Info(context.Background()); i.Name != "html5" {
		t.Errorf("ByExtension(HTM) = %s", i.Name)
	}
	if _, ok := reg.ByExtension(".docx"); ok {
		t.Error("ByExtension(.docx) found one")
	}
}

func TestRegistryRefusesAnExtensionTwice(t *testing.T) {
	reg := NewRegistry()
	_ = reg.Register(fake{Info{Name: "a", Extensions: []string{".x"}}})
	if err := reg.Register(fake{Info{Name: "b", Extensions: []string{".x"}}}); err == nil {
		t.Error("two renderers for one extension were accepted")
	}
}
