package document

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/svgreader"
	"github.com/dihedron/galley/pkg/typeset/bag"
)

// FuzzSVGNode: a drawing that parses must also render into PDF operators
// without a panic, and the render must end.
func FuzzSVGNode(f *testing.F) {
	for _, s := range []string{
		overflowingSVG, svgGroupWithGradient, svgFadingGradient,
		`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><use href="#a"/><g id="a"><use href="#a"/></g></svg>`,
		`<svg xmlns="http://www.w3.org/2000/svg" width="1e9" height="-5"><path d="M0 0 L1e308 1e308 Z"/></svg>`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		doc, err := svgreader.Parse(strings.NewReader(src))
		if err != nil {
			return
		}
		d := NewDocument(&bytes.Buffer{})
		_ = d.CreateSVGNodeFromDocument(doc, bag.MustSP("3cm"), bag.MustSP("2cm"))
	})
}
