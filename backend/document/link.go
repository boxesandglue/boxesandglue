package document

import (
	"fmt"

	pdf "github.com/boxesandglue/baseline-pdf"
	"github.com/boxesandglue/boxesandglue/backend/bag"
)

// A Hyperlink represents a clickable thing in the PDF.
type Hyperlink struct {
	URI       string
	Local     string
	startposX bag.ScaledPoint
	startposY bag.ScaledPoint
}

// addLink adds the link annotation of hyperlink with the given rectangle, in
// PDF points, to the page. In a box with a Transform the annotation covers
// the bounding box of the transformed rectangle.
func (oc *objectContext) addLink(hyperlink *Hyperlink, rect [4]float64) {
	d := oc.p.document
	a := pdf.Annotation{
		Rect:       oc.pageRect(rect),
		Subtype:    "Link",
		Dictionary: d.linkDictionary(),
	}
	if hyperlink.Local != "" {
		a.Action = d.gotoAction(hyperlink.Local)
	} else if hyperlink.URI != "" {
		a.Action = fmt.Sprintf("<</Type/Action/S/URI/URI %s>>", pdf.Serialize(pdf.String(hyperlink.URI)))
	}
	// PDF/UA: link annotations need Contents and a structure element.
	if d.Format.IsPDFUA() {
		contents := hyperlink.URI
		if contents == "" {
			contents = hyperlink.Local
		}
		a.Dictionary["Contents"] = pdf.Serialize(pdf.String(contents))
		oc.attachAnnotation(&a, &StructureElement{Role: "Link"})
	}
	oc.p.Annotations = append(oc.p.Annotations, a)
}

// attachAnnotation makes the annotation a the content of the structure element
// se and adds se to the element around the current position. It sets the
// object number of a, which the /OBJR in se refers to, and its /StructParent,
// the way back to se through the ParentTree.
func (oc *objectContext) attachAnnotation(a *pdf.Annotation, se *StructureElement) {
	d := oc.p.document
	a.Objectnumber = d.PDFWriter.NextObject()
	// An annotation inside a text run of its own is part of it.
	if oc.textRun != nil {
		oc.textRun.AddChild(se)
	} else if oc.tag != nil {
		oc.tag.AddChild(se)
	} else if d.RootStructureElement != nil {
		d.RootStructureElement.AddChild(se)
	}
	sp := d.newPDFStructureObject()
	sp.pageObjnum = oc.pageObjectnumber
	sp.pageIndex = oc.p.pageIndex
	sp.annotSE = se
	d.pdfStructureObjects = append(d.pdfStructureObjects, sp)
	a.Dictionary["StructParent"] = fmt.Sprintf("%d", sp.id)
	se.objRefs = append(se.objRefs, objRefEntry{
		pageIndex:    oc.p.pageIndex,
		annotObjNum:  a.Objectnumber,
		structParent: sp.id,
		seq:          d.nextReadingSeq(),
	})
}

// dropsLinks reports whether links stay out of the PDF: PDF/X allows neither
// an annotation in the printed area nor an action.
func (d *PDFDocument) dropsLinks() bool {
	if !d.Format.IsPDFX() {
		return false
	}
	if !d.linksDropped {
		d.linksDropped = true
		bag.Logger.Warn("PDF/X does not allow links, leaving them out")
	}
	return true
}

// linkDictionary returns the entries of a link annotation.
func (d *PDFDocument) linkDictionary() pdf.Dict {
	border := "[0 0 0]"
	if d.ShowHyperlinks {
		border = "[0 0 1]"
	}
	dict := pdf.Dict{"Border": border}
	// PDF/A: an annotation has to print.
	if d.Format.IsPDFA() {
		dict["F"] = "4"
	}
	return dict
}

// gotoAction returns the action of a link to the destination name. Under
// PDF/UA-2 it is an object of its own, which Finish writes with the target's
// structure destination: the target may come later in the document than
// the link.
func (d *PDFDocument) gotoAction(name string) string {
	if !d.Format.IsPDFUA2() {
		return fmt.Sprintf("<</Type/Action/S/GoTo/D %s>>", pdf.Serialize(pdf.String(name)))
	}
	obj := d.PDFWriter.NewObject()
	d.linkActions = append(d.linkActions, linkAction{name: name, obj: obj})
	return obj.ObjectNumber.Ref()
}

// writeLinkActions writes the GoTo actions of the PDF/UA-2 links: /D names
// the destination for every viewer, /SD points to the structure element of
// the target when it has one.
func (d *PDFDocument) writeLinkActions() {
	for _, la := range d.linkActions {
		la.obj.Dictionary = pdf.Dict{
			"Type": "/Action",
			"S":    "/GoTo",
			"D":    pdf.Serialize(pdf.String(la.name)),
		}
		if se := d.StructureDestinations[la.name]; se != nil {
			if se.Obj == nil {
				se.Obj = d.PDFWriter.NewObject()
			}
			la.obj.Dictionary["SD"] = fmt.Sprintf("[%s /Fit]", se.Obj.ObjectNumber.Ref())
		}
		la.obj.Save()
	}
	d.linkActions = nil
}
