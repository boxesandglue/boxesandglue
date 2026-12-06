// Package cli is what the commands of galley share: the environment they run
// in (the registry of renderers and the standard streams), so that tests can
// give them others.
package cli

import (
	"fmt"
	"io"

	"github.com/dihedron/galley/pkg/render"
)

// Env is the environment of a command.
type Env struct {
	Registry *render.Registry
	Stdin    io.Reader
	Stdout   io.Writer
	Stderr   io.Writer
}

// Holder is embedded in a command to receive its environment.
type Holder struct{ env *Env }

// SetEnv is called by the command handler before Execute.
func (h *Holder) SetEnv(e *Env) { h.env = e }

// Env returns the environment; it fails if SetEnv was not called.
func (h *Holder) Env() (*Env, error) {
	if h.env == nil {
		return nil, fmt.Errorf("the command has no environment")
	}
	return h.env, nil
}

// Renderer looks a renderer up by name, with an error that lists the names.
func (e *Env) Renderer(name string) (render.Renderer, error) {
	if name == "" {
		return nil, fmt.Errorf("no output format given: use -b with one of %v", e.Registry.Names())
	}
	r, ok := e.Registry.Lookup(name)
	if !ok {
		return nil, fmt.Errorf("unknown output format %q: the formats are %v", name, e.Registry.Names())
	}
	return r, nil
}
