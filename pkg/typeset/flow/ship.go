package flow

import (
	"errors"

	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/document"
	"github.com/dihedron/galley/pkg/typeset/node"
)

// Template describes the pages that Ship makes. Distances are from the top
// left corner of the page.
type Template struct {
	// Left and Top are the origin of the text area.
	Left, Top bag.ScaledPoint
	// Head and Foot make the running head and foot of a page (nil for none)
	// from its number; HeadTop and FootTop are where their tops go.
	Head, Foot       func(page int) *node.VList
	HeadTop, FootTop bag.ScaledPoint
}

// Ship makes the pages of the placements in doc, one per page number, and
// ships them out. The caller finishes the document.
func Ship(doc *document.PDFDocument, ps []Placement, t Template) error {
	if doc == nil {
		return errors.New("flow: no document")
	}
	pages := 0
	for _, p := range ps {
		pages = max(pages, p.Page)
	}
	byPage := make([][]Placement, pages+1)
	for _, p := range ps {
		byPage[p.Page] = append(byPage[p.Page], p)
	}
	for n := 1; n <= pages; n++ {
		page := doc.NewPage()
		for _, p := range byPage[n] {
			page.OutputAt(t.Left, page.Height-t.Top-p.Y, p.Content)
		}
		if t.Head != nil {
			if vl := t.Head(n); vl != nil {
				page.OutputAt(t.Left, page.Height-t.HeadTop, vl)
			}
		}
		if t.Foot != nil {
			if vl := t.Foot(n); vl != nil {
				page.OutputAt(t.Left, page.Height-t.FootTop, vl)
			}
		}
		page.Shipout()
	}
	return nil
}
