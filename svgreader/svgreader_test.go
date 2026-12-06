package svgreader

import (
	"math"
	"strings"
	"testing"
)

func TestParsePathData(t *testing.T) {
	tests := []struct {
		name string
		d    string
		want int // expected number of commands
	}{
		{"moveto lineto", "M 10 20 L 30 40", 2},
		{"implicit lineto", "M 10 20 30 40 50 60", 3}, // M + 2x implicit L
		{"cubic", "M 0 0 C 10 20 30 40 50 60", 2},
		{"close", "M 0 0 L 10 0 L 10 10 Z", 4},
		{"relative", "m 10 20 l 5 5", 2},
		{"no spaces", "M10,20L30,40", 2},
		{"negative", "M10-20L-30 40", 2},
		{"decimal", "M.5.5L1.5 2.5", 2},
		{"hv", "M 0 0 H 10 V 20", 3},
		{"quadratic", "M 0 0 Q 10 20 30 0", 2},
		{"smooth cubic", "M 0 0 C 10 20 30 40 50 60 S 70 80 90 100", 3},
		{"arc", "M 10 80 A 25 25 0 0 1 50 50", 2},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmds, err := ParsePathData(tt.d)
			if err != nil {
				t.Fatalf("ParsePathData(%q) error: %v", tt.d, err)
			}
			if len(cmds) != tt.want {
				t.Errorf("ParsePathData(%q) got %d commands, want %d", tt.d, len(cmds), tt.want)
				for i, c := range cmds {
					t.Logf("  [%d] %c %v", i, c.Cmd, c.Args)
				}
			}
		})
	}
}

func TestParsePathDataArcFlags(t *testing.T) {
	// Arc flags can be packed without separators: "0 0 1" or "001"
	cmds, err := ParsePathData("M 10 80 A 25 25 0 0 1 50 50")
	if err != nil {
		t.Fatal(err)
	}
	if len(cmds) != 2 {
		t.Fatalf("got %d cmds, want 2", len(cmds))
	}
	arc := cmds[1]
	if arc.Cmd != 'A' {
		t.Fatalf("got cmd %c, want A", arc.Cmd)
	}
	// flags at index 3 and 4
	if arc.Args[3] != 0 || arc.Args[4] != 1 {
		t.Errorf("arc flags: got %v %v, want 0 1", arc.Args[3], arc.Args[4])
	}
}

func TestResolveToAbsolute(t *testing.T) {
	cmds, _ := ParsePathData("m 10 20 l 5 5 l 10 0")
	abs := ResolveToAbsolute(cmds)

	// m 10 20 → M 10 20
	// l 5 5  → L 15 25
	// l 10 0 → L 25 25
	if abs[1].Args[0] != 15 || abs[1].Args[1] != 25 {
		t.Errorf("first l: got (%v,%v), want (15,25)", abs[1].Args[0], abs[1].Args[1])
	}
	if abs[2].Args[0] != 25 || abs[2].Args[1] != 25 {
		t.Errorf("second l: got (%v,%v), want (25,25)", abs[2].Args[0], abs[2].Args[1])
	}
}

func TestParseColor(t *testing.T) {
	tests := []struct {
		input   string
		r, g, b float64
		none    bool
	}{
		{"none", 0, 0, 0, true},
		{"#ff0000", 1, 0, 0, false},
		{"#f00", 1, 0, 0, false},
		{"red", 1, 0, 0, false},
		{"rgb(0, 128, 255)", 0, 128.0 / 255, 1, false},
		{"rgb(50%, 0%, 100%)", 0.5, 0, 1, false},
		{"black", 0, 0, 0, false},
		{"white", 1, 1, 1, false},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			c, err := ParseColor(tt.input)
			if err != nil {
				t.Fatalf("ParseColor(%q) error: %v", tt.input, err)
			}
			if c.IsNone != tt.none {
				t.Errorf("IsNone: got %v, want %v", c.IsNone, tt.none)
			}
			if !tt.none {
				if !closeEnough(c.R, tt.r) || !closeEnough(c.G, tt.g) || !closeEnough(c.B, tt.b) {
					t.Errorf("got (%v,%v,%v), want (%v,%v,%v)", c.R, c.G, c.B, tt.r, tt.g, tt.b)
				}
			}
		})
	}
}

func TestParseTransform(t *testing.T) {
	m := ParseTransform("translate(10, 20)")
	if m[4] != 10 || m[5] != 20 {
		t.Errorf("translate: got e=%v f=%v, want 10 20", m[4], m[5])
	}

	m = ParseTransform("scale(2)")
	if m[0] != 2 || m[3] != 2 {
		t.Errorf("scale: got a=%v d=%v, want 2 2", m[0], m[3])
	}

	m = ParseTransform("scale(2, 3)")
	if m[0] != 2 || m[3] != 3 {
		t.Errorf("scale: got a=%v d=%v, want 2 3", m[0], m[3])
	}
}

func TestParseSVG(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" width="100" height="100" viewBox="0 0 100 100">
		<g fill="red" transform="translate(10,10)">
			<path d="M 0 0 L 50 50" stroke="blue" stroke-width="2"/>
			<rect x="10" y="10" width="30" height="20" fill="green"/>
		</g>
		<circle cx="50" cy="50" r="25" fill="none" stroke="black"/>
	</svg>`

	doc, err := Parse(strings.NewReader(svg))
	if err != nil {
		t.Fatal(err)
	}

	// 100 user units are 100 pixels, 75 points.
	if doc.Width != 75 || doc.Height != 75 {
		t.Errorf("dimensions: got %vx%v, want 75x75", doc.Width, doc.Height)
	}

	if len(doc.Elements) != 2 {
		t.Fatalf("got %d elements, want 2 (g + circle)", len(doc.Elements))
	}

	g, ok := doc.Elements[0].(Group)
	if !ok {
		t.Fatal("first element is not a Group")
	}
	if g.Style.Fill != "red" {
		t.Errorf("group fill: got %q, want red", g.Style.Fill)
	}
	if len(g.Children) != 2 {
		t.Errorf("group children: got %d, want 2", len(g.Children))
	}

	_, ok = doc.Elements[1].(Circle)
	if !ok {
		t.Fatal("second element is not a Circle")
	}
}

func TestRenderPDF(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
		<path d="M 10 10 L 90 10 L 90 90 Z" fill="red" stroke="blue" stroke-width="2"/>
	</svg>`

	doc, err := Parse(strings.NewReader(svg))
	if err != nil {
		t.Fatal(err)
	}

	pdf := doc.RenderPDF(RenderOptions{Width: 100, Height: 100})

	// Should contain basic PDF operators
	if !strings.Contains(pdf, "q") {
		t.Error("missing q (save state)")
	}
	if !strings.Contains(pdf, "Q") {
		t.Error("missing Q (restore state)")
	}
	if !strings.Contains(pdf, "m") {
		t.Error("missing m (moveto)")
	}
	if !strings.Contains(pdf, "l") {
		t.Error("missing l (lineto)")
	}
	if !strings.Contains(pdf, "h") {
		t.Error("missing h (closepath)")
	}
	if !strings.Contains(pdf, "B") {
		t.Error("missing B (fill+stroke)")
	}

	t.Logf("PDF content stream:\n%s", pdf)
}

// TestRenderPDFMatrixPrecision checks that a large viewBox drawn small keeps
// its size: at 4 decimals the 3000 unit wide drawing ends 0.14pt short.
func TestRenderPDFMatrixPrecision(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 3000 2000">
		<rect width="3000" height="2000" fill="red"/>
	</svg>`
	doc, err := Parse(strings.NewReader(svg))
	if err != nil {
		t.Fatal(err)
	}
	pdf := doc.RenderPDF(RenderOptions{Width: 85.03937, Height: 56.692913})
	want := "0.028346 0 0 -0.028346 0 0 cm"
	if !strings.Contains(pdf, want) {
		t.Errorf("missing %q in\n%s", want, pdf)
	}

	if got, want := (Matrix{1, 0, 0, 1, 0.5, 2}).PDFOperator(), "1 0 0 1 0.5 2 cm"; got != want {
		t.Errorf("PDFOperator() = %q, want %q", got, want)
	}
}

func closeEnough(a, b float64) bool {
	if a == b {
		return true
	}
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff < 0.002
}

// TestTextInheritsFontFromGroup checks that a <text> without font attributes
// of its own takes them from the enclosing <g> or <svg>, and that its own
// attributes still win.
func TestTextInheritsFontFromGroup(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100" font-family="serif">
		<g font-family="sans" font-size="11" text-anchor="middle">
			<text x="1" y="2">inherited</text>
			<text x="1" y="2" font-size="20" style="font-weight: bold">own</text>
		</g>
		<text x="1" y="2">root</text>
	</svg>`
	doc, err := Parse(strings.NewReader(svg))
	if err != nil {
		t.Fatal(err)
	}
	g, ok := doc.Elements[0].(Group)
	if !ok || len(g.Children) != 2 {
		t.Fatalf("want a group with two children, got %#v", doc.Elements[0])
	}
	inherited := g.Children[0].(Text)
	if inherited.FontFamily != "sans" || inherited.FontSize != 11 || inherited.TextAnchor != "middle" {
		t.Errorf("inherited text: got family %q size %v anchor %q", inherited.FontFamily, inherited.FontSize, inherited.TextAnchor)
	}
	own := g.Children[1].(Text)
	if own.FontFamily != "sans" || own.FontSize != 20 || own.FontWeight != "bold" {
		t.Errorf("own text: got family %q size %v weight %q", own.FontFamily, own.FontSize, own.FontWeight)
	}
	root := doc.Elements[1].(Text)
	if root.FontFamily != "serif" || root.FontSize != 12 {
		t.Errorf("root text: got family %q size %v, want serif 12", root.FontFamily, root.FontSize)
	}
}

// TestDocumentSize: a side that is not given follows from the other one and
// the aspect ratio of the viewBox. A percentage refers to the container, so it
// tells nothing about the image and counts as not given.
func TestDocumentSize(t *testing.T) {
	tests := []struct {
		name          string
		attributes    string
		width, height float64
	}{
		// A length without a unit is in pixels, 0.75pt.
		{"both", `width="30" height="20" viewBox="0 0 100 50"`, 22.5, 15},
		{"width", `width="100pt" viewBox="0 0 200 50"`, 100, 25},
		{"height", `height="100" viewBox="0 0 200 50"`, 300, 75},
		{"viewBox only", `viewBox="10 10 200 50"`, 150, 37.5},
		{"percent width", `width="100%" viewBox="0 0 200 50"`, 150, 37.5},
		{"percent both", `width="100%" height="100%" viewBox="0 0 200 50"`, 150, 37.5},
		{"percent width with height", `width="100%" height="25" viewBox="0 0 200 50"`, 75, 18.75},
		{"no viewBox", `width="30" height="20"`, 22.5, 15},
		{"width without viewBox", `width="30"`, 22.5, 0},
		{"nothing", ``, 0, 0},
		{"inch", `width="1in" viewBox="0 0 200 50"`, 72, 18},
		{"centimeter", `width="2.54cm" height="72pt"`, 72, 72},
		{"millimeter", `width="25.4mm" viewBox="0 0 100 50"`, 72, 36},
		{"pica", `width="2pc" height="1pc"`, 24, 12},
		{"quarter millimeter, any case", `width="101.6Q" height="1IN"`, 72, 72},
		{"px is a CSS pixel", `width="96px" height="48px"`, 72, 36},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Parse(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" ` + tc.attributes + `></svg>`))
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(doc.Width-tc.width) > 1e-9 || math.Abs(doc.Height-tc.height) > 1e-9 {
				t.Errorf("size = %g x %g, want %g x %g", doc.Width, doc.Height, tc.width, tc.height)
			}
		})
	}
}
