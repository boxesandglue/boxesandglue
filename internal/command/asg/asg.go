// Package asg is the "asg" command: the adapter of the AsciiDoc TCK.
package asg

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/dihedron/galley/internal/cli"
	"github.com/dihedron/galley/internal/preprocessor"
	"github.com/dihedron/galley/pkg/asciidoc/asg"
	"github.com/dihedron/galley/pkg/asciidoc/inline"
	"github.com/dihedron/galley/pkg/asciidoc/parser"
	"github.com/dihedron/galley/pkg/asciidoc/resolve"
)

// maxInput is the largest envelope read.
const maxInput = 64 << 20

// ASG groups the commands on the Abstract Semantic Graph.
type ASG struct {
	Adapt Adapt `command:"adapt" description:"TCK adapter: read a test envelope on standard input, write the ASG."`
}

// Adapt is the adapter of the AsciiDoc TCK.
type Adapt struct{ cli.Holder }

// envelope is the input of the TCK adapter.
type envelope struct {
	Type     string `json:"type"`
	Path     string `json:"path"`
	Contents string `json:"contents"`
	Options  struct {
		Attributes map[string]any `json:"attributes"`
	} `json:"options"`
}

// Execute implements flags.Commander.
func (c *Adapt) Execute([]string) error {
	env, err := c.Env()
	if err != nil {
		return err
	}
	raw, err := io.ReadAll(io.LimitReader(env.Stdin, maxInput+1))
	if err != nil {
		return err
	}
	if len(raw) > maxInput {
		return fmt.Errorf("the input is larger than %d bytes", maxInput)
	}
	var in envelope
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the envelope is not valid: %w", err)
	}
	attrs := map[string]string{}
	for k, v := range in.Options.Attributes {
		switch v := v.(type) {
		case string:
			attrs[k] = v
		case bool:
			if !v {
				attrs[k+"!"] = ""
			} else {
				attrs[k] = ""
			}
		case nil:
			attrs[k+"!"] = ""
		default:
			attrs[k] = fmt.Sprint(v)
		}
	}
	var out any
	switch in.Type {
	case "block":
		doc, diags := parser.Parse(context.Background(), in.Path, []byte(in.Contents), parser.Options{Mode: preprocessor.Secure, Attributes: attrs})
		for _, d := range diags {
			_, _ = fmt.Fprintln(env.Stderr, d)
		}
		for _, d := range resolve.Document(doc) {
			_, _ = fmt.Fprintln(env.Stderr, d)
		}
		node, notes := asg.Document(doc)
		for _, n := range notes {
			_, _ = fmt.Fprintln(env.Stderr, n)
		}
		out = node
	case "inline":
		at := attrMap(attrs)
		nodes, diags := inline.New(at, inline.Options{}).Parse(in.Contents, nil)
		for _, d := range diags {
			_, _ = fmt.Fprintln(env.Stderr, d)
		}
		res, notes := asg.Inlines(nodes)
		for _, n := range notes {
			_, _ = fmt.Fprintln(env.Stderr, n)
		}
		out = res
	default:
		return errors.New(`the envelope type must be "block" or "inline"`)
	}
	return json.NewEncoder(env.Stdout).Encode(out)
}

type attrMap map[string]string

func (a attrMap) Get(n string) (string, bool) { v, ok := a[n]; return v, ok }
