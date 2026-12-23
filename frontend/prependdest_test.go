package frontend

import (
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// countDests counts the destinations called name in the list l and the lists
// in it.
func countDests(l node.Node, name string) int {
	c := 0
	for n := l; n != nil; n = n.Next() {
		switch v := n.(type) {
		case *node.StartStop:
			if s, ok := v.Value.(string); ok && v.Action == node.ActionDest && s == name {
				c++
			}
		case *node.HList:
			c += countDests(v.List, name)
		case *node.VList:
			c += countDests(v.List, name)
		}
	}
	return c
}

// A list marker built with the settings of its item holds the item's
// destination. The text then sets no second one of the same name, which a
// trace showed as two labels on top of each other; one without the
// destination leaves it to the text.
func TestPrependWithDestIsTheOnlyDest(t *testing.T) {
	fe, ff := linkSpanText(t)
	for _, tc := range []struct {
		name       string
		markerDest bool
	}{
		{"marker with the destination", true},
		{"marker without", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := node.NewRule()
			r.Width = bag.MustSP("5pt")
			var marker node.Node = r
			if tc.markerDest {
				d := node.NewStartStop()
				d.Action = node.ActionDest
				d.Value = "item"
				node.InsertAfter(d, d, r)
				marker = d
			}
			te := NewText()
			te.Settings[SettingFontFamily] = ff
			te.Settings[SettingSize] = bag.MustSP("10pt")
			te.Settings[SettingDest] = "item"
			te.Settings[SettingPrepend] = node.Hpack(marker)
			te.Items = []any{"text"}
			vl, _, err := fe.FormatParagraph(te, bag.MustSP("300pt"))
			if err != nil {
				t.Fatal(err)
			}
			if n := countDests(vl.List, "item"); n != 1 {
				t.Errorf("destination set %d times, want 1", n)
			}
		})
	}
}
