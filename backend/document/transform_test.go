package document

import (
	"bytes"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// withTransform gives vl the Transform matrix (CSS a b c d e f) around the
// origin ox, oy from its top left corner.
func withTransform(vl *node.VList, matrix [6]float64, ox, oy string) *node.VList {
	if vl.Attributes == nil {
		vl.Attributes = node.H{}
	}
	vl.Attributes[Transform] = BoxTransform{Matrix: matrix, OriginX: bag.MustSP(ox), OriginY: bag.MustSP(oy)}
	return vl
}

// rotate90 is the CSS rotate(90deg), clockwise on the page.
var rotate90 = [6]float64{0, 1, -1, 0, 0, 0}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// CSS has y growing downward: rotate(90deg) turns a point right of the
// origin below it, translate(10pt, 20pt) moves down by 20pt.
func TestBoxTransformPDFMatrix(t *testing.T) {
	x, top := bag.MustSP("100pt"), bag.MustSP("500pt")
	m := BoxTransform{Matrix: rotate90}.pdfMatrix(x, top)
	if gx, gy := m.apply(110, 500); !near(gx, 100) || !near(gy, 490) {
		t.Errorf("rotate(90deg) moves (110, 500) to (%g, %g), want (100, 490)", gx, gy)
	}
	m = BoxTransform{Matrix: [6]float64{1, 0, 0, 1, 10, 20}}.pdfMatrix(x, top)
	if gx, gy := m.apply(100, 500); !near(gx, 110) || !near(gy, 480) {
		t.Errorf("translate(10pt, 20pt) moves (100, 500) to (%g, %g), want (110, 480)", gx, gy)
	}
	// scale(2) around the center of a 20pt by 10pt box keeps the center.
	m = BoxTransform{Matrix: [6]float64{2, 0, 0, 2, 0, 0}, OriginX: bag.MustSP("10pt"), OriginY: bag.MustSP("5pt")}.pdfMatrix(x, top)
	if gx, gy := m.apply(110, 495); !near(gx, 110) || !near(gy, 495) {
		t.Errorf("scale(2) moves the origin (110, 495) to (%g, %g)", gx, gy)
	}
	if gx, gy := m.apply(100, 500); !near(gx, 90) || !near(gy, 505) {
		t.Errorf("scale(2) moves the corner (100, 500) to (%g, %g), want (90, 505)", gx, gy)
	}
}

func TestAffineInverse(t *testing.T) {
	m := affine{0.8, 0.6, -0.6, 0.8, 12, -7}
	inv, ok := m.inverse()
	if !ok {
		t.Fatal("no inverse")
	}
	if p := m.then(inv); !p.isIdentity() {
		t.Errorf("m then its inverse is %v", p)
	}
	if _, ok := (affine{0, 0, 0, 0, 1, 1}).inverse(); ok {
		t.Error("a singular matrix has an inverse")
	}
}

// cmOperands returns the operands of the first "q ... cm" that is not the
// placement of a rule ("1 0 0 1 x y cm") in stream.
func cmOperands(t *testing.T, stream string) string {
	t.Helper()
	for _, m := range regexp.MustCompile(`q ((?:\S+ ){6})cm\n`).FindAllStringSubmatch(stream, -1) {
		if !strings.HasPrefix(m[1], "1 0 0 1 ") {
			return strings.TrimSpace(m[1])
		}
	}
	t.Fatalf("no transformation in\n%s", stream)
	return ""
}

// checkNesting fails if q/Q and the marked-content operators of stream do not
// nest.
func checkNesting(t *testing.T, stream string) {
	t.Helper()
	var stack []string
	for _, line := range strings.Split(stream, "\n") {
		for _, tok := range strings.Fields(line) {
			switch tok {
			case "q", "BDC", "BMC":
				kind := "q"
				if tok != "q" {
					kind = "mc"
				}
				stack = append(stack, kind)
			case "Q", "EMC":
				kind := "q"
				if tok == "EMC" {
					kind = "mc"
				}
				if len(stack) == 0 || stack[len(stack)-1] != kind {
					t.Fatalf("%s closes %v in\n%s", tok, stack, stream)
				}
				stack = stack[:len(stack)-1]
			}
		}
	}
	if len(stack) > 0 {
		t.Fatalf("left open: %v in\n%s", stack, stream)
	}
}

// The box is painted between "q m cm" and "Q", its siblings outside.
func TestTransformWrapsBox(t *testing.T) {
	box := withTransform(ruleOfWidth("2cm"), rotate90, "0pt", "0pt")
	page := pageContent(t, opacityPDF(t, FormatPDF, vbox(ruleOfWidth("1cm"), box, ruleOfWidth("3cm"))))
	cm := cmOperands(t, page)
	start := strings.Index(page, "q "+cm+" cm")
	end := start + strings.Index(page[start:], "\nQ\n")
	at, _ := fillPos(t, page, "2cm")
	if at < start || at > end {
		t.Errorf("the 2cm fill is not inside the transformation:\n%s", page)
	}
	for _, wd := range []string{"1cm", "3cm"} {
		if at, _ := fillPos(t, page, wd); at > start && at < end {
			t.Errorf("the %s fill is inside the transformation:\n%s", wd, page)
		}
	}
	if !strings.HasPrefix(cm, "0 -1 1 0 ") {
		t.Errorf("cm %s is not a clockwise quarter turn", cm)
	}
	checkNesting(t, page)
}

// A transformation that changes nothing writes nothing.
func TestTransformIdentity(t *testing.T) {
	box := withTransform(ruleOfWidth("2cm"), [6]float64{1, 0, 0, 1, 0, 0}, "1cm", "0pt")
	page := pageContent(t, opacityPDF(t, FormatPDF, vbox(box)))
	if regexp.MustCompile(`q (\S+ ){6}cm\n`).MatchString(page) {
		t.Errorf("an identity writes a cm:\n%s", page)
	}
}

// pdfRect returns the numbers of the first /Rect in out.
func pdfRect(t *testing.T, out string) [4]float64 {
	t.Helper()
	m := regexp.MustCompile(`/Rect\s*\[\s*(\S+)\s+(\S+)\s+(\S+)\s+(\S+)\s*\]`).FindStringSubmatch(out)
	if m == nil {
		t.Fatalf("no /Rect in\n%s", out)
	}
	var r [4]float64
	for i := range r {
		v, err := strconv.ParseFloat(m[i+1], 64)
		if err != nil {
			t.Fatal(err)
		}
		r[i] = v
	}
	return r
}

// A link in a turned box covers the bounding box of the turned rectangle.
func TestTransformLinkRect(t *testing.T) {
	link := node.NewStartStop()
	link.Action = node.ActionHyperlink
	link.Value = &Hyperlink{URI: "https://example.com"}
	r := node.NewRule()
	r.Width = bag.MustSP("2cm")
	r.Height = bag.MustSP("1cm")
	end := node.NewStartStop()
	end.StartNode = link
	node.InsertAfter(link, link, r)
	node.InsertAfter(link, r, end)
	box := withTransform(node.Vpack(node.Hpack(link)), rotate90, "0pt", "0pt")
	out := opacityPDF(t, FormatPDF, vbox(box))
	// Untransformed the link is 2cm..4cm by 19cm..20cm; turned clockwise
	// around the top left corner (2cm, 20cm) it is 1cm..2cm by 18cm..20cm.
	got := pdfRect(t, out)
	want := [4]float64{bag.MustSP("1cm").ToPT(), bag.MustSP("18cm").ToPT(), bag.MustSP("2cm").ToPT(), bag.MustSP("20cm").ToPT()}
	for i := range got {
		if math.Abs(got[i]-want[i]) > 0.01 {
			t.Fatalf("link /Rect %v, want %v", got, want)
		}
	}
}

// A node marked PaintLast inside the box is painted later, but turned as the
// box is.
func TestTransformPaintLast(t *testing.T) {
	box := withTransform(vbox(paintLast(ruleOfWidth("1cm")), ruleOfWidth("2cm")), rotate90, "0pt", "0pt")
	page := pageContent(t, opacityPDF(t, FormatPDF, vbox(box, ruleOfWidth("3cm"))))
	cm := cmOperands(t, page)
	if n := strings.Count(page, "q "+cm+" cm"); n != 2 {
		t.Fatalf("the transformation is written %d times, want 2 (box, deferred node):\n%s", n, page)
	}
	at, _ := fillPos(t, page, "1cm")
	before := page[:at]
	last := strings.LastIndex(before, "q "+cm+" cm")
	if strings.Contains(before[last:], "\nQ\n") {
		t.Errorf("the deferred 1cm fill is not inside the transformation:\n%s", page)
	}
	other, _ := fillPos(t, page, "2cm")
	if at < other {
		t.Errorf("the deferred fill is not painted last:\n%s", page)
	}
	checkNesting(t, page)
}

// A deferred node in a turned box inside a turned box is painted with both.
func TestTransformPaintLastNested(t *testing.T) {
	inner := withTransform(vbox(paintLast(ruleOfWidth("1cm"))), rotate90, "0pt", "0pt")
	outer := withTransform(vbox(inner, ruleOfWidth("2cm")), rotate90, "0pt", "0pt")
	page := pageContent(t, opacityPDF(t, FormatPDF, vbox(outer)))
	at, _ := fillPos(t, page, "1cm")
	// Two quarter turns are a half turn, which the deferred node gets in one
	// cm at the end of the page.
	m := regexp.MustCompile(`q (-1 0 0 -1 \S+ \S+) cm\n`).FindStringIndex(page)
	if m == nil || m[0] > at {
		t.Errorf("the deferred fill is not painted with a half turn:\n%s", page)
	}
	checkNesting(t, page)
}

// The marked-content sequences nest with q and Q: the sequence of a box with
// a tag of its own is inside, and one open around an untagged box closes
// before q and continues inside.
func TestTransformMarkedContent(t *testing.T) {
	t.Run("tagged box", func(t *testing.T) {
		p := &StructureElement{Role: "Figure"}
		box := withTransform(ruleOfWidth("2cm"), rotate90, "0pt", "0pt")
		box.Attributes["tag"] = p
		page := pageContent(t, opacityPDF(t, FormatPDFUA, vbox(box)))
		checkNesting(t, page)
		q := strings.Index(page, "q 0 -1 1 0 ")
		bdc := strings.Index(page, "/Figure <</MCID 0>> BDC")
		if q < 0 || bdc < q {
			t.Errorf("the sequence of the box does not open inside q:\n%s", page)
		}
		// Turned clockwise around (2cm, 20cm), the 2cm by 1cm box covers
		// 1cm..2cm by 18cm..20cm.
		want := [4]float64{bag.MustSP("1cm").ToPT(), bag.MustSP("18cm").ToPT(), bag.MustSP("2cm").ToPT(), bag.MustSP("20cm").ToPT()}
		for i := range want {
			if math.Abs(p.BBox[i]-want[i]) > 0.01 {
				t.Fatalf("Figure BBox %v, want %v", p.BBox, want)
			}
		}
	})
	t.Run("untagged box in a tagged one", func(t *testing.T) {
		p := &StructureElement{Role: "P"}
		box := withTransform(ruleOfWidth("2cm"), rotate90, "0pt", "0pt")
		outer := vbox(ruleOfWidth("1cm"), box, ruleOfWidth("3cm"))
		outer.Attributes = node.H{"tag": p}
		page := pageContent(t, opacityPDF(t, FormatPDFUA, vbox(outer)))
		checkNesting(t, page)
		if n := strings.Count(page, "/P <<"); n != 3 {
			t.Errorf("the P has %d sequences, want 3 (before, inside, after the box):\n%s", n, page)
		}
	})
}

// Opacity and transformation together: the form of the group holds the
// transformation.
func TestTransformWithOpacity(t *testing.T) {
	box := withTransform(withOpacity(ruleOfWidth("2cm"), 0.5), rotate90, "0pt", "0pt")
	out := opacityPDF(t, FormatPDF, vbox(box))
	page := pageContent(t, out)
	if !strings.Contains(page, "/FmOp1 Do Q") {
		t.Fatalf("no opacity group:\n%s", page)
	}
	form := pdfObject(t, out, "/Subtype /Form")
	if !strings.Contains(form, "q 0 -1 1 0 ") {
		t.Errorf("the form has no transformation:\n%s", form)
	}
	checkNesting(t, page)
}

// An image with a Transform, in a line and in a vertical list, is drawn
// inside the transformation around its own top left corner.
func TestTransformImage(t *testing.T) {
	for _, l := range layouts {
		t.Run(l.name, func(t *testing.T) {
			var buf bytes.Buffer
			d := NewDocument(&buf)
			img := pngImage(t, d, 2, 1, 40, 20)
			img.Attributes = node.H{Transform: BoxTransform{Matrix: rotate90}}
			stream := imageStream(t, d, &buf, img, l.inLine)
			cm := cmOperands(t, stream)
			start := strings.Index(stream, "q "+cm+" cm")
			draw := strings.Index(stream, drawing(t, stream))
			if draw < start || !strings.Contains(stream[draw:], "\nQ\n") {
				t.Errorf("the image is not drawn inside the transformation:\n%s", stream)
			}
			// The top left corner of the image is at 2cm, 20cm in both
			// layouts; turning around it keeps it there.
			m := regexp.MustCompile(`\S+`).FindAllString(cm, -1)
			e, _ := strconv.ParseFloat(m[4], 64)
			f, _ := strconv.ParseFloat(m[5], 64)
			x, y := bag.MustSP("2cm").ToPT(), bag.MustSP("20cm").ToPT()
			if gx, gy := (affine{0, -1, 1, 0, e, f}).apply(x, y); math.Abs(gx-x) > 0.01 || math.Abs(gy-y) > 0.01 {
				t.Errorf("the corner moves to %g, %g, cm %s", gx, gy, cm)
			}
			checkNesting(t, stream)
		})
	}
}

// A form field in a turned box gets the bounding box of the turned rectangle
// and an appearance with the turn as its /Matrix.
func TestTransformWidget(t *testing.T) {
	box := widgetBox(&Widget{Field: &Field{Name: "name"}})
	withTransform(box, rotate90, "0pt", "0pt")
	out := mustFormPDF(t, []*node.VList{box})
	fields := formFields(t, out)
	// 40pt × 12pt at 100pt, 700pt, turned clockwise around that corner.
	if got := entry(fields[0], "Rect"); got != "[88 660 100 700]" {
		t.Errorf("/Rect %s, want [88 660 100 700]", got)
	}
	ap := objectByNumber(t, out, objectRefs(entry(fields[0], "N"))[0])
	if got := entry(ap, "Matrix"); got != "[0 -1 1 0 0 0]" {
		t.Errorf("appearance /Matrix %q, want [0 -1 1 0 0 0]", got)
	}
}
