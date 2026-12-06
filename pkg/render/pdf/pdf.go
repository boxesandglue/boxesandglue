// Package pdf is the PDF renderer (specification .specs/galley-pdf.md): it
// typesets a document with the galley library and writes a PDF, with no
// program outside the binary.
package pdf

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"time"

	"github.com/dihedron/galley/pkg/render"
)

const defaultOutput = "document.pdf"

type renderer struct{}

// New returns the PDF renderer.
func New() render.Themer { return renderer{} }

// Info implements render.Renderer.
func (renderer) Info(context.Context) (render.Info, error) {
	return render.Info{
		Name:       "pdf",
		Version:    "1",
		Extensions: []string{".pdf"},
		Options: []render.OptionInfo{
			{Name: "output", Description: "name of the output file", Default: defaultOutput},
			{Name: "page-size", Description: "A3, A4, A5, Letter, Legal or a size like 210mm x 297mm; replaces the theme's", Default: ""},
			{Name: "creation-date", Description: "the creation date (RFC 3339); fix it for output that is the same every time", Default: "now"},
			{Name: "compress", Description: "compress the streams of the file (true or false)", Default: "true"},
		},
	}, nil
}

// ThemeFormat implements render.Themer.
func (renderer) ThemeFormat() string { return ".yaml" }

// DefaultTheme implements render.Themer.
func (renderer) DefaultTheme(context.Context) ([]byte, error) {
	return append([]byte(nil), defaultTheme...), nil
}

var yamlLine = regexp.MustCompile(`line (\d+)(?:, column (\d+))?`)

// CheckTheme implements render.Themer.
func (renderer) CheckTheme(_ context.Context, theme []byte) ([]render.Diagnostic, error) {
	if _, err := load(theme); err != nil {
		d := render.Diagnostic{Severity: render.SeverityError, Code: "theme.invalid", Message: err.Error()}
		if m := yamlLine.FindStringSubmatch(err.Error()); m != nil {
			d.Span.Start.Line, _ = strconv.Atoi(m[1])
			d.Span.Start.Col, _ = strconv.Atoi(m[2])
		}
		return []render.Diagnostic{d}, nil
	}
	return nil, nil
}

// Render implements render.Renderer.
func (renderer) Render(ctx context.Context, req render.Request, host render.Host) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("pdf: internal error: %v", r)
		}
	}()
	if req.Document == nil {
		return errors.New("pdf: the request has no document")
	}
	th, err := load(req.Theme)
	if err != nil {
		return fmt.Errorf("pdf: the theme is not valid: %w", err)
	}
	o, err := readOptions(req.Options)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	if err := typeset(ctx, req.Document, th, o, host, &buf); err != nil {
		return err
	}
	name := req.Options["output"]
	if name == "" {
		name = defaultOutput
	}
	w, err := host.Create(ctx, name)
	if err != nil {
		return err
	}
	if _, err := w.Write(buf.Bytes()); err != nil {
		_ = w.Close()
		return err
	}
	return w.Close()
}

// options are the renderer options after reading.
type options struct {
	pageSize string
	created  time.Time
	compress bool
	// fixed: the date was given (option or SOURCE_DATE_EPOCH), so the output is
	// reproducible and the document IDs are fixed too.
	fixed bool
}

func readOptions(m map[string]string) (options, error) {
	o := options{pageSize: m["page-size"], created: time.Now().UTC().Truncate(time.Second), compress: true}
	if v := os.Getenv("SOURCE_DATE_EPOCH"); v != "" {
		if secs, err := strconv.ParseInt(v, 10, 64); err == nil {
			o.created, o.fixed = time.Unix(secs, 0).UTC(), true
		}
	}
	if v := m["creation-date"]; v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return o, fmt.Errorf("pdf: the option creation-date is %q: write a date like 2026-12-07T10:00:00Z", v)
		}
		o.created, o.fixed = t, true
	}
	if v := m["compress"]; v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return o, fmt.Errorf("pdf: the option compress is %q: use true or false", v)
		}
		o.compress = b
	}
	return o, nil
}
