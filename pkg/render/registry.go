package render

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Registry finds renderers by name and by file extension. There is no
// package-level registry: the command builds one.
type Registry struct {
	byName map[string]Renderer
	byExt  map[string]Renderer
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry {
	return &Registry{byName: map[string]Renderer{}, byExt: map[string]Renderer{}}
}

// Register adds a renderer. A name or an extension that is already taken is
// an error: a renderer never replaces another (FR-22).
func (r *Registry) Register(rd Renderer) error {
	info, err := rd.Info(context.Background())
	if err != nil {
		return fmt.Errorf("render: info: %w", err)
	}
	if info.Name == "" {
		return errors.New("render: a renderer has no name")
	}
	if _, ok := r.byName[info.Name]; ok {
		return fmt.Errorf("render: %q is already registered", info.Name)
	}
	exts := make([]string, len(info.Extensions))
	for i, e := range info.Extensions {
		exts[i] = normalizeExt(e)
		if _, ok := r.byExt[exts[i]]; ok {
			return fmt.Errorf("render: the extension %q is already taken", exts[i])
		}
	}
	r.byName[info.Name] = rd
	for _, e := range exts {
		r.byExt[e] = rd
	}
	return nil
}

// Lookup returns the renderer of a name.
func (r *Registry) Lookup(name string) (Renderer, bool) {
	rd, ok := r.byName[name]
	return rd, ok
}

// ByExtension returns the renderer that writes files with an extension, with
// or without the dot, in any case.
func (r *Registry) ByExtension(ext string) (Renderer, bool) {
	rd, ok := r.byExt[normalizeExt(ext)]
	return rd, ok
}

// Names returns the registered names, sorted.
func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.byName))
	for n := range r.byName {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func normalizeExt(e string) string {
	return "." + strings.TrimPrefix(strings.ToLower(e), ".")
}
