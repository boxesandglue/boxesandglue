package document

import (
	"cmp"
	"errors"
	"fmt"
	"strings"

	pdf "github.com/boxesandglue/baseline-pdf"
	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/color"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// FormField is the attribute key of a VList that is a form field the reader
// can fill in, the value a *Widget. The size of the VList is the size of the
// field, its content is what the field shows until it is edited.
//
// A viewer replaces the whole content when the field is edited. Lines and a
// background that should stay belong around the VList, not into it. The
// content must not have structure elements.
//
// A field comes into being when its VList is painted. A VList that is painted
// more than once, such as one in a repeated table head, gives one field that
// shows in several places.
//
// PDF/X does not allow form fields, there only the content is painted.
const FormField = "formfield"

// FieldType is the kind of a form field.
type FieldType int

const (
	// FieldText is a field for text.
	FieldText FieldType = iota
	// FieldCheckbox is a check box. The content of its VList is the check
	// mark, which shows in the checked state only.
	FieldCheckbox
)

func (ft FieldType) String() string {
	switch ft {
	case FieldText:
		return "text field"
	case FieldCheckbox:
		return "check box"
	default:
		return fmt.Sprintf("field type %d", int(ft))
	}
}

// FieldFlags are the properties of a form field that are on or off. The values
// are those of the /Ff entry (ISO 32000-1, tables 221 and 228).
type FieldFlags uint32

const (
	// FieldReadOnly is a field the reader cannot change.
	FieldReadOnly FieldFlags = 1 << 0
	// FieldRequired is a field that needs a value when the form is submitted.
	FieldRequired FieldFlags = 1 << 1
	// FieldNoExport is a field that is left out when the form is submitted.
	FieldNoExport FieldFlags = 1 << 2
	// FieldMultiline is a text field with more than one line.
	FieldMultiline FieldFlags = 1 << 12
	// FieldPassword is a text field that does not show what is typed. Its
	// Value does not go into the PDF.
	FieldPassword FieldFlags = 1 << 13
	// FieldNoSpellCheck is a text field without spell checking.
	FieldNoSpellCheck FieldFlags = 1 << 22
	// FieldNoScroll is a text field that takes no more text than fits in it.
	FieldNoScroll FieldFlags = 1 << 23
	// FieldComb is a text field with MaxLen positions of the same width.
	FieldComb FieldFlags = 1 << 24
)

// FieldAlignment is the alignment of the text a viewer sets in a text field.
type FieldAlignment int

const (
	// FieldAlignLeft aligns the text left.
	FieldAlignLeft FieldAlignment = iota
	// FieldAlignCenter centers the text.
	FieldAlignCenter
	// FieldAlignRight aligns the text right.
	FieldAlignRight
)

// A Field is a form field. Fields with the same name are one field, so they
// need to have the same type and value.
type Field struct {
	// Name is the name the value of the field gets when the form is
	// evaluated. Periods divide it into levels: address.city is the field
	// city in the group address.
	Name string
	Type FieldType
	// Value is the text in a text field, or the State of the checked widget
	// of a check box and empty if it is not checked. It is also the value
	// the field gets when the form is reset.
	Value string
	// Tooltip describes the field for the reader, also for a screen reader.
	Tooltip string
	Flags   FieldFlags
	// MaxLen is the maximum number of characters in a text field, 0 for no
	// limit.
	MaxLen    int
	Alignment FieldAlignment
	// Face is the font for the text the reader types in. The PDF gets the
	// whole font, see pdf.Face.WriteEditingFont. Without a face it is
	// Helvetica, which is not embedded.
	Face *pdf.Face
	// FontSize is the size of the text the reader types in. With 0 the
	// viewer chooses a size that fits the field.
	FontSize bag.ScaledPoint
	// Color is the color of the text the reader types in, nil for black.
	Color *color.Color
}

// A Widget is the place where a field shows on a page, see FormField.
type Widget struct {
	Field *Field
	// State is the value a check box has when it is checked.
	State string
}

// checked reports whether the content of w shows before the form is edited.
func (w *Widget) checked() bool {
	return w.Field.Type != FieldCheckbox || w.Field.Value == w.State
}

// placedWidget is a widget that has been painted.
type placedWidget struct {
	*Widget
	objnum pdf.Objectnumber
	dict   pdf.Dict // the dictionary of the annotation, completed by writeFormFields
}

// widgetOf returns the Widget of v, or nil if v is not a form field.
func widgetOf(v *node.VList) *Widget {
	if v == nil || v.Attributes == nil {
		return nil
	}
	w, _ := v.Attributes[FormField].(*Widget)
	if w == nil || w.Field == nil {
		return nil
	}
	return w
}

// dropsFormFields reports whether form fields stay out of the PDF.
func (d *PDFDocument) dropsFormFields() bool {
	if !d.Format.IsPDFX() {
		return false
	}
	if !d.formFieldsDropped {
		d.formFieldsDropped = true
		bag.Logger.Warn("PDF/X does not allow form fields, painting their content only")
	}
	return true
}

// paintWidget paints v, whose upper left corner is at x, top, as a form field,
// if it is one. Otherwise, or in a format without form fields, it calls paint,
// which paints v.
func (oc *objectContext) paintWidget(v *node.VList, x, top bag.ScaledPoint, paint func()) {
	w := widgetOf(v)
	if w == nil {
		paint()
		return
	}
	d := oc.p.document
	if d.dropsFormFields() {
		if w.checked() {
			paint()
		}
		return
	}

	oc.gotoTextMode(ScopePage)
	parent := oc.interruptRun()
	ht := v.Height + v.Depth
	bbox := [4]float64{0, 0, v.Width.ToPT(), ht.ToPT()}
	content := oc.paintForm(bbox, nil, func() { oc.paintAppearance(v, w.Field.Type) })

	a := pdf.Annotation{
		Subtype:      "Widget",
		Objectnumber: d.PDFWriter.NextObject(),
		Rect:         [4]float64{x.ToPT(), (top - ht).ToPT(), (x + v.Width).ToPT(), top.ToPT()},
		Dictionary: pdf.Dict{
			"F": 4, // print
			"P": oc.pageObjectnumber,
		},
	}
	switch w.Field.Type {
	case FieldCheckbox:
		off := oc.paintForm(bbox, nil, func() {})
		a.Dictionary["AP"] = fmt.Sprintf("<< /N << %s %s /Off %s >> >>", nameString(w.State), content.ObjectNumber().Ref(), off.ObjectNumber().Ref())
		a.Dictionary["AS"] = w.stateName()
		// The check mark of viewers that draw their own.
		a.Dictionary["MK"] = pdf.Dict{"CA": pdf.String("4")}
	default:
		a.Dictionary["AP"] = pdf.Dict{"N": content.ObjectNumber()}
	}
	d.widgets = append(d.widgets, placedWidget{Widget: w, objnum: a.Objectnumber, dict: a.Dictionary})
	oc.p.Annotations = append(oc.p.Annotations, a)
	oc.resumeRun(parent)
}

// paintAppearance paints the content of v into the form of its appearance,
// whose lower left corner is the origin.
func (oc *objectContext) paintAppearance(v *node.VList, ft FieldType) {
	// The content of an annotation is not part of the content of the page,
	// so it is neither an artifact nor does it belong to an element.
	savedTag, savedInArtifact := oc.tag, oc.inArtifact
	oc.tag, oc.inArtifact = nil, true
	textScope := oc.enterTextScope()
	start := len(oc.p.deferred)

	// A viewer replaces what is inside of this sequence when the text
	// changes.
	if ft == FieldText {
		oc.rawf("/Tx BMC\nq\n")
	}
	oc.outputVerticalItems(0, v.Height+v.Depth, v)
	// Acrobat discards an appearance whose sequence ends inside of a text
	// object.
	oc.gotoTextMode(ScopePage)
	oc.paintDeferredFrom(start)
	oc.gotoTextMode(ScopePage)
	if ft == FieldText {
		oc.newline()
		oc.rawf("Q\nEMC\n")
	}

	oc.leaveTextScope(textScope)
	oc.tag, oc.inArtifact = savedTag, savedInArtifact
}

// stateName returns the name of the state w shows before the form is edited.
func (w *Widget) stateName() string {
	if w.checked() {
		return nameString(w.State)
	}
	return "/Off"
}

// nameString returns s as a PDF name. Other than pdf.Name it can have any
// character, as the states of a check box come from the user.
func nameString(s string) string {
	var b strings.Builder
	b.WriteByte('/')
	for i := range len(s) {
		c := s[i]
		if c <= 0x20 || c >= 0x7F || strings.IndexByte("#()<>[]{}/%", c) >= 0 {
			fmt.Fprintf(&b, "#%02x", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// fieldNode is a node in the tree of the form fields. A name with periods has
// a node for every level.
type fieldNode struct {
	partialName string
	fullName    string
	kids        []*fieldNode
	widgets     []placedWidget // the widgets of a field, none in a group
}

// kid returns the node partialName below n and creates it if necessary.
func (n *fieldNode) kid(partialName string) *fieldNode {
	for _, k := range n.kids {
		if k.partialName == partialName {
			return k
		}
	}
	k := &fieldNode{partialName: partialName, fullName: partialName}
	if n.fullName != "" {
		k.fullName = n.fullName + "." + partialName
	}
	n.kids = append(n.kids, k)
	return k
}

// fieldTree sorts widgets into a tree by the names of their fields, in the
// order of the first widget, and checks that they can be one form.
func fieldTree(widgets []placedWidget) (*fieldNode, error) {
	root := &fieldNode{}
	var errs []error
	for _, w := range widgets {
		f := w.Field
		if f.Type != FieldText && f.Type != FieldCheckbox {
			errs = append(errs, fmt.Errorf("form field %q: unknown %s", f.Name, f.Type))
			continue
		}
		if f.Type == FieldCheckbox && (w.State == "" || w.State == "Off") {
			errs = append(errs, fmt.Errorf("form field %q: a check box needs a State other than Off", f.Name))
			continue
		}
		n := root
		for _, partialName := range strings.Split(f.Name, ".") {
			if partialName == "" {
				errs = append(errs, fmt.Errorf("form field %q: empty name or part of a name", f.Name))
				n = nil
				break
			}
			n = n.kid(partialName)
		}
		if n == nil {
			continue
		}
		if len(n.widgets) > 0 {
			first := n.widgets[0].Field
			if first.Type != f.Type {
				errs = append(errs, fmt.Errorf("form field %q is a %s and a %s", f.Name, first.Type, f.Type))
				continue
			}
			if first.Value != f.Value {
				errs = append(errs, fmt.Errorf("form field %q appears more than once with different values", f.Name))
				continue
			}
		}
		n.widgets = append(n.widgets, w)
	}
	var check func(n *fieldNode)
	check = func(n *fieldNode) {
		if len(n.widgets) > 0 && len(n.kids) > 0 {
			errs = append(errs, fmt.Errorf("form field %q is also the group of %q", n.fullName, n.kids[0].fullName))
		}
		for _, k := range n.kids {
			check(k)
		}
	}
	check(root)
	return root, errors.Join(errs...)
}

// formWriter writes the form of a document.
type formWriter struct {
	d     *PDFDocument
	fonts pdf.Dict // the fonts in /DR
}

// writeFormFields writes the form fields and completes their widgets, which
// are written with their page. How many widgets a field has is known only now,
// after all pages are painted.
func (d *PDFDocument) writeFormFields() error {
	if len(d.widgets) == 0 {
		return nil
	}
	root, err := fieldTree(d.widgets)
	if err != nil {
		return err
	}
	fw := &formWriter{d: d, fonts: pdf.Dict{}}
	fields := pdf.Array{}
	for _, n := range root.kids {
		objnum, err := fw.write(n, 0)
		if err != nil {
			return err
		}
		fields = append(fields, objnum)
	}
	// There is no /NeedAppearances: every widget has an appearance, and
	// PDF/A forbids it.
	d.PDFWriter.Catalog["AcroForm"] = pdf.Dict{
		"Fields": fields,
		"DR":     pdf.Dict{"Font": fw.fonts},
	}
	return nil
}

// write writes the node n, a kid of the object parent, or of none if it is 0,
// and returns its object number.
func (fw *formWriter) write(n *fieldNode, parent pdf.Objectnumber) (pdf.Objectnumber, error) {
	dict := pdf.Dict{"T": pdf.TextString(n.partialName)}
	if parent != 0 {
		dict["Parent"] = parent
	}
	if len(n.widgets) > 0 {
		if err := fw.completeField(dict, n.widgets); err != nil {
			return 0, err
		}
	}
	// A field with one widget is one object with it. With two, macOS Preview
	// would save a new value in the widget only, if the name has a period,
	// and other viewers would read the old one from the field.
	if len(n.widgets) == 1 {
		w := n.widgets[0]
		for k, v := range dict {
			w.dict[k] = v
		}
		return w.objnum, nil
	}

	obj := fw.d.PDFWriter.NewObject()
	kids := pdf.Array{}
	for _, w := range n.widgets {
		w.dict["Parent"] = obj.ObjectNumber
		kids = append(kids, w.objnum)
	}
	for _, k := range n.kids {
		objnum, err := fw.write(k, obj.ObjectNumber)
		if err != nil {
			return 0, err
		}
		kids = append(kids, objnum)
	}
	dict["Kids"] = kids
	obj.Dictionary = dict
	return obj.ObjectNumber, obj.Save()
}

// completeField adds the entries of the field the widgets belong to: those of
// the field to dict and those that viewers look for in the widget to the
// widgets.
func (fw *formWriter) completeField(dict pdf.Dict, widgets []placedWidget) error {
	f := widgets[0].Field
	if f.Flags != 0 {
		dict["Ff"] = int(f.Flags)
	}
	switch f.Type {
	case FieldCheckbox:
		dict["FT"] = "/Btn"
		value := "/Off"
		if f.Value != "" {
			value = nameString(f.Value)
		}
		dict["V"], dict["DV"] = value, value
	default:
		dict["FT"] = "/Tx"
		if f.Flags&FieldPassword == 0 {
			dict["V"], dict["DV"] = pdf.TextString(f.Value), pdf.TextString(f.Value)
		}
		if f.MaxLen > 0 {
			dict["MaxLen"] = f.MaxLen
		}
	}
	for _, w := range widgets {
		da, err := fw.defaultAppearance(w.Field)
		if err != nil {
			return err
		}
		w.dict["DA"] = pdf.String(da)
		if w.Field.Type == FieldText && w.Field.Alignment != FieldAlignLeft {
			w.dict["Q"] = int(w.Field.Alignment)
		}
		// It belongs to the field, but pdf.js looks for it here.
		if tooltip := cmp.Or(w.Field.Tooltip, f.Tooltip); tooltip != "" {
			w.dict["TU"] = pdf.TextString(tooltip)
			dict["TU"] = w.dict["TU"]
		}
	}
	return nil
}

// defaultAppearance returns the operators a viewer sets the text of f with, and
// adds the font they refer to to the resources of the form.
func (fw *formWriter) defaultAppearance(f *Field) (string, error) {
	col := "0 g"
	// The other color spaces need resources that a viewer does not have
	// here, and neither do transparent and overprinting colors work.
	if c := f.Color; c != nil {
		plain := *c
		plain.Transparency, plain.Overprint = 0, false
		if plain.Space == color.ColorSpotcolor {
			plain.Space = color.ColorCMYK
		}
		col = cmp.Or(plain.PDFStringNonStroking(), col)
	}
	if f.Type == FieldCheckbox {
		fw.addStandardFont("ZaDb", "ZapfDingbats")
		return "/ZaDb 0 Tf " + col, nil
	}
	size := pdf.FloatToPoint(f.FontSize.ToPT())
	if f.Face == nil {
		fw.addStandardFont("Helv", "Helvetica")
		return "/Helv " + size + " Tf " + col, nil
	}
	font, err := f.Face.WriteEditingFont()
	if err != nil {
		return "", fmt.Errorf("form field %q: %w", f.Name, err)
	}
	// Not the name of the subset that the page uses: a viewer adds the font
	// to the resources of the appearance, which has the subset.
	name := "Edit" + strings.TrimPrefix(f.Face.InternalName(), "/")
	fw.fonts[pdf.Name(name)] = font.ObjectNumber
	return "/" + name + " " + size + " Tf " + col, nil
}

// addStandardFont adds one of the fonts that every viewer has.
func (fw *formWriter) addStandardFont(name pdf.Name, baseFont string) {
	if _, ok := fw.fonts[name]; ok {
		return
	}
	font := pdf.Dict{
		"Type":     "/Font",
		"Subtype":  "/Type1",
		"BaseFont": "/" + baseFont,
	}
	if baseFont != "ZapfDingbats" {
		font["Encoding"] = "/WinAnsiEncoding"
	}
	fw.fonts[name] = font
}
