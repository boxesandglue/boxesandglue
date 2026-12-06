// Package clitest gives the tests of the commands a registry of fake
// renderers and an environment that captures the output.
package clitest

import (
	"bytes"
	"context"
	"errors"
	"strings"

	"github.com/dihedron/galley/internal/cli"
	"github.com/dihedron/galley/pkg/render"
)

// Plain is a renderer with no style.
type Plain struct{}

func (Plain) Info(context.Context) (render.Info, error) {
	return render.Info{Name: "plain", Version: "1", Extensions: []string{".pln"}}, nil
}
func (Plain) Render(context.Context, render.Request, render.Host) error { return nil }

// Styled is a renderer with a style: a file of lines "key: value", of which
// "color" is the only key it knows; any other key is an error at its line.
type Styled struct{}

func (Styled) Info(context.Context) (render.Info, error) {
	return render.Info{
		Name: "styled", Version: "2", Extensions: []string{".sty"},
		Options: []render.OptionInfo{{Name: "output", Description: "output file", Default: "out.sty"}},
	}, nil
}
func (Styled) Render(context.Context, render.Request, render.Host) error { return nil }
func (Styled) StyleFormat() string                                       { return ".yaml" }
func (Styled) DefaultStyle(context.Context) ([]byte, error) {
	return []byte("# the default style of the styled renderer\ncolor: black\n"), nil
}
func (Styled) CheckStyle(_ context.Context, b []byte) ([]render.Diagnostic, error) {
	if bytes.Contains(b, []byte{0}) {
		return nil, errors.New("not a text file")
	}
	var out []render.Diagnostic
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if key, _, _ := strings.Cut(line, ":"); key != "color" {
			d := render.Diagnostic{Severity: render.SeverityError, Code: "style.key", Message: "unknown key " + key}
			d.Span.Start.Line, d.Span.Start.Col = i+1, 1
			out = append(out, d)
		}
	}
	return out, nil
}

// New returns an environment with the fake renderers registered, and the
// buffers that hold what the command wrote.
func New() (env *cli.Env, stdout, stderr *bytes.Buffer) {
	reg := render.NewRegistry()
	for _, r := range []render.Renderer{Plain{}, Styled{}} {
		if err := reg.Register(r); err != nil {
			panic(err)
		}
	}
	stdout, stderr = &bytes.Buffer{}, &bytes.Buffer{}
	return &cli.Env{Registry: reg, Stdout: stdout, Stderr: stderr}, stdout, stderr
}
