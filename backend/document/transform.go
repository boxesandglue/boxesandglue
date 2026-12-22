package document

import (
	"math"
	"strconv"
	"strings"

	pdf "github.com/boxesandglue/baseline-pdf"
	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// Transform is the attribute key of a VList or an Image that is painted with
// a 2D transformation, the value a BoxTransform. The transformation is purely
// visual: the box keeps its place and size in its list, and the transformed
// content may overlap its neighbors. It is written as "q ... cm ... Q" around
// the box, so text stays text. Link and form field rectangles and the BBox of
// a Figure inside the box become the bounding box of the transformed
// rectangle.
const Transform = "transform"

// BoxTransform is the transformation of a box, see Transform.
type BoxTransform struct {
	// Matrix holds a, b, c, d, e and f of the CSS function matrix(): a
	// point (x, y) of the box moves to (a·x + c·y + e, b·x + d·y + f),
	// relative to the origin, with y growing downward as in CSS. e and f
	// are in PDF points.
	Matrix [6]float64
	// OriginX and OriginY are the origin of the transformation, measured
	// from the top left corner of the box, OriginY downward.
	OriginX, OriginY bag.ScaledPoint
}

// affine is a 2D transformation in PDF points as the operands of the cm
// operator: a point (x, y) becomes (a·x + c·y + e, b·x + d·y + f).
type affine [6]float64

var identity = affine{1, 0, 0, 1, 0, 0}

// then returns the transformation that applies m first and n afterwards, the
// CTM after "m cm" on a CTM of n.
func (m affine) then(n affine) affine {
	return affine{
		m[0]*n[0] + m[1]*n[2],
		m[0]*n[1] + m[1]*n[3],
		m[2]*n[0] + m[3]*n[2],
		m[2]*n[1] + m[3]*n[3],
		m[4]*n[0] + m[5]*n[2] + n[4],
		m[4]*n[1] + m[5]*n[3] + n[5],
	}
}

// inverse returns the transformation that undoes m, or false if m is
// singular, for example a scale by 0.
func (m affine) inverse() (affine, bool) {
	det := m[0]*m[3] - m[1]*m[2]
	if math.Abs(det) < 1e-12 {
		return affine{}, false
	}
	a, b, c, d := m[3]/det, -m[1]/det, -m[2]/det, m[0]/det
	return affine{a, b, c, d, -(m[4]*a + m[5]*c), -(m[4]*b + m[5]*d)}, true
}

// apply returns the point (x, y), in PDF points, transformed by m.
func (m affine) apply(x, y float64) (float64, float64) {
	return m[0]*x + m[2]*y + m[4], m[1]*x + m[3]*y + m[5]
}

// isIdentity reports whether m changes nothing, up to rounding.
func (m affine) isIdentity() bool {
	for i, v := range m {
		if math.Abs(v-identity[i]) > 1e-9 {
			return false
		}
	}
	return true
}

// rect returns the bounding box of rect, llx lly urx ury in PDF points,
// transformed by m.
func (m affine) rect(rect [4]float64) [4]float64 {
	x0, y0 := m.apply(rect[0], rect[1])
	x1, y1 := m.apply(rect[2], rect[1])
	x2, y2 := m.apply(rect[2], rect[3])
	x3, y3 := m.apply(rect[0], rect[3])
	return [4]float64{
		min(x0, x1, x2, x3), min(y0, y1, y2, y3),
		max(x0, x1, x2, x3), max(y0, y1, y2, y3),
	}
}

// String returns the six operands of cm.
func (m affine) String() string {
	parts := make([]string, 6)
	for i, v := range m {
		v = math.Round(v*1e6) / 1e6
		if v == 0 {
			v = 0 // no -0
		}
		parts[i] = strconv.FormatFloat(v, 'f', -1, 64)
	}
	return strings.Join(parts, " ")
}

// pdfMatrix returns the transformation t in page coordinates for a box whose
// top left corner is at x, top. CSS has y growing downward, PDF upward, so
// the matrix is mirrored at the x axis on both sides, and it is moved to the
// origin and back.
func (t BoxTransform) pdfMatrix(x, top bag.ScaledPoint) affine {
	a, b, c, d, e, f := t.Matrix[0], -t.Matrix[1], -t.Matrix[2], t.Matrix[3], t.Matrix[4], -t.Matrix[5]
	ox := (x + t.OriginX).ToPT()
	oy := (top - t.OriginY).ToPT()
	return affine{a, b, c, d, e + ox - a*ox - c*oy, f + oy - b*ox - d*oy}
}

// boxTransform returns the Transform in attrs, if there is one that changes
// anything.
func boxTransform(attrs node.H) (BoxTransform, bool) {
	if attrs == nil {
		return BoxTransform{}, false
	}
	t, ok := attrs[Transform].(BoxTransform)
	if !ok || affine(t.Matrix).isIdentity() {
		return BoxTransform{}, false
	}
	return t, true
}

// currentCTM returns the transformation of the boxes around the current
// position, relative to the page.
func (oc *objectContext) currentCTM() affine {
	if oc.ctm == nil {
		return identity
	}
	return *oc.ctm
}

// pageRect returns rect, llx lly urx ury in the coordinates of the content
// being painted, as the bounding box on the page, for an annotation or the
// BBox of a structure element.
func (oc *objectContext) pageRect(rect [4]float64) [4]float64 {
	if oc.ctm == nil {
		return rect
	}
	return oc.ctm.rect(rect)
}

// pagePoint returns the point x, y of the content being painted on the page,
// in PDF points, for a destination.
func (oc *objectContext) pagePoint(x, y bag.ScaledPoint) (float64, float64) {
	if oc.ctm == nil {
		return x.ToPT(), y.ToPT()
	}
	return oc.ctm.apply(x.ToPT(), y.ToPT())
}

// textCache is what the objectContext knows about the graphics state that Q
// throws away.
type textCache struct {
	text             textState
	currentTmY       bag.ScaledPoint
	currentTmYValid  bool
	currentSlant     float64
	textTransparency float64
}

func (oc *objectContext) saveTextCache() textCache {
	return textCache{oc.text, oc.currentTmY, oc.currentTmYValid, oc.currentSlant, oc.textTransparency}
}

func (oc *objectContext) restoreTextCache(c textCache) {
	oc.text, oc.currentTmY, oc.currentTmYValid, oc.currentSlant, oc.textTransparency = c.text, c.currentTmY, c.currentTmYValid, c.currentSlant, c.textTransparency
}

// withMatrix calls paint between "q m cm" and "Q", with oc.ctm the
// transformation of the page content inside. paint must leave the text mode
// and close what it opens.
func (oc *objectContext) withMatrix(m affine, paint func()) {
	saved := oc.saveTextCache()
	savedCTM := oc.ctm
	ctm := m.then(oc.currentCTM())
	oc.ctm = &ctm
	oc.newline()
	oc.writef("q %s cm\n", m)
	paint()
	oc.gotoTextMode(ScopePage)
	oc.newline()
	oc.rawf("Q\n")
	oc.ctm = savedCTM
	oc.restoreTextCache(saved)
}

// paintTransformed calls paint, which paints the box with the attributes
// attrs whose top left corner is at x, top, with the Transform of the box, if
// it has one. ownMarking tells that paint opens a marked-content sequence of
// its own.
//
// The sequence of a structure element that is open around the box closes
// before "q" and continues inside, and the other way round at "Q", so that
// the two nest. The nodes marked PaintLast inside the box remember the
// transformation, see paintDeferred.
func (oc *objectContext) paintTransformed(attrs node.H, x, top bag.ScaledPoint, ownMarking bool, paint func()) {
	t, ok := boxTransform(attrs)
	if !ok {
		paint()
		return
	}
	oc.gotoTextMode(ScopePage)
	parent := oc.interruptRun()
	inner := parent
	if ownMarking {
		inner = nil
	}
	oc.withMatrix(t.pdfMatrix(x, top), func() {
		oc.resumeRun(inner)
		paint()
		oc.gotoTextMode(ScopePage)
		if inner != nil {
			oc.endRun(inner, true)
		}
		oc.run, oc.pending = nil, nil
	})
	oc.resumeRun(parent)
}

// paintDeferredTransformed calls paint, which paints the deferred node df,
// with the transformation of the boxes it sat in, relative to the one in
// effect now.
func (oc *objectContext) paintDeferredTransformed(df deferredPaint, paint func()) {
	want := identity
	if df.ctm != nil {
		want = *df.ctm
	}
	have := oc.currentCTM()
	inv, ok := have.inverse()
	if !ok {
		// Inside a box scaled to nothing, nothing shows anyway.
		paint()
		return
	}
	rel := want.then(inv)
	if rel.isIdentity() {
		paint()
		return
	}
	oc.gotoTextMode(ScopePage)
	oc.withMatrix(rel, paint)
}

// paintBox calls paint, which paints v with its top left corner at x, top,
// with the Opacity and the Transform of v. The transformation is inside the
// group of the opacity.
func (oc *objectContext) paintBox(v *node.VList, x, top bag.ScaledPoint, paint func()) {
	oc.paintGroup(v, func() {
		oc.paintTransformed(v.Attributes, x, top, hasOwnMarking(v), paint)
	})
}

// setAppearanceMatrix gives form, the appearance of a widget, the /Matrix of
// ctm without its translation, if ctm turns, scales or skews.
func setAppearanceMatrix(form *pdf.Form, ctm affine) {
	m := affine{ctm[0], ctm[1], ctm[2], ctm[3], 0, 0}
	if m.isIdentity() {
		return
	}
	if form.Dict == nil {
		form.Dict = pdf.Dict{}
	}
	form.Dict["Matrix"] = "[" + m.String() + "]"
}
