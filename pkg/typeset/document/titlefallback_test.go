package document

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/node"
)

// Plain PDF keeps an empty title.
func TestPDFNoTitleFallback(t *testing.T) {
	var buf bytes.Buffer
	d := NewDocument(&buf)
	d.CompressLevel = 0
	d.NewPage().Shipout()
	if err := d.Finish(); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "Untitled") {
		t.Error("plain PDF got a placeholder title")
	}
}

// finishPDF writes a page with a link in format f and returns the PDF.
func finishPDF(t *testing.T, f Format) []byte {
	t.Helper()
	var buf bytes.Buffer
	d := NewDocument(&buf)
	d.Format = f
	d.Title = "Title"
	p := d.NewPage()
	link := node.NewStartStop()
	link.Action = node.ActionHyperlink
	link.Value = &Hyperlink{URI: "https://example.com"}
	end := node.NewStartStop()
	end.StartNode = link
	node.InsertAfter(link, link, end)
	p.OutputAt(bag.MustSP("2cm"), bag.MustSP("20cm"), node.Vpack(node.Hpack(link)))
	p.Shipout()
	if err := d.Finish(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// PDF/A gives the RGB that the content brings a device independent meaning
// through DefaultRGB; plain PDF does not need it. Links stay in both.
func TestPDFALinksAndRGB(t *testing.T) {
	for _, tc := range []struct {
		name      string
		format    Format
		defaultCS bool
	}{
		{"PDF", FormatPDF, false},
		{"PDF/A-3b", FormatPDFA3b, true},
	} {
		out := finishPDF(t, tc.format)
		if !bytes.Contains(out, []byte("/Annot")) {
			t.Errorf("%s: no link annotation", tc.name)
		}
		if got := bytes.Contains(out, []byte("/DefaultRGB")); got != tc.defaultCS {
			t.Errorf("%s: DefaultRGB %t, want %t", tc.name, got, tc.defaultCS)
		}
	}
}
