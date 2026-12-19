package document

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/color"
	"github.com/boxesandglue/boxesandglue/backend/font"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// widgetBox returns a VList of 40pt × 12pt with a rule in it that is the widget
// w. The rule stands for the content of the field.
func widgetBox(w *Widget) *node.VList {
	r := node.NewRule()
	r.Width, r.Height = bag.MustSP("30pt"), bag.MustSP("10pt")
	vl := node.Vpack(r)
	vl.Width, vl.Height, vl.Depth = bag.MustSP("40pt"), bag.MustSP("12pt"), 0
	vl.Attributes = node.H{FormField: w}
	return vl
}

// formPDF writes a document with one page for each of pages and returns the
// uncompressed PDF. The first box of a page has its top left corner at 100pt,
// 700pt, the next are 50pt further down each.
func formPDF(t *testing.T, format Format, pages ...[]*node.VList) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	d := NewDocument(&buf)
	d.Format = format
	d.SuppressInfo = true
	d.CompressLevel = 0
	for _, boxes := range pages {
		p := d.NewPage()
		y := bag.MustSP("700pt")
		for _, vl := range boxes {
			p.OutputAt(bag.MustSP("100pt"), y, vl)
			y -= bag.MustSP("50pt")
		}
		p.Shipout()
	}
	err := d.Finish()
	return buf.String(), err
}

func mustFormPDF(t *testing.T, pages ...[]*node.VList) string {
	t.Helper()
	out, err := formPDF(t, Format{}, pages...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// entry returns the value of key in the dictionary dict if it is on one line.
func entry(dict, key string) string {
	m := regexp.MustCompile(`(?m)^\s*/` + key + ` (.*)$`).FindStringSubmatch(dict)
	if m == nil {
		return ""
	}
	return m[1]
}

// objectRefs returns the numbers of the objects that s refers to.
func objectRefs(s string) []string {
	var ret []string
	for _, m := range regexp.MustCompile(`(\d+) 0 R`).FindAllStringSubmatch(s, -1) {
		ret = append(ret, m[1])
	}
	return ret
}

// formFields returns the objects in the /Fields array of the PDF.
func formFields(t *testing.T, out string) []string {
	t.Helper()
	var ret []string
	for _, n := range objectRefs(entry(out, "Fields")) {
		ret = append(ret, objectByNumber(t, out, n))
	}
	return ret
}

func expectEntries(t *testing.T, dict string, want map[string]string) {
	t.Helper()
	for key, value := range want {
		if got := entry(dict, key); got != value {
			t.Errorf("/%s is %q, want %q in\n%s", key, got, value, dict)
		}
	}
}

func TestTextField(t *testing.T) {
	out := mustFormPDF(t, []*node.VList{widgetBox(&Widget{Field: &Field{
		Name: "name", Value: "Ω", Tooltip: "Your name", Flags: FieldRequired | FieldMultiline,
		MaxLen: 20, Alignment: FieldAlignRight, FontSize: bag.MustSP("11pt"),
		Color: &color.Color{Space: color.ColorRGB, R: 1, Transparency: 0.5},
	}})})
	fields := formFields(t, out)
	if len(fields) != 1 {
		t.Fatalf("%d fields, want 1", len(fields))
	}
	// Field and widget are one object.
	expectEntries(t, fields[0], map[string]string{
		"Type": "/Annot", "Subtype": "/Widget", "FT": "/Tx", "T": "(name)", "TU": "(Your name)",
		"V": `(\376\377\003\251)`, "DV": `(\376\377\003\251)`, "Ff": "4098", "MaxLen": "20", "Q": "2",
		"F": "4", "Rect": "[100 688 140 700]", "DA": "(/Helv 11 Tf 1 0 0 rg)", "Parent": "", "Kids": "", "A": "",
	})
	if strings.Contains(out, "NeedAppearances") {
		t.Error("the form has /NeedAppearances")
	}
	if strings.Contains(out, "ZapfDingbats") {
		t.Error("a form without check boxes has ZapfDingbats")
	}

	ap := objectByNumber(t, out, objectRefs(entry(fields[0], "N"))[0])
	expectEntries(t, ap, map[string]string{"BBox": "[0 0 40 12]", "Group": ""})
	_, stream, _ := strings.Cut(ap, "stream\n")
	if !regexp.MustCompile(`(?s)^\s*/Tx BMC\nq\n.*re f Q.*\nQ\nEMC\s*\n?endstream`).MatchString(stream) {
		t.Errorf("appearance is not one /Tx sequence:\n%s", stream)
	}
	if content := pageContent(t, out); strings.Contains(content, " re f") {
		t.Errorf("the content of the field is on the page:\n%s", content)
	}
}

func TestPasswordField(t *testing.T) {
	out := mustFormPDF(t, []*node.VList{widgetBox(&Widget{Field: &Field{Name: "pw", Value: "secret", Flags: FieldPassword}})})
	if strings.Contains(out, "secret") {
		t.Error("the password is in the PDF")
	}
}

func TestCheckbox(t *testing.T) {
	out := mustFormPDF(t, []*node.VList{
		widgetBox(&Widget{Field: &Field{Name: "on", Type: FieldCheckbox, Value: "10% ä"}, State: "10% ä"}),
		widgetBox(&Widget{Field: &Field{Name: "off", Type: FieldCheckbox}, State: "Yes"}),
	})
	fields := formFields(t, out)
	if len(fields) != 2 {
		t.Fatalf("%d fields, want 2", len(fields))
	}
	expectEntries(t, fields[0], map[string]string{"FT": "/Btn", "V": "/10#25#20#c3#a4", "DV": "/10#25#20#c3#a4", "AS": "/10#25#20#c3#a4", "Ff": ""})
	expectEntries(t, fields[1], map[string]string{"FT": "/Btn", "V": "/Off", "DV": "/Off", "AS": "/Off"})
	expectEntries(t, fields[1], map[string]string{"D": entry(fields[1], "N")})
	m := regexp.MustCompile(`/N << /Yes (\d+) 0 R /Off (\d+) 0 R >>`).FindStringSubmatch(fields[1])
	if m == nil {
		t.Fatalf("no appearances for both states in\n%s", fields[1])
	}
	if on := objectByNumber(t, out, m[1]); !strings.Contains(on, " re f") {
		t.Errorf("the checked state has no content:\n%s", on)
	}
	if off := objectByNumber(t, out, m[2]); strings.Contains(off, " re f") || !strings.Contains(off, "stream") {
		t.Errorf("the unchecked state is no empty stream:\n%s", off)
	}
	if strings.Contains(out, "/Helvetica") {
		t.Error("a form without text fields has Helvetica")
	}
}

// PDF/A allows the normal appearance only.
func TestCheckboxPDFA(t *testing.T) {
	out, err := formPDF(t, FormatPDFA3b, []*node.VList{widgetBox(&Widget{Field: &Field{Name: "a", Type: FieldCheckbox}, State: "Yes"})})
	if err != nil {
		t.Fatal(err)
	}
	widget := pdfObject(t, out, "/Subtype /Widget")
	if entry(widget, "N") == "" || entry(widget, "D") != "" {
		t.Errorf("want an appearance with /N only:\n%s", widget)
	}
}

// Periods in a name make a tree, partial names have none.
func TestFieldTree(t *testing.T) {
	text := func(name string) *node.VList { return widgetBox(&Widget{Field: &Field{Name: name}}) }
	out := mustFormPDF(t, []*node.VList{text("order.a.qty"), text("comment"), text("order.b.qty"), text("order.a.price")})
	var names []string
	var walk func(num, parent, prefix string)
	walk = func(num, parent, prefix string) {
		obj := objectByNumber(t, out, num)
		var gotParent string
		if refs := objectRefs(entry(obj, "Parent")); len(refs) > 0 {
			gotParent = refs[0]
		}
		if gotParent != parent {
			t.Errorf("parent of object %s is %q, want %q", num, gotParent, parent)
		}
		name := prefix + strings.Trim(entry(obj, "T"), "()")
		kids := objectRefs(entry(obj, "Kids"))
		if len(kids) == 0 {
			names = append(names, name)
		}
		for _, k := range kids {
			walk(k, num, name+".")
		}
	}
	for _, n := range objectRefs(entry(out, "Fields")) {
		walk(n, "", "")
	}
	if got, want := strings.Join(names, " "), "order.a.qty order.a.price order.b.qty comment"; got != want {
		t.Errorf("fields %s, want %s", got, want)
	}
}

// The same box on two pages, as in a repeated table head, is one field.
func TestFieldWithTwoWidgets(t *testing.T) {
	vl := widgetBox(&Widget{Field: &Field{Name: "head.year", Value: "2026", Tooltip: "Year"}})
	out := mustFormPDF(t, []*node.VList{vl}, []*node.VList{vl})
	group := formFields(t, out)
	if len(group) != 1 {
		t.Fatalf("%d top level fields, want 1", len(group))
	}
	num := objectRefs(entry(group[0], "Kids"))[0]
	field := objectByNumber(t, out, num)
	expectEntries(t, field, map[string]string{"FT": "/Tx", "T": "(year)", "V": "(2026)", "Subtype": "", "Rect": ""})
	kids := objectRefs(entry(field, "Kids"))
	if len(kids) != 2 {
		t.Fatalf("field has %d widgets, want 2", len(kids))
	}
	pages := map[string]bool{}
	for _, k := range kids {
		w := objectByNumber(t, out, k)
		expectEntries(t, w, map[string]string{"Subtype": "/Widget", "Parent": num + " 0 R", "T": "", "V": "", "TU": "(Year)", "DA": "(/Helv 0 Tf 0 g)"})
		page := objectRefs(entry(w, "P"))[0]
		pages[page] = true
		if !strings.Contains(entry(objectByNumber(t, out, page), "Annots"), k+" 0 R") {
			t.Errorf("widget %s is not on its page", k)
		}
	}
	if len(pages) != 2 {
		t.Errorf("widgets are on %d pages, want 2", len(pages))
	}
}

func TestFieldErrors(t *testing.T) {
	for _, tc := range []struct {
		name    string
		widgets []*Widget
		want    string
	}{
		{"no name", []*Widget{{Field: &Field{}}}, "empty name"},
		{"empty part", []*Widget{{Field: &Field{Name: "a..b"}}}, "empty name or part"},
		{"field and group", []*Widget{{Field: &Field{Name: "a"}}, {Field: &Field{Name: "a.b"}}}, `"a" is also the group of "a.b"`},
		{"two values", []*Widget{{Field: &Field{Name: "a", Value: "1"}}, {Field: &Field{Name: "a", Value: "2"}}}, "different values"},
		{"two types", []*Widget{{Field: &Field{Name: "a"}}, {Field: &Field{Name: "a", Type: FieldCheckbox}, State: "Yes"}}, "text field and a check box"},
		{"no state", []*Widget{{Field: &Field{Name: "a", Type: FieldCheckbox}}}, "State"},
		{"state Off", []*Widget{{Field: &Field{Name: "a", Type: FieldCheckbox}, State: "Off"}}, "State"},
		{"radio button without state", []*Widget{{Field: &Field{Name: "a", Type: FieldRadio}}}, "State"},
		{"not an option", []*Widget{{Field: &Field{Name: "a", Type: FieldDropdown, Value: "x", Options: []FieldOption{{Value: "y"}}}}}, "not one of the options"},
		{"editable", []*Widget{{Field: &Field{Name: "a", Type: FieldDropdown, Value: "x", Flags: FieldEditable}}}, ""},
		{"same value", []*Widget{{Field: &Field{Name: "a", Value: "1"}}, {Field: &Field{Name: "a", Value: "1"}}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var boxes []*node.VList
			for _, w := range tc.widgets {
				boxes = append(boxes, widgetBox(w))
			}
			_, err := formPDF(t, Format{}, boxes)
			switch {
			case tc.want == "" && err != nil:
				t.Errorf("unexpected error %v", err)
			case tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)):
				t.Errorf("error %v, want %q", err, tc.want)
			}
		})
	}
}

// PDF/X has no form fields: what a field shows goes onto the page.
func TestFormFieldPDFX(t *testing.T) {
	boxes := []*node.VList{
		widgetBox(&Widget{Field: &Field{Name: "text"}}),
		widgetBox(&Widget{Field: &Field{Name: "on", Type: FieldCheckbox, Value: "Yes"}, State: "Yes"}),
		widgetBox(&Widget{Field: &Field{Name: "off", Type: FieldCheckbox}, State: "Yes"}),
	}
	out, err := formPDF(t, FormatPDFX4, boxes)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "/Widget") || strings.Contains(out, "/AcroForm") {
		t.Error("PDF/X file has form fields")
	}
	if got := strings.Count(pageContent(t, out), " re f"); got != 2 {
		t.Errorf("%d fields painted on the page, want the text field and the checked box", got)
	}
}

// A field in a line of text leaves the marked content around it and has none
// in its appearance.
func TestFormFieldMarkedContent(t *testing.T) {
	para := &StructureElement{Role: "P"}
	out := opacityPDFWith(t, FormatPDFUA, func(*PDFDocument) *node.VList {
		before, after := node.NewRule(), node.NewRule()
		before.Width, before.Height = bag.MustSP("5pt"), bag.MustSP("5pt")
		after.Width, after.Height = bag.MustSP("6pt"), bag.MustSP("5pt")
		field := widgetBox(&Widget{Field: &Field{Name: "a", Tooltip: "A"}})
		node.InsertAfter(before, before, field)
		node.InsertAfter(before, field, after)
		vl := node.Vpack(node.Hpack(before))
		vl.Attributes = node.H{"tag": para}
		return vl
	})
	ap := objectByNumber(t, out, objectRefs(entry(formFields(t, out)[0], "N"))[0])
	if strings.Contains(ap, "BDC") || strings.Contains(ap, "/Artifact") || strings.Contains(ap, "StructParents") {
		t.Errorf("appearance has marked content of the document:\n%s", ap)
	}
	content := pageContent(t, out)
	if open, closed := strings.Count(content, "BDC")+strings.Count(content, "BMC"), strings.Count(content, "EMC"); open != closed || open == 0 {
		t.Errorf("%d sequences opened, %d closed:\n%s", open, closed, content)
	}
}

func TestNoFormWithoutFields(t *testing.T) {
	vl := widgetBox(nil)
	vl.Attributes = nil
	if out := mustFormPDF(t, []*node.VList{vl}); strings.Contains(out, "AcroForm") {
		t.Error("document without fields has a form")
	}
}

func TestRadioButtons(t *testing.T) {
	size := &Field{Name: "size", Type: FieldRadio, Value: "m", Flags: FieldRequired}
	out := mustFormPDF(t, []*node.VList{
		widgetBox(&Widget{Field: size, State: "s"}),
		widgetBox(&Widget{Field: size, State: "m", Description: "Medium"}),
		// A group with one button is not merged with it.
		widgetBox(&Widget{Field: &Field{Name: "single", Type: FieldRadio}, State: "x"}),
	})
	fields := formFields(t, out)
	if len(fields) != 2 {
		t.Fatalf("%d fields, want 2", len(fields))
	}
	// Required, NoToggleToOff and Radio.
	expectEntries(t, fields[0], map[string]string{"FT": "/Btn", "V": "/m", "DV": "/m", "Ff": "49154", "Subtype": ""})
	expectEntries(t, fields[1], map[string]string{"FT": "/Btn", "V": "/Off", "Ff": "49152", "Subtype": ""})
	kids := objectRefs(entry(fields[0], "Kids"))
	if len(kids) != 2 || len(objectRefs(entry(fields[1], "Kids"))) != 1 {
		t.Fatalf("wrong number of buttons in\n%s\n%s", fields[0], fields[1])
	}
	expectEntries(t, objectByNumber(t, out, kids[0]), map[string]string{"AS": "/Off", "T": "", "V": "", "CA": "(l)"})
	expectEntries(t, objectByNumber(t, out, kids[1]), map[string]string{"AS": "/m", "T": "", "V": "", "Contents": "(Medium)"})
}

// A button that is on two pages is selected on both.
func TestRadioButtonsInUnison(t *testing.T) {
	vl := widgetBox(&Widget{Field: &Field{Name: "a", Type: FieldRadio}, State: "x"})
	out := mustFormPDF(t, []*node.VList{vl}, []*node.VList{vl})
	expectEntries(t, formFields(t, out)[0], map[string]string{"Ff": "33603584"})
}

func TestChoiceFields(t *testing.T) {
	options := []FieldOption{{Value: "de", Label: "Germany"}, {Value: "Ω"}, {Value: "at", Label: "Austria"}}
	field := func(ft FieldType, f Field) *node.VList {
		f.Type, f.Options = ft, options
		return widgetBox(&Widget{Field: &f})
	}
	out := mustFormPDF(t, []*node.VList{
		field(FieldDropdown, Field{Name: "dropdown", Value: "at", Flags: FieldEditable}),
		field(FieldList, Field{Name: "list", Value: "at"}),
		field(FieldList, Field{Name: "multi", Values: []string{"at", "de"}, Flags: FieldMultiSelect}),
		field(FieldDropdown, Field{Name: "none"}),
	})
	fields := formFields(t, out)
	if len(fields) != 4 {
		t.Fatalf("%d fields, want 4", len(fields))
	}
	opt := `[ [ (de) (Germany) ] (\376\377\003\251) [ (at) (Austria) ] ]`
	expectEntries(t, fields[0], map[string]string{"FT": "/Ch", "Opt": opt, "V": "(at)", "DV": "(at)", "Ff": "393216", "I": ""})
	expectEntries(t, fields[1], map[string]string{"FT": "/Ch", "Opt": opt, "V": "(at)", "Ff": "", "I": "[ 2 ]"})
	expectEntries(t, fields[2], map[string]string{"V": "[ (at) (de) ]", "Ff": "2097152", "I": "[ 0 2 ]"})
	expectEntries(t, fields[3], map[string]string{"V": "", "DV": "", "Ff": "131072"})
}

// In PDF/UA the widget is the content of a Form element in the element around
// the field, at its place in the reading order.
func TestFormFieldStructure(t *testing.T) {
	for _, tc := range []struct {
		format Format
		ns     bool
	}{{FormatPDFUA, false}, {FormatPDFUA2, true}} {
		para := &StructureElement{Role: "P"}
		out := opacityPDFWith(t, tc.format, func(*PDFDocument) *node.VList {
			field := widgetBox(&Widget{Field: &Field{Name: "a", Tooltip: "A"}})
			before, after := node.NewRule(), node.NewRule()
			before.Width, before.Height = bag.MustSP("5pt"), bag.MustSP("5pt")
			after.Width, after.Height = bag.MustSP("6pt"), bag.MustSP("5pt")
			node.InsertAfter(before, before, field)
			node.InsertAfter(before, field, after)
			vl := node.Vpack(node.Hpack(before))
			vl.Attributes = node.H{"tag": para}
			return vl
		})
		se := pdfObject(t, out, "/S /Form")
		if got := strings.Contains(se, "/NS "); got != tc.ns {
			t.Errorf("Form element has a namespace: %v, want %v", got, tc.ns)
		}
		widget := objectRefs(entry(out, "Fields"))[0]
		if want := "<< /Type /OBJR /Obj " + widget + " 0 R"; !strings.Contains(se, want) {
			t.Errorf("Form element does not refer to widget %s:\n%s", widget, se)
		}
		if entry(objectByNumber(t, out, widget), "StructParent") == "" {
			t.Error("widget has no /StructParent")
		}
		contents := ""
		if tc.format.IsPDFUA2() {
			contents = "(A)"
		}
		expectEntries(t, objectByNumber(t, out, widget), map[string]string{"Contents": contents})
		// Text before the field, the field, text after it.
		if k := entry(pdfObject(t, out, "/S /P\n"), "K"); !regexp.MustCompile(`^\[ << /Type /MCR .*? >> \d+ 0 R << /Type /MCR .*? >> \]$`).MatchString(k) {
			t.Errorf("wrong reading order in the paragraph: %s", k)
		}
	}
}

func TestFormFieldPDFUANeedsTooltip(t *testing.T) {
	_, err := formPDF(t, FormatPDFUA, []*node.VList{widgetBox(&Widget{Field: &Field{Name: "a"}})})
	if err == nil || !strings.Contains(err.Error(), "tooltip") {
		t.Errorf("error %v, want one about the tooltip", err)
	}
}

// The appearance does not inherit the font of the text around the field, so it
// has to set its own, even if that is the same. The text after the field goes
// on with the font of the page.
func TestFormFieldTextState(t *testing.T) {
	out := opacityPDFWith(t, FormatPDF, func(d *PDFDocument) *node.VList {
		face, err := d.LoadFace("../../qa/fonts/upem/fonts/CrimsonPro-Regular.ttf", 0)
		if err != nil {
			t.Fatal(err)
		}
		fnt := font.NewFont(face, bag.MustSP("10pt"))
		line := func(nodes ...node.Node) *node.HList {
			var head node.Node
			for _, n := range nodes {
				head = node.InsertAfter(head, node.Tail(head), n)
			}
			return node.Hpack(head)
		}
		field := node.Vpack(line(glyphs(fnt, "B")...))
		field.Attributes = node.H{FormField: &Widget{Field: &Field{Name: "a", Value: "B", Face: face}}}
		nodes := append(glyphs(fnt, "A"), field)
		return node.Vpack(line(append(nodes, glyphs(fnt, "C")...)...))
	})
	ap := objectByNumber(t, out, objectRefs(entry(formFields(t, out)[0], "N"))[0])
	if !regexp.MustCompile(`/F\d+ 10 Tf`).MatchString(ap) {
		t.Errorf("appearance does not set a font:\n%s", ap)
	}
	if got := len(shownGlyphs(ap)); got != 1 {
		t.Errorf("appearance shows %d glyphs, want 1", got)
	}
	if content := pageContent(t, out); len(shownGlyphs(content)) != 2 {
		t.Errorf("page does not show the two glyphs around the field:\n%s", content)
	}
}
