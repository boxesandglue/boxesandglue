package svgreader

import (
	"strings"
	"testing"
)

// currentColor stands for the color property, which the host can set for the
// whole drawing (issue #7).
func TestCurrentColor(t *testing.T) {
	cyan := &HostColor{Fill: "1 0 0 0 k", Stroke: "1 0 0 0 K", Alpha: 1}
	resolve := func(value string) (HostColor, bool) {
		if value == "ink" {
			return HostColor{Fill: "0 0 0 1 k", Stroke: "0 0 0 1 K", Alpha: 1}, true
		}
		return HostColor{}, false
	}
	tests := []struct {
		name    string
		current *HostColor
		svg     string // attributes of the svg element
		content string
		want    []string
		not     []string
	}{
		{"black without a host", nil, ``, `<rect width="1" height="1" fill="currentColor"/>`, []string{"0 0 0 rg"}, []string{" k"}},
		{"fill from the host", cyan, ``, `<rect width="1" height="1" fill="currentColor"/>`, []string{"1 0 0 0 k"}, []string{" rg"}},
		{"stroke from the host", cyan, ``, `<rect width="1" height="1" fill="none" stroke="currentColor"/>`, []string{"1 0 0 0 K"}, []string{"RG"}},
		{"any case", cyan, ``, `<rect width="1" height="1" fill="CurrentColor"/>`, []string{"1 0 0 0 k"}, nil},
		{"color on the svg wins over the host", cyan, ` color="red"`, `<rect width="1" height="1" fill="currentColor"/>`, []string{"1 0 0 rg"}, []string{" k"}},
		{"color in the style attribute", nil, ``, `<rect width="1" height="1" style="color: #00f; fill: currentColor"/>`, []string{"0 0 1 rg"}, nil},
		{"color of the host document", nil, ` color="ink"`, `<rect width="1" height="1" fill="currentColor"/>`, []string{"0 0 0 1 k"}, nil},
		{"the keyword is inherited", nil, ``, `<g fill="currentColor"><rect width="1" height="1" color="#00f"/></g>`, []string{"0 0 1 rg"}, nil},
		{"the color is inherited", nil, ` color="#0f0"`, `<g><rect width="1" height="1" fill="currentColor"/></g>`, []string{"0 1 0 rg"}, nil},
		{"a fill ends the keyword", cyan, ``, `<g fill="currentColor"><rect width="1" height="1" fill="#f00" color="#00f"/></g>`, []string{"1 0 0 rg"}, []string{"0 0 1 rg"}},
		{"color alone paints nothing new", nil, ``, `<rect width="1" height="1" fill="#f00" color="#00f"/>`, []string{"1 0 0 rg"}, []string{"0 0 1 rg"}},
		{"icon with the style on the svg", cyan, ` fill="none" stroke="currentColor" stroke-width="2"`, `<path d="M0 0 L5 5"/>`, []string{"1 0 0 0 K", "2 w"}, []string{" k", "\nf"}},
		{"unknown color keeps the inherited one", nil, ` color="#0f0"`, `<rect width="1" height="1" color="nope" fill="currentColor"/>`, []string{"0 1 0 rg"}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			doc, err := Parse(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"` + tc.svg + `>` + tc.content + `</svg>`))
			if err != nil {
				t.Fatal(err)
			}
			stream := doc.RenderPDF(RenderOptions{CurrentColor: tc.current, ResolveColor: resolve})
			for _, want := range tc.want {
				if !strings.Contains(stream, want) {
					t.Errorf("%q is missing in\n%s", want, stream)
				}
			}
			for _, not := range tc.not {
				if strings.Contains(stream, not) {
					t.Errorf("%q in\n%s", not, stream)
				}
			}
		})
	}
}

func TestCurrentColorWarnings(t *testing.T) {
	render := func(current *HostColor, content string) []string {
		t.Helper()
		doc, err := Parse(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10">` + content + `</svg>`))
		if err != nil {
			t.Fatal(err)
		}
		var warnings []string
		doc.RenderPDF(RenderOptions{CurrentColor: current, Warn: func(m string) { warnings = append(warnings, m) }})
		return warnings
	}
	cyan := &HostColor{Fill: "1 0 0 0 k", Stroke: "1 0 0 0 K", Alpha: 1}
	stop := `<defs><linearGradient id="g"><stop stop-color="currentColor"/></linearGradient></defs><rect width="1" height="1" fill="url(#g)"/>`
	if w := render(cyan, stop); len(w) != 1 || !strings.Contains(w[0], "currentColor is not supported in a gradient") {
		t.Errorf("stop with currentColor and a host color: %q", w)
	}
	// Without a color of the host, black is what currentColor means.
	if w := render(nil, stop); len(w) != 0 {
		t.Errorf("stop with currentColor and no host color: %q", w)
	}
	if w := render(nil, `<rect width="1" height="1" color="nope" fill="currentColor"/>`); len(w) != 1 || !strings.Contains(w[0], "unknown color: nope") {
		t.Errorf("unknown color property: %q", w)
	}
}
