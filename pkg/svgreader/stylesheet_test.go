package svgreader

import (
	"strings"
	"testing"
)

func TestStyleElement(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
  <rect class="box" x="0" y="0" width="10" height="10"/>
  <rect class="box hi" fill="red" x="0" y="0" width="10" height="10"/>
  <rect class="box" style="fill: blue" x="0" y="0" width="10" height="10"/>
  <rect id="a" class="box" x="0" y="0" width="10" height="10"/>
  <text class="t" x="0" y="0">Hi</text>
  <style>
    /* comment */
    @import url(x.css);
    .box { fill: #ffffff; stroke: #4a5568; stroke-width: 1.5 }
    rect.hi { fill: #00ff00 }
    #a, .unused { fill: #ff0000 }
    g .box { fill: black }
    .t { font-size: 13px; font-weight: 600; fill: #1a202c; }
  </style>
</svg>`
	doc, err := Parse(strings.NewReader(svg))
	if err != nil {
		t.Fatal(err)
	}
	if len(doc.Elements) != 5 {
		t.Fatalf("got %d elements, want 5", len(doc.Elements))
	}
	fills := []string{"#ffffff", "#00ff00", "blue", "#ff0000"}
	for i, want := range fills {
		r := doc.Elements[i].(Rect)
		if r.Style.Fill != want {
			t.Errorf("rect %d: fill %q, want %q", i, r.Style.Fill, want)
		}
		if r.Style.StrokeWidth != "1.5" {
			t.Errorf("rect %d: stroke-width %q, want 1.5", i, r.Style.StrokeWidth)
		}
	}
	txt := doc.Elements[4].(Text)
	if txt.FontSize != 13 || txt.FontWeight != "600" || txt.Style.Fill != "#1a202c" {
		t.Errorf("text: size %v weight %q fill %q", txt.FontSize, txt.FontWeight, txt.Style.Fill)
	}
}
