package svgreader

import (
	"errors"
	"io"
	"strings"
	"testing"
)

const svgOpen = `<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10">`

func nested(open, close string, n int) string {
	return svgOpen + strings.Repeat(open, n) + `<rect width="5" height="5"/>` + strings.Repeat(close, n) + `</svg>`
}

// A hostile document must give an error, not a stack overflow, which Go
// cannot recover from.
func TestDeepNestingIsRefused(t *testing.T) {
	cases := map[string]string{
		"groups":        nested("<g>", "</g>", 300000),
		"tspans":        svgOpen + `<text>` + strings.Repeat("<tspan>", 300000) + "x" + strings.Repeat("</tspan>", 300000) + `</text></svg>`,
		"just too deep": nested("<g>", "</g>", MaxDepth+1),
	}
	for name, src := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := Parse(strings.NewReader(src))
			if !errors.Is(err, ErrLimit) {
				t.Fatalf("got %v, want an error wrapping ErrLimit", err)
			}
		})
	}
}

func TestNestingWithinTheLimitStillRenders(t *testing.T) {
	doc, err := Parse(strings.NewReader(nested("<g>", "</g>", MaxDepth-1)))
	if err != nil {
		t.Fatal(err)
	}
	if out := doc.RenderPDF(RenderOptions{Width: 10, Height: 10}); out == "" {
		t.Fatal("nothing rendered")
	}
}

func TestStyleElementsNestedDeeplyDoNotCrash(t *testing.T) {
	src := svgOpen + strings.Repeat("<style>", 300000) + "rect{fill:red}" + strings.Repeat("</style>", 300000) + `<rect width="5" height="5"/></svg>`
	// either outcome is fine; the point is that the process survives
	_, _ = Parse(strings.NewReader(src))
}

func TestTooManyElementsAreRefused(t *testing.T) {
	src := svgOpen + strings.Repeat(`<rect width="1" height="1"/>`, MaxElements+1) + `</svg>`
	if _, err := Parse(strings.NewReader(src)); !errors.Is(err, ErrLimit) {
		t.Fatalf("got %v, want an error wrapping ErrLimit", err)
	}
}

type endless struct{ read int }

func (e *endless) Read(p []byte) (int, error) {
	e.read += len(p)
	for i := range p {
		p[i] = ' '
	}
	return len(p), nil
}

func TestHugeInputIsRefusedWithoutReadingItAll(t *testing.T) {
	e := &endless{}
	if _, err := Parse(io.MultiReader(strings.NewReader(svgOpen), e)); !errors.Is(err, ErrLimit) {
		t.Fatalf("got %v, want an error wrapping ErrLimit", err)
	}
	if e.read > 2*MaxInputBytes {
		t.Fatalf("read %d bytes before giving up", e.read)
	}
}

func FuzzParse(f *testing.F) {
	f.Add(nested("<g>", "</g>", 3))
	f.Add(svgOpen + `<path d="M0 0 L10 10 Z" fill="#c00" stroke="url(#a)"/></svg>`)
	f.Add(svgOpen + `<style>rect{fill:red}</style><text x="1">a<tspan>b</tspan></text></svg>`)
	f.Add(svgOpen + `<defs><linearGradient id="a"><stop offset="0" stop-color="red"/></linearGradient></defs></svg>`)
	f.Fuzz(func(t *testing.T, src string) {
		doc, err := Parse(strings.NewReader(src))
		if err != nil {
			return
		}
		doc.RenderPDF(RenderOptions{Width: 10, Height: 10})
	})
}
