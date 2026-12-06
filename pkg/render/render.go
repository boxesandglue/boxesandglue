// Package render is the contract between the parsed document and the code
// that writes it in a format: the Renderer interface, the Host a renderer does
// its input and output through, and the registry the command finds renderers
// in.
//
// The interface is process-agnostic by design (specification ADR-4): a
// Request is plain data, all I/O goes through the Host, and renderers are
// found by name. Today every renderer is built into the command; a renderer
// in another process would need only an adapter.
package render

import (
	"context"
	"io"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// Renderer writes a document in one output format.
type Renderer interface {
	// Info describes the renderer.
	Info(ctx context.Context) (Info, error)
	// Render writes the document through the host. It returns an error and
	// never panics; it stops when ctx is done.
	Render(ctx context.Context, req Request, host Host) error
}

// Info describes a renderer.
type Info struct {
	// Name is the name of the format ("html5", "pdf"), as -b takes it.
	Name string
	// Version is the version of the renderer.
	Version string
	// Extensions are the file extensions it writes, with the dot, in lower case.
	Extensions []string
	// Options are the options it understands.
	Options []OptionInfo
}

// OptionInfo describes one renderer option.
type OptionInfo struct {
	Name        string
	Description string
	Default     string
}

// Request is what a renderer is given: the document and its options. It is
// plain data: no functions, channels or shared pointers.
type Request struct {
	Document *ast.Document
	// Options are the renderer's options, by name.
	Options map[string]string
	// Theme is the theme file, in the format of the renderer's Themer; nil
	// for the renderer's default theme.
	Theme []byte
}

// Themer is implemented by a renderer whose output is themed by a file
// supplied from outside: a YAML theme, a CSS file (specification
// §6.5).
type Themer interface {
	Renderer
	// ThemeFormat is the file extension of the theme, with the dot (".yaml").
	ThemeFormat() string
	// DefaultTheme returns the facsimile of the renderer's built-in look: a
	// complete, commented, valid theme that a user copies and edits. Rendering
	// with it gives the same output as rendering with no theme.
	DefaultTheme(ctx context.Context) ([]byte, error)
	// CheckTheme compiles a theme: it parses and validates it. It returns the
	// problems found, with the position in the theme, and an error only when
	// the theme cannot be used at all.
	CheckTheme(ctx context.Context, theme []byte) ([]Diagnostic, error)
}

// Host is the only way a renderer reaches the outside (FR-14). The host
// enforces the safe mode and confines output to the destination.
type Host interface {
	// Asset opens an input the document refers to (an image, a font, a
	// file) by the reference the document gave.
	Asset(ctx context.Context, ref string) (io.ReadCloser, error)
	// Create starts an output file with a relative name. The file is not
	// visible to the world until the conversion succeeds.
	Create(ctx context.Context, name string) (io.WriteCloser, error)
	// Report records a diagnostic.
	Report(d Diagnostic)
}

// Severity is how serious a diagnostic is.
type Severity int

// The severities, in increasing order.
const (
	SeverityInfo Severity = iota
	SeverityWarning
	SeverityError
)

func (s Severity) String() string {
	switch s {
	case SeverityWarning:
		return "warning"
	case SeverityError:
		return "error"
	}
	return "info"
}

// Diagnostic is a message about the document or the conversion (FR-9).
type Diagnostic struct {
	Severity Severity
	Code     string
	Message  string
	Span     ast.Span
}
