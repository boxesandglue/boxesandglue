package document

import (
	"regexp"
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// linkLine is a line holding a 1cm rule as the link of start, closed by a stop.
func linkLine(start *node.StartStop) *node.HList {
	r := node.NewRule()
	r.Width = bag.MustSP("1cm")
	r.Height = bag.MustSP("8pt")
	stop := node.NewStartStop()
	stop.StartNode = start
	node.InsertAfter(start, start, r)
	node.InsertAfter(start, r, stop)
	return node.Hpack(start)
}

// twoPartLink is a link over two lines. continued marks the start of the
// second part as the continuation of the first.
func twoPartLink(continued bool) *node.VList {
	hl := &Hyperlink{URI: "https://example.com"}
	first := node.NewStartStop()
	first.Action = node.ActionHyperlink
	first.Value = hl
	second := first.Copy().(*node.StartStop)
	if continued {
		second.Attributes = node.H{AttrLinkContinued: true}
	}
	return vbox(linkLine(first), linkLine(second))
}

// The parts of a link that runs over a line end are one Link structure
// element with an annotation per part; a start that does not continue a link
// begins a new element.
func TestLinkPartsShareOneStructureElement(t *testing.T) {
	for _, tc := range []struct {
		name      string
		continued bool
		elements  int
	}{
		{"continued", true, 1},
		{"not continued", false, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out := opacityPDF(t, FormatPDFUA, twoPartLink(tc.continued))
			if n := len(regexp.MustCompile(`/Subtype\s*/Link`).FindAllString(out, -1)); n != 2 {
				t.Fatalf("%d link annotations, want 2", n)
			}
			if n := len(regexp.MustCompile(`/S\s*/Link`).FindAllString(out, -1)); n != tc.elements {
				t.Errorf("%d Link structure elements, want %d", n, tc.elements)
			}
		})
	}
}

// The label of a destination trace is set in the first face. The page lists
// that face among its fonts also when no other text of the page uses it;
// otherwise a viewer finds no font for the label.
func TestDestTraceLabelFontInResources(t *testing.T) {
	out := opacityPDFWith(t, FormatPDF, func(d *PDFDocument) *node.VList {
		if _, err := d.LoadFace("../../qa/fonts/upem/fonts/texgyreheros-regular.otf", 0); err != nil {
			t.Fatal(err)
		}
		d.SetVTrace(VTraceDest)
		dest := node.NewStartStop()
		dest.Action = node.ActionDest
		dest.Value = "here"
		r := node.NewRule()
		r.Width = bag.MustSP("1cm")
		r.Height = bag.MustSP("8pt")
		node.InsertAfter(dest, dest, r)
		return vbox(node.Hpack(dest))
	})
	page := pageContent(t, out)
	m := regexp.MustCompile(`(/F\d+) 8 Tf`).FindStringSubmatch(page)
	if m == nil {
		t.Fatalf("no label of the destination in\n%s", page)
	}
	fonts := regexp.MustCompile(`/Font\s*<<([^>]*)>>`).FindStringSubmatch(out)
	if fonts == nil || !strings.Contains(fonts[1], m[1]+" ") {
		t.Errorf("the page does not list %s among its fonts:\n%s", m[1], out)
	}
}
