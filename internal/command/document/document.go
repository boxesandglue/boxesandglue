// Package document is the "document" command: convert documents to an output
// format and print their syntax tree.
package document

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dihedron/galley/internal/cli"
	"github.com/dihedron/galley/internal/preprocessor"
	"github.com/dihedron/galley/pkg/asciidoc/asg"
	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/asciidoc/parser"
	"github.com/dihedron/galley/pkg/asciidoc/resolve"
	"github.com/dihedron/galley/pkg/render"
)

// maxInput is the largest document or theme read.
const maxInput = 64 << 20

// Document groups the commands on documents. There is no option to load Ruby
// code, such as -r (conformance: R-11).
type Document struct {
	Convert Convert `command:"convert" description:"Convert documents to an output format."`
	Parse   Parse   `command:"parse" description:"Print the syntax tree of a document."`
}

// Convert converts documents.
type Convert struct {
	cli.Holder
	Backend    string   `short:"b" long:"backend" default:"text" description:"The output format (galley renderer list)."`
	Output     string   `short:"o" long:"out-file" description:"The output file; - is standard output."`
	Dir        string   `short:"D" long:"destination-dir" description:"The directory of the output files; created if missing."`
	Attributes []string `short:"a" long:"attribute" description:"A document attribute: name, name=value or name! to unset; repeatable."`
	Safe       string   `short:"S" long:"safe-mode" default:"safe" description:"The safe mode: unsafe, safe, server or secure."`
	Theme      string   `long:"theme" description:"The theme file (galley theme dump)."`
	Args       struct {
		Files []string `positional-arg-name:"FILE" description:"The documents; - is standard input."`
	} `positional-args:"yes"`
}

// Parse prints the syntax tree.
type Parse struct {
	cli.Holder
	Format     string   `long:"format" default:"ast" description:"The tree format: ast or asg."`
	Attributes []string `short:"a" long:"attribute" description:"A document attribute: name, name=value or name! to unset; repeatable."`
	Safe       string   `short:"S" long:"safe-mode" default:"safe" description:"The safe mode: unsafe, safe, server or secure."`
	Args       struct {
		File string `positional-arg-name:"FILE" required:"1" description:"The document; - is standard input."`
	} `positional-args:"yes"`
}

func safeMode(s string) (preprocessor.Mode, error) {
	switch s {
	case "unsafe":
		return preprocessor.Unsafe, nil
	case "safe", "":
		return preprocessor.Safe, nil
	case "server":
		return preprocessor.Server, nil
	case "secure":
		return preprocessor.Secure, nil
	}
	return 0, fmt.Errorf("unknown safe mode %q: use unsafe, safe, server or secure", s)
}

func attributes(list []string) (map[string]string, error) {
	m := map[string]string{}
	for _, a := range list {
		name, value, _ := strings.Cut(a, "=")
		if p, ok := strings.CutPrefix(name, "!"); ok {
			name, value = p+"!", ""
		}
		if strings.TrimSuffix(name, "!") == "" {
			return nil, fmt.Errorf("attribute %q has no name", a)
		}
		m[name] = value
	}
	return m, nil
}

// load reads and parses one document, and prints the diagnostics.
func load(ctx context.Context, env *cli.Env, file string, attrs map[string]string, mode preprocessor.Mode) (*ast.Document, error) {
	var src []byte
	var err error
	name, dir := "<stdin>", ""
	if file == "-" {
		src, err = readAll(env.Stdin)
	} else {
		name, dir = filepath.Base(file), filepath.Dir(file)
		var f *os.File
		if f, err = os.Open(file); err == nil {
			src, err = readAll(f)
			_ = f.Close()
		}
	}
	if err != nil {
		return nil, err
	}
	o := parser.Options{Mode: mode, Attributes: attrs}
	if dir != "" {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return nil, err
		}
		defer func() { _ = root.Close() }()
		o.Root = root
	}
	doc, diags := parser.Parse(ctx, name, src, o)
	for _, d := range diags {
		_, _ = fmt.Fprintln(env.Stderr, d)
	}
	for _, d := range resolve.Document(doc) {
		_, _ = fmt.Fprintln(env.Stderr, d)
	}
	return doc, nil
}

func readAll(r io.Reader) ([]byte, error) {
	if r == nil {
		return nil, errors.New("no input")
	}
	b, err := io.ReadAll(io.LimitReader(r, maxInput+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxInput {
		return nil, fmt.Errorf("the input is larger than %d bytes", maxInput)
	}
	return b, nil
}

// Execute implements flags.Commander.
func (c *Parse) Execute([]string) error {
	env, err := c.Env()
	if err != nil {
		return err
	}
	if c.Format != "ast" && c.Format != "asg" {
		return fmt.Errorf("the tree format %q is not available: ast or asg", c.Format)
	}
	mode, err := safeMode(c.Safe)
	if err != nil {
		return err
	}
	attrs, err := attributes(c.Attributes)
	if err != nil {
		return err
	}
	doc, err := load(context.Background(), env, c.Args.File, attrs, mode)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(env.Stdout)
	enc.SetIndent("", "  ")
	if c.Format == "asg" {
		node, notes := asg.Document(doc)
		for _, n := range notes {
			_, _ = fmt.Fprintln(env.Stderr, n)
		}
		return enc.Encode(node)
	}
	return enc.Encode(doc)
}

// Execute implements flags.Commander.
func (c *Convert) Execute([]string) error {
	env, err := c.Env()
	if err != nil {
		return err
	}
	switch {
	case len(c.Args.Files) == 0:
		return errors.New("no input files given")
	case c.Output != "" && c.Dir != "":
		return errors.New("use -o or -D, not both")
	case c.Output != "" && len(c.Args.Files) > 1:
		return errors.New("-o takes one input: use -D for several")
	}
	r, err := env.Renderer(c.Backend)
	if err != nil {
		return err
	}
	mode, err := safeMode(c.Safe)
	if err != nil {
		return err
	}
	attrs, err := attributes(c.Attributes)
	if err != nil {
		return err
	}
	var theme []byte
	if c.Theme != "" {
		f, err := os.Open(c.Theme)
		if err != nil {
			return err
		}
		theme, err = readAll(f)
		_ = f.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", c.Theme, err)
		}
	}
	failed := 0
	var last error
	for _, file := range c.Args.Files {
		if err := c.one(env, r, file, attrs, mode, theme); err != nil {
			failed++
			last = fmt.Errorf("%s: %w", file, err)
			if len(c.Args.Files) > 1 {
				_, _ = fmt.Fprintf(env.Stderr, "galley: %v\n", last)
			}
		}
	}
	switch {
	case failed == 0:
		return nil
	case len(c.Args.Files) == 1:
		return last
	}
	return fmt.Errorf("%d of %d documents failed", failed, len(c.Args.Files))
}

// one converts one document.
func (c *Convert) one(env *cli.Env, r render.Renderer, file string, attrs map[string]string, mode preprocessor.Mode, theme []byte) error {
	ctx := context.Background()
	info, err := r.Info(ctx)
	if err != nil {
		return err
	}
	doc, err := load(ctx, env, file, attrs, mode)
	if err != nil {
		return err
	}
	// where the output goes: a directory, the name in it, and whether to copy it to standard output
	var dest, name string
	toStdout := false
	switch {
	case c.Output == "-" || (c.Output == "" && c.Dir == "" && file == "-"):
		toStdout = true
	case c.Output != "":
		dest, name = filepath.Dir(c.Output), filepath.Base(c.Output)
	default:
		dest = c.Dir
		if dest == "" {
			dest = filepath.Dir(file)
		}
		stem := strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
		ext := ""
		if len(info.Extensions) > 0 {
			ext = info.Extensions[0]
		}
		name = stem + ext
	}
	if toStdout {
		if dest, err = os.MkdirTemp("", "galley-"); err != nil {
			return err
		}
		defer func() { _ = os.RemoveAll(dest) }()
		name = "stdout"
	} else if c.Dir != "" {
		if err := os.MkdirAll(dest, 0o750); err != nil {
			return err
		}
	}
	host, err := render.NewDirHost(dest, "")
	if err != nil {
		return err
	}
	defer func() { _ = host.Close() }()
	req := render.Request{Document: doc, Options: map[string]string{"output": name}, Theme: theme}
	err = render.Run(ctx, r, req, host)
	for _, d := range host.Diagnostics() {
		_, _ = fmt.Fprintf(env.Stderr, "%s: %v: %s: %s\n", d.Span.Start, d.Severity, d.Code, d.Message)
	}
	if err != nil {
		return err
	}
	if toStdout {
		b, err := os.ReadFile(filepath.Join(dest, name))
		if err != nil {
			return err
		}
		_, err = env.Stdout.Write(b)
		return err
	}
	return nil
}
