package svgreader

import (
	"math"
	"strings"
	"testing"
)

// A user unit is a CSS pixel, so lengths inside the drawing convert with the
// factors of CSS, and a percentage refers to the viewBox (issue #6).
func TestLengthsInsideTheDrawing(t *testing.T) {
	const mm = 96 / 25.4
	tests := []struct {
		name  string
		shape string
		get   func(Element) float64
		want  float64
	}{
		// The example of the issue: 10mm in a viewBox 40 user units wide
		// are about 37.8 of them, nearly the whole width.
		{"mm", `<rect width="10mm" height="5mm"/>`, func(e Element) float64 { return e.(Rect).Width }, 10 * mm},
		{"cm", `<rect width="1cm"/>`, func(e Element) float64 { return e.(Rect).Width }, 10 * mm},
		{"in", `<rect width="1in"/>`, func(e Element) float64 { return e.(Rect).Width }, 96},
		{"pt", `<rect width="72pt"/>`, func(e Element) float64 { return e.(Rect).Width }, 96},
		{"pc", `<rect width="1pc"/>`, func(e Element) float64 { return e.(Rect).Width }, 16},
		{"Q", `<rect width="4Q"/>`, func(e Element) float64 { return e.(Rect).Width }, mm},
		{"px", `<rect width="10px"/>`, func(e Element) float64 { return e.(Rect).Width }, 10},
		{"upper case unit", `<rect width="10MM"/>`, func(e Element) float64 { return e.(Rect).Width }, 10 * mm},
		{"no unit", `<rect width="10"/>`, func(e Element) float64 { return e.(Rect).Width }, 10},
		{"exponent is no unit", `<rect width="1e1"/>`, func(e Element) float64 { return e.(Rect).Width }, 10},
		{"percent of the width", `<rect width="50%"/>`, func(e Element) float64 { return e.(Rect).Width }, 20},
		{"percent of the height", `<rect height="50%"/>`, func(e Element) float64 { return e.(Rect).Height }, 10},
		{"x as percent", `<rect x="25%"/>`, func(e Element) float64 { return e.(Rect).X }, 10},
		{"cy as percent", `<circle cy="25%"/>`, func(e Element) float64 { return e.(Circle).Cy }, 5},
		{"r as percent of the diagonal", `<circle r="50%"/>`, func(e Element) float64 { return e.(Circle).R }, math.Sqrt((40*40+20*20)/2.0) / 2},
		{"line in mm", `<line x2="1mm"/>`, func(e Element) float64 { return e.(Line).X2 }, mm},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Parse(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20" viewBox="0 0 40 20">` + tc.shape + `</svg>`))
			if err != nil {
				t.Fatal(err)
			}
			if got := tc.get(doc.Elements[0]); math.Abs(got-tc.want) > 1e-9 {
				t.Errorf("got %g, want %g", got, tc.want)
			}
		})
	}
}

// stroke-width takes a unit like any other length; it used to be dropped.
func TestStrokeWidthWithUnit(t *testing.T) {
	doc, err := Parse(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" width="40pt" height="20pt" viewBox="0 0 40 20"><line x2="10" stroke="black" stroke-width="1mm"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if stream := doc.RenderPDF(RenderOptions{}); !strings.Contains(stream, "3.7795 w") {
		t.Errorf("no stroke width of 1mm (3.7795 user units) in\n%s", stream)
	}
}

// Without a viewBox a user unit is a pixel on the page too.
func TestNoViewBoxDrawsInPixels(t *testing.T) {
	doc, err := Parse(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"><rect width="40" height="20"/></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if doc.Width != 30 || doc.Height != 15 {
		t.Errorf("size %g x %g, want 30 x 15", doc.Width, doc.Height)
	}
	if doc.ViewBox.Width != 40 || doc.ViewBox.Height != 20 {
		t.Errorf("derived viewBox %v, want 40 x 20 user units", doc.ViewBox)
	}
}
