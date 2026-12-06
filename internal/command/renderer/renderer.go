// Package renderer is the "renderer" command: list the output formats and
// show one.
package renderer

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/dihedron/galley/internal/cli"
	"github.com/dihedron/galley/pkg/render"
)

// Renderer groups the commands on renderers.
type Renderer struct {
	List List `command:"list" description:"List the output formats."`
	Show Show `command:"show" description:"Show one output format: its options and its theme."`
}

// List prints one line for each renderer.
type List struct{ cli.Holder }

// Execute implements flags.Commander.
func (c *List) Execute([]string) error {
	env, err := c.Env()
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(env.Stdout, 0, 4, 2, ' ', 0)
	for _, name := range env.Registry.Names() {
		r, _ := env.Registry.Lookup(name)
		info, err := r.Info(context.Background())
		if err != nil {
			return fmt.Errorf("renderer %s: %w", name, err)
		}
		theme := ""
		if s, ok := r.(render.Themer); ok {
			theme = "theme " + s.ThemeFormat()
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", name, strings.Join(info.Extensions, ","), theme)
	}
	return tw.Flush()
}

// Show prints the description of one renderer.
type Show struct {
	cli.Holder
	Args struct {
		Name string `positional-arg-name:"NAME" required:"1" description:"The output format."`
	} `positional-args:"yes"`
}

// Execute implements flags.Commander.
func (c *Show) Execute([]string) error {
	env, err := c.Env()
	if err != nil {
		return err
	}
	r, err := env.Renderer(c.Args.Name)
	if err != nil {
		return err
	}
	info, err := r.Info(context.Background())
	if err != nil {
		return err
	}
	w := env.Stdout
	_, _ = fmt.Fprintf(w, "Name        : %s\nVersion     : %s\nExtensions  : %s\n", info.Name, info.Version, strings.Join(info.Extensions, ", "))
	if s, ok := r.(render.Themer); ok {
		_, _ = fmt.Fprintf(w, "Theme       : %s (galley theme dump -b %s)\n", s.ThemeFormat(), info.Name)
	} else {
		_, _ = fmt.Fprintf(w, "Theme       : none\n")
	}
	for _, o := range info.Options {
		_, _ = fmt.Fprintf(w, "Option      : %s (default %q): %s\n", o.Name, o.Default, o.Description)
	}
	return nil
}
