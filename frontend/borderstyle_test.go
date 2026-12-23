package frontend

import (
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/color"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// A dashed line has dashes and gaps of the same length that start and end
// the line with a dash; a dotted line round dots from one end to the other.
func TestStrokeBorder(t *testing.T) {
	black := color.Color{Space: color.ColorGray}
	pt := bag.MustSP
	for _, tc := range []struct {
		name  string
		style BorderStyle
		want  []string
	}{
		// 100pt at 2pt: dashes of 6pt and gaps of 6pt, 9 dashes and 8 gaps
		// of 100/17pt.
		{"dashed", BorderStyleDashed, []string{"2 w", "0 J", "[5.882 5.882] 0 d", "0 1 m 100 1 l S Q"}},
		// The dots run from 1pt to 99pt, about 4pt apart from centre to
		// centre: 25 gaps of 3.92pt.
		{"dotted", BorderStyleDotted, []string{"1 J", "[0 3.92] 0 d", "1 1 m 99 1 l S Q"}},
		{"solid", BorderStyleSolid, nil},
		{"none", BorderStyleNone, nil},
	} {
		got := StrokeBorder(tc.style, black, pt("2pt"), 0, pt("1pt"), pt("100pt"), pt("1pt"))
		if tc.want == nil {
			if got != "" {
				t.Errorf("%s: %q, want nothing", tc.name, got)
			}
			continue
		}
		if !strings.HasPrefix(got, "q ") {
			t.Errorf("%s: %q does not save the graphics state", tc.name, got)
		}
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: %q lacks %q", tc.name, got, w)
			}
		}
	}
}

// The rules of a cell with a dashed or dotted border are stroked, and the
// style goes with the wider border where two cells meet.
func TestTableCellBorderStyle(t *testing.T) {
	cells := gridTable(t, 2, bag.MustSP("1pt"), func(c [][]*TableCell) {
		c[0][0].BorderRightStyle = BorderStyleDotted
		c[0][1].BorderLeftWidth = bag.MustSP("2pt")
		c[0][1].BorderLeftStyle = BorderStyleDashed
		c[0][0].BorderBottomStyle = BorderStyleDotted
	})
	r, _ := leftRule(t, cells[0][1])
	// 10pt are too short for two dashes of a 2pt border: one dash.
	if !r.Hide || !strings.Contains(r.Pre, "0 J") || !strings.Contains(r.Pre, " S Q") {
		t.Errorf("the seam of the wider dashed border: Hide %v, Pre %q, want it stroked", r.Hide, r.Pre)
	}
	if cells[0][0].BorderRightStyle != BorderStyleDashed {
		t.Errorf("the cell before the seam has style %d, want the dashes of the wider border", cells[0][0].BorderRightStyle)
	}
	td, err := cells[0][0].build()
	if err != nil {
		t.Fatal(err)
	}
	var bottom, right *node.Rule
	var walk func(n node.Node)
	walk = func(n node.Node) {
		for ; n != nil; n = n.Next() {
			switch v := n.(type) {
			case *node.Rule:
				switch v.Attributes["origin"] {
				case "bottom rule":
					bottom = v
				case "right rule":
					right = v
				}
			case *node.HList:
				walk(v.List)
			case *node.VList:
				walk(v.List)
			}
		}
	}
	walk(td.List)
	if bottom == nil || !strings.Contains(bottom.Pre, "1 J") {
		t.Errorf("dotted bottom rule: %+v, want round dots", bottom)
	}
	// The cell after the seam strokes all of it, this one nothing.
	if right == nil || !right.Hide || right.Pre != "" {
		t.Errorf("right rule before a seam drawn by the next cell: %+v, want hidden and empty", right)
	}
}
