package svgreader

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// TextRenderer is implemented by external text shapers (e.g. textshape) to
// render SVG <text> elements into PDF operators. If nil, text elements are
// skipped.
type TextRenderer interface {
	// RenderText returns PDF operators to render text at the given position.
	// fontSize is in PDF points. textAnchor is "start", "middle", or "end".
	// The returned string is inserted into the content stream as-is. If
	// fill.IsNone is set, the color is already selected.
	RenderText(text string, x, y, fontSize float64, fontFamily, fontWeight, fontStyle, textAnchor string, fill Color) string
}

// ShadingRegistrar is implemented by callers (e.g. boxesandglue) to make a
// gradient available as a PDF Pattern resource. RegisterShading is invoked
// once per gradient fill encountered during rendering; it returns the
// resource name (without leading slash) that the renderer then writes as
// "/<name> scn" into the content stream. The same gradient may be
// registered multiple times — implementations may dedupe, but the renderer
// does not require it.
type ShadingRegistrar interface {
	RegisterShading(req ShadingRequest) string
}

// ShadingRequest is the data the registrar needs to materialise a PDF
// shading-pattern object. CTM is the renderer's current transformation
// matrix at the point of fill; gradients use it together with their own
// GradientTransform to build the pattern-to-page mapping. For a gradient in
// objectBoundingBox units it includes the bounding box of the shape.
type ShadingRequest struct {
	Gradient *Gradient
	CTM      Matrix
}

// OpacityRegistrar is implemented by callers to make transparency available.
// A constant alpha is a graphics state, and the opacity of a group needs a
// Form XObject with a transparency group, which the renderer cannot write on
// its own. All names come without a leading slash.
//
// BeginGroup and EndGroup nest. What RegisterAlpha and a ShadingRegistrar get
// between them belongs to the resources of that group. In a group the CTM of a
// ShadingRequest is relative to the group: a pattern matrix maps to the
// coordinates of the form that uses the pattern.
type OpacityRegistrar interface {
	// RegisterAlpha returns the name of a graphics state with these alpha
	// values for filling and stroking, both in 0..1. An empty name paints
	// opaque.
	RegisterAlpha(fill, stroke float64) string
	// BeginGroup starts a group. On false there is no EndGroup and the
	// content is painted without the group, which is what a host does for a
	// format that forbids transparency.
	BeginGroup() bool
	// EndGroup ends a group and returns the name of the form for its
	// content. bbox is lower left x, lower left y, upper right x, upper
	// right y in the coordinates of the content.
	EndGroup(content string, bbox [4]float64) string
	// RegisterGradientMask returns the name of a graphics state with a soft
	// mask for a gradient whose stops differ in opacity. An empty name
	// paints the gradient opaque.
	RegisterGradientMask(mask GradientMask) string
}

// GradientMask asks for a soft mask with the opacity of the stops of Gradient.
// The coordinates of a soft mask are those at the time its graphics state is
// set, so the gradient needs no CTM here, unlike a ShadingRequest. Matrix takes
// the gradient to these coordinates: the bounding box of the shape for
// objectBoundingBox units, else the identity. It goes before GradientTransform,
// as the CTM of a ShadingRequest does. BBox is lower left x, lower left y,
// upper right x, upper right y in these coordinates and covers the viewport.
type GradientMask struct {
	Gradient *Gradient
	Matrix   Matrix
	Opacity  float64 // applies to all stops, for fill-opacity and the like
	BBox     [4]float64
}

// HostColor is a color from the host document, ready for the content stream.
type HostColor struct {
	// Fill and Stroke are the PDF operators that select the color. Any
	// resource they need is the business of the host. They hold no alpha
	// value, and their graphics state ends with the shape.
	Fill, Stroke string
	Alpha        float64 // alpha value of the color
}

// RenderOptions controls PDF rendering.
type RenderOptions struct {
	// Width and Height specify the output size in PDF points.
	// If zero, the SVG's own dimensions are used (Document.Width and Height).
	Width, Height float64

	// TextRenderer handles <text> elements. If nil, text is skipped.
	TextRenderer TextRenderer

	// ShadingRegistrar, if non-nil, receives gradient fills and returns the
	// page-resource name the renderer should use in the content stream.
	// When nil, gradient fills degrade to the first stop's flat color (or
	// to "no fill" when the gradient has no stops).
	ShadingRegistrar ShadingRegistrar

	// OpacityRegistrar, if non-nil, receives the alpha values and the groups
	// of the drawing. When nil, everything is painted opaque.
	OpacityRegistrar OpacityRegistrar

	// ResolveColor, if non-nil, is asked first for every color of a fill or a
	// stroke, so that the host can bring in the colors of its document. It
	// answers false for a color that it leaves to the renderer. The stops of
	// a gradient do not get here, as a shading needs numbers in RGB.
	ResolveColor func(value string) (HostColor, bool)

	// CurrentColor, if non-nil, is the color that currentColor stands for
	// where the drawing sets no color property of its own: for an inline svg
	// in HTML the CSS color of the svg element, so that an icon takes the
	// color of the text around it. When nil, currentColor is black.
	CurrentColor *HostColor

	// Warn, if non-nil, receives a message for what the drawing asks for and
	// the renderer cannot do. Each message comes once per rendering.
	Warn func(message string)
}

// RenderPDF renders the SVG document as a PDF content stream.
// The width and height specify the desired output size in PDF points.
// If both are zero, the SVG dimensions are used as-is.
func (doc *Document) RenderPDF(opts RenderOptions) string {
	r := &renderer{
		doc:         doc,
		opts:        opts,
		buf:         &strings.Builder{},
		formInverse: Identity(),
		elemOpacity: 1,
	}
	return r.render()
}

// renderer holds state during PDF rendering.
type renderer struct {
	doc  *Document
	opts RenderOptions
	buf  *strings.Builder
	// ctmStack mirrors the PDF graphics state stack. Each pushQ() copies
	// the top onto the stack; popQ() drops the top. The top is always
	// the current CTM. Needed because PDF Pattern matrices map to the
	// default coordinate space (page coords), so a gradient fill applied
	// to a path with a nested transform must bake the surrounding CTM
	// into the pattern matrix.
	ctmStack []Matrix
	// formInverse takes a CTM to the coordinates of the current form.
	formInverse Matrix
	// viewport is the visible area in the coordinates of the root: the
	// BBox of a form must not cut off anything that can be seen.
	viewport [4]float64
	// elemOpacity is the opacity of the current shape if a constant alpha
	// can stand in for it.
	elemOpacity float64
	// only restricts the painting to one part of a shape.
	only paintPart
	// warned holds the messages that Warn has received.
	warned map[string]bool
}

// paintPart selects what a shape paints.
type paintPart int

const (
	paintAll paintPart = iota
	paintFill
	paintStroke
)

// pushQ saves the graphics state and duplicates the current CTM onto the
// stack so subsequent transforms accumulate into a new top.
func (r *renderer) pushQ() {
	r.emit("q")
	var top Matrix
	if n := len(r.ctmStack); n > 0 {
		top = r.ctmStack[n-1]
	} else {
		top = Identity()
	}
	r.ctmStack = append(r.ctmStack, top)
}

// popQ restores the graphics state and drops the matching CTM frame.
func (r *renderer) popQ() {
	r.emit("Q")
	if n := len(r.ctmStack); n > 0 {
		r.ctmStack = r.ctmStack[:n-1]
	}
}

// applyTransform emits a cm operator and folds the transform into the
// current CTM frame. SVG-spec composition order: child = parent × local.
func (r *renderer) applyTransform(m Matrix) {
	r.emit(m.PDFOperator())
	if n := len(r.ctmStack); n > 0 {
		r.ctmStack[n-1] = r.ctmStack[n-1].Multiply(m)
	}
}

// currentCTM returns the active CTM (identity if the stack is empty).
func (r *renderer) currentCTM() Matrix {
	if n := len(r.ctmStack); n > 0 {
		return r.ctmStack[n-1]
	}
	return Identity()
}

// defaultStyle returns the SVG default style (black fill, no stroke).
func defaultStyle() resolvedStyle {
	return resolvedStyle{
		fill:             Color{0, 0, 0, false}, // black
		fillSet:          true,
		stroke:           Color{IsNone: true},
		strokeWidth:      1,
		fillOpacity:      1,
		strokeOpacity:    1,
		fillColorAlpha:   1,
		strokeColorAlpha: 1,
		opacity:          1,
		linecap:          0, // butt
		linejoin:         0, // miter
		fillRule:         "nonzero",
	}
}

// resolvedStyle holds computed style values for rendering.
type resolvedStyle struct {
	fill         Color
	fillSet      bool
	fillGradient *Gradient // set when fill="url(#id)" resolves
	// fillMatrix takes the coordinates of fillGradient to user space. It is
	// set by paintStyle, as it depends on the shape.
	fillMatrix Matrix
	stroke     Color
	strokeSet  bool
	// fillOperators and strokeOperators select a color of the host. They go
	// with the paint and win over fill and stroke.
	fillOperators   string
	strokeOperators string
	strokeWidth     float64
	fillOpacity     float64
	strokeOpacity   float64
	// fillColorAlpha and strokeColorAlpha are the alpha values of the paints
	// themselves, as in rgba(). They go with the paint: a new fill resets
	// the first one, while fill-opacity stays.
	fillColorAlpha   float64
	strokeColorAlpha float64
	opacity          float64 // not inherited, see mergeStyle
	linecap          int     // 0=butt, 1=round, 2=square
	linejoin         int     // 0=miter, 1=round, 2=bevel
	dashArray        []float64
	dashOffset       float64
	fillRule         string
	// color is the value of the color property, "" where the drawing sets
	// none and RenderOptions.CurrentColor applies.
	color string
	// fillCurrent and strokeCurrent tell that the paint is currentColor.
	// The keyword is inherited, not the color it stands for (CSS Color 4),
	// so a color property further down changes the paint.
	fillCurrent   bool
	strokeCurrent bool
}

// hasFillPaint reports whether the style produces any fill (flat color or
// gradient). Drives both applyStyle (which operator to emit) and
// emitPaintOp (whether the path should be filled at all).
//
// fill-opacity=0 makes the element invisible: a common SVG idiom for
// hit-target paths under an opaque graphic. Treating it as no-fill here
// keeps such paths out of the PDF, with or without an OpacityRegistrar.
func (s resolvedStyle) hasFillPaint() bool {
	if s.fillAlpha() == 0 {
		return false
	}
	return s.fillGradient != nil || !s.fill.IsNone
}

// hasStrokePaint is hasFillPaint for the stroke.
func (s resolvedStyle) hasStrokePaint() bool {
	return s.strokeAlpha() != 0 && !s.stroke.IsNone
}

func (s resolvedStyle) fillAlpha() float64 {
	alpha := s.fillOpacity * s.fillColorAlpha
	if s.fillGradient != nil {
		if opacity, uniform := s.fillGradient.uniformOpacity(); uniform {
			alpha *= opacity
		}
	}
	return alpha
}

// hasFillMask reports whether the fill is a gradient that needs a soft mask.
func (s resolvedStyle) hasFillMask() bool {
	if s.fillGradient == nil {
		return false
	}
	_, uniform := s.fillGradient.uniformOpacity()
	return !uniform
}

func (s resolvedStyle) strokeAlpha() float64 { return s.strokeOpacity * s.strokeColorAlpha }

func (r *renderer) render() string {
	width := r.opts.Width
	height := r.opts.Height
	if width == 0 {
		width = r.doc.Width
	}
	if height == 0 {
		height = r.doc.Height
	}

	vb := r.doc.ViewBox

	// An SVG without any size is drawn unclipped.
	r.viewport = [4]float64{-16383, -16383, 16383, 16383}
	if width > 0 && height > 0 {
		r.viewport = [4]float64{0, -height, width, 0}
	}

	// Save graphics state
	r.pushQ()

	// Coordinate transform: SVG (Y-down) → Rule-local (Y-up, origin at top)
	//
	// The Rule rendering context places origin at the top-left of the node,
	// with Y increasing upward. SVG has origin at top-left with Y increasing
	// downward. So we flip Y without an upward offset:
	//   SVG (0, 0)          → local (0, 0)       = top of rule
	//   SVG (0, viewBoxH)   → local (0, -height)  = bottom of rule
	if vb.Width > 0 && vb.Height > 0 {
		sx := width / vb.Width
		sy := height / vb.Height
		r.applyTransform(Matrix{sx, 0, 0, -sy, -vb.MinX * sx, vb.MinY * sy})
	} else {
		// No viewBox: a user unit is a pixel. Flip Y.
		r.applyTransform(Matrix{PointsPerUserUnit, 0, 0, -PointsPerUserUnit, 0, 0})
	}

	r.checkStyle(r.doc.style)
	style := r.mergeStyle(defaultStyle(), r.doc.style)
	for _, elem := range r.doc.Elements {
		r.renderElement(elem, style)
	}

	// Restore graphics state
	r.popQ()

	return r.buf.String()
}

// elementStyle returns the style attributes of elem.
func elementStyle(elem Element) StyleAttrs {
	switch e := elem.(type) {
	case Group:
		return e.Style
	case Path:
		return e.Style
	case Rect:
		return e.Style
	case Circle:
		return e.Style
	case Ellipse:
		return e.Style
	case Line:
		return e.Style
	case Polyline:
		return e.Style
	case Polygon:
		return e.Style
	case Text:
		return e.Style
	}
	return StyleAttrs{}
}

// renderElement draws elem with its opacity. Opacity applies to an element as
// a whole. For a single paint a constant alpha gives that result, but children
// that overlap, or a stroke that overlaps its fill, have to be composited first
// and need a group.
func (r *renderer) renderElement(elem Element, inherited resolvedStyle) {
	r.checkPaints(elem)
	style := r.mergeStyle(inherited, elementStyle(elem))
	if style.opacity == 0 {
		return
	}
	if style.opacity == 1 {
		r.drawParts(elem, inherited, style)
		return
	}
	_, isGroup := elem.(Group)
	if isGroup || (style.hasFillPaint() && style.hasStrokePaint()) {
		r.drawGroup(style.opacity, func() { r.drawParts(elem, inherited, style) })
		return
	}
	r.elemOpacity = style.opacity
	r.drawParts(elem, inherited, style)
	r.elemOpacity = 1
}

// drawParts draws elem. A soft mask applies to everything that is painted, so
// a stroke has to stay out of the one for its fill.
func (r *renderer) drawParts(elem Element, inherited, style resolvedStyle) {
	_, isGroup := elem.(Group)
	if isGroup || r.opts.OpacityRegistrar == nil || !style.hasFillMask() || !style.hasStrokePaint() {
		r.drawElement(elem, inherited)
		return
	}
	r.only = paintFill
	r.drawElement(elem, inherited)
	r.only = paintStroke
	r.drawElement(elem, inherited)
	r.only = paintAll
}

// warn hands message to the host once.
func (r *renderer) warn(message string) {
	if r.opts.Warn == nil || r.warned[message] {
		return
	}
	if r.warned == nil {
		r.warned = map[string]bool{}
	}
	r.warned[message] = true
	r.opts.Warn(message)
}

// checkPaints warns about the paints of elem that cannot be painted.
func (r *renderer) checkPaints(elem Element) {
	r.checkStyle(elementStyle(elem))
}

// checkStyle warns about the paints in attrs that cannot be painted.
func (r *renderer) checkStyle(attrs StyleAttrs) {
	if paint := resolvePaint(attrs.Fill); paint.Kind == PaintGradient {
		if _, ok := r.doc.Defs[paint.GradientRef]; !ok {
			r.warn(fmt.Sprintf("SVG: fill refers to an unknown gradient: %s", paint.GradientRef))
		}
	}
	if paint := resolvePaint(attrs.Stroke); paint.Kind == PaintGradient {
		r.warn(fmt.Sprintf("SVG: a gradient is not supported for a stroke: %s", paint.GradientRef))
	}
	r.checkColor(attrs.Fill)
	r.checkColor(attrs.Stroke)
	r.checkColor(attrs.Color)
	if g, ok := r.doc.Defs[resolvePaint(attrs.Fill).GradientRef]; ok {
		for _, stop := range g.Stops {
			r.checkStop(g, stop)
		}
	}
}

// checkColor warns about a paint that neither the host nor the renderer knows.
func (r *renderer) checkColor(value string) {
	if resolvePaint(value).Kind != PaintUnknown {
		return
	}
	if _, ok := r.hostColor(value); !ok {
		r.warn(fmt.Sprintf("SVG: unknown color: %s", strings.TrimSpace(value)))
	}
}

// checkStop warns about a stop of g that is black because of its color.
func (r *renderer) checkStop(g *Gradient, stop GradientStop) {
	if stop.currentColor && r.opts.CurrentColor != nil {
		r.warn("SVG: currentColor is not supported in a gradient, the stop is black")
		return
	}
	if stop.unknownColor == "" {
		return
	}
	if _, ok := r.hostColor(stop.unknownColor); ok {
		r.warn(fmt.Sprintf("SVG: a color of the document is not supported in a gradient: %s", stop.unknownColor))
		return
	}
	r.warn(fmt.Sprintf("SVG: unknown color: %s", stop.unknownColor))
}

// hostColor asks the host for the color value.
func (r *renderer) hostColor(value string) (HostColor, bool) {
	value = strings.TrimSpace(value)
	if r.opts.ResolveColor == nil || value == "" || strings.HasPrefix(value, "url(") {
		return HostColor{}, false
	}
	return r.opts.ResolveColor(value)
}

// paintStyle is the style of the shape elem with what it must not paint
// removed.
func (r *renderer) paintStyle(inherited resolvedStyle, attrs StyleAttrs, elem Element) resolvedStyle {
	style := r.mergeStyle(inherited, attrs)
	switch r.only {
	case paintFill:
		style.stroke = Color{IsNone: true}
	case paintStroke:
		style.fill = Color{IsNone: true}
		style.fillGradient = nil
	}
	style.fillMatrix = Identity()
	if g := style.fillGradient; g != nil && g.GradientUnits != userSpaceOnUse {
		if b, ok := elementBounds(elem); ok {
			if b.empty() {
				// The units have no size, and SVG paints nothing.
				style.fillGradient = nil
				style.fill = Color{IsNone: true}
			} else {
				style.fillMatrix = b.matrix()
			}
		}
	}
	return style
}

// applyFillMask sets the soft mask for the stops of a gradient fill until the
// next Q and reports whether there is one. The mask takes the constant alpha
// of the fill as well. A constant alpha next to a soft mask is valid PDF, but
// MuPDF counts it twice for a fill.
func (r *renderer) applyFillMask(style resolvedStyle, alpha float64) bool {
	reg := r.opts.OpacityRegistrar
	if reg == nil || r.opts.ShadingRegistrar == nil || !style.hasFillMask() {
		return false
	}
	inverse, ok := r.currentCTM().Inverse()
	if !ok {
		return false
	}
	name := reg.RegisterGradientMask(GradientMask{
		Gradient: style.fillGradient,
		Matrix:   style.fillMatrix,
		Opacity:  alpha,
		BBox:     r.viewportIn(inverse),
	})
	if name == "" {
		return false
	}
	r.emitf("/%s gs", name)
	return true
}

// drawGroup paints what draw writes as one object with the given opacity.
func (r *renderer) drawGroup(opacity float64, draw func()) {
	reg := r.opts.OpacityRegistrar
	if reg == nil {
		draw()
		return
	}
	ctm := r.currentCTM()
	inverse, ok := ctm.Inverse()
	if !ok {
		return // a transformation to nothing
	}
	if !reg.BeginGroup() {
		draw()
		return
	}
	outerBuf, outerInverse := r.buf, r.formInverse
	r.buf, r.formInverse = &strings.Builder{}, inverse
	draw()
	content := r.buf.String()
	r.buf, r.formInverse = outerBuf, outerInverse

	name := reg.EndGroup(content, r.viewportIn(inverse))
	if name == "" {
		return
	}
	r.pushQ()
	r.applyAlpha(opacity, 1)
	r.emitf("/%s Do", name)
	r.popQ()
}

// viewportIn returns the bounding box of the viewport after inverse.
func (r *renderer) viewportIn(inverse Matrix) [4]float64 {
	x0, y0 := inverse.TransformPoint(r.viewport[0], r.viewport[1])
	box := [4]float64{x0, y0, x0, y0}
	for _, corner := range [][2]float64{
		{r.viewport[2], r.viewport[1]},
		{r.viewport[2], r.viewport[3]},
		{r.viewport[0], r.viewport[3]},
	} {
		x, y := inverse.TransformPoint(corner[0], corner[1])
		box[0], box[1] = min(box[0], x), min(box[1], y)
		box[2], box[3] = max(box[2], x), max(box[3], y)
	}
	return box
}

// applyAlpha sets the alpha values for what is painted until the next Q.
func (r *renderer) applyAlpha(fill, stroke float64) {
	reg := r.opts.OpacityRegistrar
	if reg == nil || (fill == 1 && stroke == 1) {
		return
	}
	if name := reg.RegisterAlpha(fill, stroke); name != "" {
		r.emitf("/%s gs", name)
	}
}

func (r *renderer) drawElement(elem Element, inherited resolvedStyle) {
	switch e := elem.(type) {
	case Group:
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		for _, child := range e.Children {
			r.renderElement(child, style)
		}
		r.popQ()

	case Path:
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		r.applyStyle(style)
		r.renderPath(e.D, style)
		r.popQ()

	case Rect:
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		r.applyStyle(style)
		r.renderRect(e, style)
		r.popQ()

	case Circle:
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		r.applyStyle(style)
		r.renderEllipse(e.Cx, e.Cy, e.R, e.R, style)
		r.popQ()

	case Ellipse:
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		r.applyStyle(style)
		r.renderEllipse(e.Cx, e.Cy, e.Rx, e.Ry, style)
		r.popQ()

	case Line:
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		r.applyStyle(style)
		r.emitf("%s %s m %s %s l", fmtF(e.X1), fmtF(e.Y1), fmtF(e.X2), fmtF(e.Y2))
		r.emitPaintOp(style)
		r.popQ()

	case Polyline:
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		r.applyStyle(style)
		r.renderPolyPoints(e.Points, false)
		r.emitPaintOp(style)
		r.popQ()

	case Polygon:
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		r.applyStyle(style)
		r.renderPolyPoints(e.Points, true)
		r.emitPaintOp(style)
		r.popQ()

	case Text:
		if r.opts.TextRenderer == nil {
			return
		}
		r.pushQ()
		if e.Transform != "" {
			r.applyTransform(ParseTransform(e.Transform))
		}
		style := r.paintStyle(inherited, e.Style, elem)
		if style.fillGradient != nil {
			r.warn(fmt.Sprintf("SVG: a gradient is not supported for text: %s", style.fillGradient.ID))
		}
		fillColor := style.fill
		if style.fill.IsNone {
			fillColor = Color{0, 0, 0, false}
		}
		if style.fillOperators != "" {
			fillColor = colorNone
		}
		alpha := style.fillAlpha() * r.elemOpacity
		if alpha == 0 {
			r.popQ()
			return
		}
		r.applyAlpha(alpha, 1)
		if style.fillOperators != "" {
			r.emit(style.fillOperators)
		}
		fontFamily := e.FontFamily
		if fontFamily == "" {
			fontFamily = r.doc.FontFamily
		}
		s := r.opts.TextRenderer.RenderText(
			e.Content, e.X, e.Y, e.FontSize,
			fontFamily, e.FontWeight, e.FontStyle, e.TextAnchor,
			fillColor,
		)
		if s != "" {
			r.emit(s)
		}
		r.popQ()
	}
}

func (r *renderer) renderPath(d string, style resolvedStyle) {
	ops, err := pathOperators(d)
	if err != nil {
		return
	}
	for _, op := range ops {
		switch len(op.args) {
		case 0:
			r.emit("h")
		case 2:
			r.emitf("%s %s %c", fmtF(op.args[0]), fmtF(op.args[1]), op.name)
		case 6:
			r.emitf("%s %s %s %s %s %s c",
				fmtF(op.args[0]), fmtF(op.args[1]),
				fmtF(op.args[2]), fmtF(op.args[3]),
				fmtF(op.args[4]), fmtF(op.args[5]))
		}
	}

	r.emitPaintOp(style)
}

// pathOperator is a PDF path operator, m, l, c or h, and its operands.
type pathOperator struct {
	name byte
	args []float64
}

// pathOperators turns SVG path data into PDF path operators.
func pathOperators(d string) ([]pathOperator, error) {
	cmds, err := ParsePathData(d)
	if err != nil {
		return nil, err
	}

	cmds = ResolveToAbsolute(cmds)
	cmds = ExpandShorthands(cmds)

	var ops []pathOperator
	var cx, cy float64 // current point for Q→C conversion

	for _, c := range cmds {
		switch c.Cmd {
		case 'M':
			cx, cy = c.Args[0], c.Args[1]
			ops = append(ops, pathOperator{'m', []float64{cx, cy}})
		case 'L':
			cx, cy = c.Args[0], c.Args[1]
			ops = append(ops, pathOperator{'l', []float64{cx, cy}})
		case 'H':
			cx = c.Args[0]
			ops = append(ops, pathOperator{'l', []float64{cx, cy}})
		case 'V':
			cy = c.Args[0]
			ops = append(ops, pathOperator{'l', []float64{cx, cy}})
		case 'C':
			ops = append(ops, pathOperator{'c', c.Args[:6]})
			cx, cy = c.Args[4], c.Args[5]
		case 'Q':
			// Convert quadratic to cubic for PDF
			cx1, cy1, cx2, cy2 := QuadToCubic(cx, cy, c.Args[0], c.Args[1], c.Args[2], c.Args[3])
			ops = append(ops, pathOperator{'c', []float64{cx1, cy1, cx2, cy2, c.Args[2], c.Args[3]}})
			cx, cy = c.Args[2], c.Args[3]
		case 'A':
			curves := arcToCubic(cx, cy, c.Args[0], c.Args[1], c.Args[2], c.Args[3] != 0, c.Args[4] != 0, c.Args[5], c.Args[6])
			for _, crv := range curves {
				ops = append(ops, pathOperator{'c', crv[:]})
			}
			cx, cy = c.Args[5], c.Args[6]
		case 'Z':
			ops = append(ops, pathOperator{name: 'h'})
		}
	}
	return ops, nil
}

func (r *renderer) renderRect(rect Rect, style resolvedStyle) {
	if rect.Rx > 0 || rect.Ry > 0 {
		// Rounded rectangle: build path with arcs
		rx := rect.Rx
		ry := rect.Ry
		if rx == 0 {
			rx = ry
		}
		if ry == 0 {
			ry = rx
		}
		// Clamp to half dimensions
		if rx > rect.Width/2 {
			rx = rect.Width / 2
		}
		if ry > rect.Height/2 {
			ry = rect.Height / 2
		}
		x, y, w, h := rect.X, rect.Y, rect.Width, rect.Height
		k := 0.5522847498 // Bézier kappa for quarter circle
		r.emitf("%s %s m", fmtF(x+rx), fmtF(y))
		r.emitf("%s %s l", fmtF(x+w-rx), fmtF(y))
		r.emitf("%s %s %s %s %s %s c", fmtF(x+w-rx+rx*k), fmtF(y), fmtF(x+w), fmtF(y+ry-ry*k), fmtF(x+w), fmtF(y+ry))
		r.emitf("%s %s l", fmtF(x+w), fmtF(y+h-ry))
		r.emitf("%s %s %s %s %s %s c", fmtF(x+w), fmtF(y+h-ry+ry*k), fmtF(x+w-rx+rx*k), fmtF(y+h), fmtF(x+w-rx), fmtF(y+h))
		r.emitf("%s %s l", fmtF(x+rx), fmtF(y+h))
		r.emitf("%s %s %s %s %s %s c", fmtF(x+rx-rx*k), fmtF(y+h), fmtF(x), fmtF(y+h-ry+ry*k), fmtF(x), fmtF(y+h-ry))
		r.emitf("%s %s l", fmtF(x), fmtF(y+ry))
		r.emitf("%s %s %s %s %s %s c", fmtF(x), fmtF(y+ry-ry*k), fmtF(x+rx-rx*k), fmtF(y), fmtF(x+rx), fmtF(y))
		r.emit("h")
	} else {
		r.emitf("%s %s %s %s re", fmtF(rect.X), fmtF(rect.Y), fmtF(rect.Width), fmtF(rect.Height))
	}
	r.emitPaintOp(style)
}

func (r *renderer) renderEllipse(cx, cy, rx, ry float64, style resolvedStyle) {
	// Approximate ellipse with 4 cubic Bézier curves
	k := 0.5522847498
	r.emitf("%s %s m", fmtF(cx+rx), fmtF(cy))
	r.emitf("%s %s %s %s %s %s c", fmtF(cx+rx), fmtF(cy+ry*k), fmtF(cx+rx*k), fmtF(cy+ry), fmtF(cx), fmtF(cy+ry))
	r.emitf("%s %s %s %s %s %s c", fmtF(cx-rx*k), fmtF(cy+ry), fmtF(cx-rx), fmtF(cy+ry*k), fmtF(cx-rx), fmtF(cy))
	r.emitf("%s %s %s %s %s %s c", fmtF(cx-rx), fmtF(cy-ry*k), fmtF(cx-rx*k), fmtF(cy-ry), fmtF(cx), fmtF(cy-ry))
	r.emitf("%s %s %s %s %s %s c", fmtF(cx+rx*k), fmtF(cy-ry), fmtF(cx+rx), fmtF(cy-ry*k), fmtF(cx+rx), fmtF(cy))
	r.emit("h")
	r.emitPaintOp(style)
}

func (r *renderer) renderPolyPoints(pts []Point, close bool) {
	if len(pts) == 0 {
		return
	}
	r.emitf("%s %s m", fmtF(pts[0].X), fmtF(pts[0].Y))
	for _, p := range pts[1:] {
		r.emitf("%s %s l", fmtF(p.X), fmtF(p.Y))
	}
	if close {
		r.emit("h")
	}
}

// applyStyle emits PDF operators for colors, line width, etc.
func (r *renderer) applyStyle(style resolvedStyle) {
	fillAlpha, strokeAlpha := 1.0, 1.0
	if style.hasFillPaint() {
		fillAlpha = style.fillAlpha() * r.elemOpacity
	}
	if style.hasStrokePaint() {
		strokeAlpha = style.strokeAlpha() * r.elemOpacity
	}
	if style.hasFillPaint() && r.applyFillMask(style, fillAlpha) {
		fillAlpha = 1
	}
	r.applyAlpha(fillAlpha, strokeAlpha)
	if style.hasFillPaint() {
		switch {
		case style.fillGradient != nil:
			// Pattern-fill path: register the gradient with the host
			// (which allocates an indirect PDF object + page-resource
			// name) and switch into the Pattern color space.
			// /<name> scn binds the pattern as the non-stroking color;
			// subsequent f / f* operate against it just like a flat
			// color.
			emitted := false
			if reg := r.opts.ShadingRegistrar; reg != nil {
				name := reg.RegisterShading(ShadingRequest{
					Gradient: style.fillGradient,
					CTM:      r.formInverse.Multiply(r.currentCTM()).Multiply(style.fillMatrix),
				})
				if name != "" {
					r.emit("/Pattern cs")
					r.emitf("/%s scn", name)
					emitted = true
				}
			}
			// No registrar (or it declined) → degrade to first stop's
			// color. Better than dropping the fill silently; preserves
			// the original behaviour for callers that don't care about
			// gradients.
			if !emitted && len(style.fillGradient.Stops) > 0 {
				r.emit(style.fillGradient.Stops[0].Color.PDFNonstroking())
			}
		case style.fillOperators != "":
			r.emit(style.fillOperators)
		case !style.fill.IsNone:
			r.emit(style.fill.PDFNonstroking())
		}
	}
	if style.hasStrokePaint() {
		if style.strokeOperators != "" {
			r.emit(style.strokeOperators)
		} else {
			r.emit(style.stroke.PDFStroking())
		}
		r.emitf("%s w", fmtF(style.strokeWidth))
		r.emitf("%d J", style.linecap)
		r.emitf("%d j", style.linejoin)
		if len(style.dashArray) > 0 {
			parts := make([]string, 0, len(style.dashArray))
			for _, v := range style.dashArray {
				parts = append(parts, fmtF(v))
			}
			r.emitf("[%s] %s d", strings.Join(parts, " "), fmtF(style.dashOffset))
		} else {
			r.emit("[] 0 d")
		}
	}
}

// emitPaintOp emits the appropriate PDF paint operator based on fill/stroke.
func (r *renderer) emitPaintOp(style resolvedStyle) {
	hasFill := style.hasFillPaint()
	hasStroke := style.hasStrokePaint()

	switch {
	case hasFill && hasStroke:
		if style.fillRule == "evenodd" {
			r.emit("B*")
		} else {
			r.emit("B")
		}
	case hasFill:
		if style.fillRule == "evenodd" {
			r.emit("f*")
		} else {
			r.emit("f")
		}
	case hasStroke:
		r.emit("S")
	default:
		r.emit("n")
	}
}

func (r *renderer) emit(s string) {
	if r.buf.Len() > 0 {
		r.buf.WriteByte('\n')
	}
	r.buf.WriteString(s)
}

func (r *renderer) emitf(format string, args ...any) {
	r.emit(fmt.Sprintf(format, args...))
}

// mergeStyle applies an element's style attributes on top of the inherited style.
func (r *renderer) mergeStyle(parent resolvedStyle, attrs StyleAttrs) resolvedStyle {
	s := parent
	// Unlike fill-opacity, opacity is not inherited.
	s.opacity = 1

	if v := strings.TrimSpace(attrs.Color); v != "" && !isCurrentColor(v) && r.isColor(v) {
		s.color = v
	}
	if isCurrentColor(attrs.Fill) {
		s.fillCurrent = true
	} else if r.setFill(&s, attrs.Fill) {
		s.fillCurrent = false
	}
	if s.fillCurrent && (isCurrentColor(attrs.Fill) || attrs.Color != "") {
		r.setCurrentFill(&s)
	}
	if isCurrentColor(attrs.Stroke) {
		s.strokeCurrent = true
	} else if r.setStroke(&s, attrs.Stroke) {
		s.strokeCurrent = false
	}
	if s.strokeCurrent && (isCurrentColor(attrs.Stroke) || attrs.Color != "") {
		r.setCurrentStroke(&s)
	}
	if attrs.StrokeWidth != "" {
		s.strokeWidth = r.doc.length(attrs.StrokeWidth, axisOther)
	}
	if v, ok := parseOpacity(attrs.FillOpacity); ok {
		s.fillOpacity = v
	}
	if v, ok := parseOpacity(attrs.StrokeOpacity); ok {
		s.strokeOpacity = v
	}
	if v, ok := parseOpacity(attrs.Opacity); ok {
		s.opacity = v
	}
	if attrs.StrokeLinecap != "" {
		switch attrs.StrokeLinecap {
		case "butt":
			s.linecap = 0
		case "round":
			s.linecap = 1
		case "square":
			s.linecap = 2
		}
	}
	if attrs.StrokeLinejoin != "" {
		switch attrs.StrokeLinejoin {
		case "miter":
			s.linejoin = 0
		case "round":
			s.linejoin = 1
		case "bevel":
			s.linejoin = 2
		}
	}
	if attrs.StrokeDasharray != "" {
		s.dashArray = parseDashArray(attrs.StrokeDasharray)
		s.dashOffset = 0
	}
	if attrs.StrokeDashoffset != "" {
		if v, err := strconv.ParseFloat(strings.TrimSpace(attrs.StrokeDashoffset), 64); err == nil {
			s.dashOffset = v
		}
	}
	if attrs.FillRule != "" {
		s.fillRule = attrs.FillRule
	}
	return s
}

// isCurrentColor reports whether the paint value is the keyword currentColor.
func isCurrentColor(value string) bool {
	return strings.EqualFold(strings.TrimSpace(value), "currentcolor")
}

// isColor reports whether value is a color for the color property: one of the
// host or one that the renderer can read. A paint server or none is not.
func (r *renderer) isColor(value string) bool {
	if _, ok := r.hostColor(value); ok {
		return true
	}
	switch resolvePaint(value).Kind {
	case PaintColor:
		return true
	case PaintNone:
		return strings.EqualFold(value, "transparent")
	}
	return false
}

// setFill sets the fill of s to the paint value and reports whether it did.
// It does not for an empty value, inherit or a value that cannot be read,
// which all keep the inherited fill.
func (r *renderer) setFill(s *resolvedStyle, value string) bool {
	if host, ok := r.hostColor(value); ok {
		s.setHostFill(host)
		return true
	}
	if value == "" {
		return false
	}
	paint := resolvePaint(value)
	switch paint.Kind {
	case PaintGradient:
		if g, ok := r.doc.Defs[paint.GradientRef]; ok {
			// Clear any inherited flat fill so applyStyle goes through the
			// gradient branch.
			s.fillGradient = g
		} else {
			// SVG paints nothing for a reference without a target.
			// checkPaints warns about it.
			s.fillGradient = nil
		}
		s.fill = Color{IsNone: true}
		s.fillColorAlpha = 1
	case PaintColor:
		s.fill = paint.Color
		s.fillColorAlpha = paint.Alpha
		s.fillGradient = nil
	case PaintNone:
		s.fill = Color{IsNone: true}
		s.fillColorAlpha = 1
		s.fillGradient = nil
	default:
		return false
	}
	s.fillOperators = ""
	s.fillSet = true
	return true
}

// setStroke sets the stroke of s to the color value and reports whether it
// did, see setFill.
func (r *renderer) setStroke(s *resolvedStyle, value string) bool {
	if host, ok := r.hostColor(value); ok {
		s.setHostStroke(host)
		return true
	}
	if value == "" {
		return false
	}
	c, alpha, err := parseColorAlpha(value)
	if err != nil {
		return false
	}
	s.stroke = c
	s.strokeOperators = ""
	s.strokeColorAlpha = alpha
	s.strokeSet = true
	return true
}

// setCurrentFill sets the fill of s to the color that currentColor stands for.
func (r *renderer) setCurrentFill(s *resolvedStyle) {
	switch {
	case s.color != "":
		r.setFill(s, s.color)
	case r.opts.CurrentColor != nil:
		s.setHostFill(*r.opts.CurrentColor)
	default:
		r.setFill(s, "black")
	}
}

// setCurrentStroke sets the stroke of s to the color that currentColor stands
// for.
func (r *renderer) setCurrentStroke(s *resolvedStyle) {
	switch {
	case s.color != "":
		r.setStroke(s, s.color)
	case r.opts.CurrentColor != nil:
		s.setHostStroke(*r.opts.CurrentColor)
	default:
		r.setStroke(s, "black")
	}
}

func (s *resolvedStyle) setHostFill(host HostColor) {
	s.fill = Color{}
	s.fillOperators = host.Fill
	s.fillColorAlpha = host.Alpha
	s.fillGradient = nil
	s.fillSet = true
}

func (s *resolvedStyle) setHostStroke(host HostColor) {
	s.stroke = Color{}
	s.strokeOperators = host.Stroke
	s.strokeColorAlpha = host.Alpha
	s.strokeSet = true
}

// parseDashArray parses an SVG stroke-dasharray attribute into a float64 slice
// suitable for the PDF d operator. Returns nil for "none", empty input, or any
// unparseable / negative value (meaning: solid stroke per SVG spec). Odd-length
// arrays are doubled (SVG 1.1 §11.4).
func parseDashArray(s string) []float64 {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "none") {
		return nil
	}
	s = strings.ReplaceAll(s, ",", " ")
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return nil
	}
	vals := make([]float64, 0, len(fields))
	for _, f := range fields {
		v, err := strconv.ParseFloat(f, 64)
		if err != nil || v < 0 {
			return nil
		}
		vals = append(vals, v)
	}
	if len(vals)%2 != 0 {
		vals = append(vals, vals...)
	}
	return vals
}

// arcToCubic converts an SVG arc to a series of cubic Bézier curves.
// Returns a slice of [6]float64{cx1,cy1, cx2,cy2, x,y} for each curve segment.
func arcToCubic(x1, y1, rx, ry, phi float64, largeArc, sweep bool, x2, y2 float64) [][6]float64 {
	if rx == 0 || ry == 0 {
		return [][6]float64{{x1, y1, x2, y2, x2, y2}}
	}

	sinPhi := math.Sin(phi * math.Pi / 180)
	cosPhi := math.Cos(phi * math.Pi / 180)

	// Step 1: compute (x1', y1')
	dx := (x1 - x2) / 2
	dy := (y1 - y2) / 2
	x1p := cosPhi*dx + sinPhi*dy
	y1p := -sinPhi*dx + cosPhi*dy

	// Adjust radii
	rx = math.Abs(rx)
	ry = math.Abs(ry)
	lambda := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry)
	if lambda > 1 {
		s := math.Sqrt(lambda)
		rx *= s
		ry *= s
	}

	// Step 2: compute (cx', cy')
	num := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	if den == 0 {
		return nil
	}
	sq := num / den
	if sq < 0 {
		sq = 0
	}
	sq = math.Sqrt(sq)
	if largeArc == sweep {
		sq = -sq
	}
	cxp := sq * rx * y1p / ry
	cyp := -sq * ry * x1p / rx

	// Step 3: compute (cx, cy) from (cx', cy')
	cx := cosPhi*cxp - sinPhi*cyp + (x1+x2)/2
	cy := sinPhi*cxp + cosPhi*cyp + (y1+y2)/2

	// Step 4: compute theta1 and dTheta
	theta1 := vectorAngle(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dTheta := vectorAngle((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)

	if !sweep && dTheta > 0 {
		dTheta -= 2 * math.Pi
	} else if sweep && dTheta < 0 {
		dTheta += 2 * math.Pi
	}

	// Split arc into segments of at most π/2
	segments := int(math.Ceil(math.Abs(dTheta) / (math.Pi / 2)))
	if segments == 0 {
		segments = 1
	}
	segAngle := dTheta / float64(segments)

	var curves [][6]float64
	for i := range segments {
		t1 := theta1 + float64(i)*segAngle
		t2 := t1 + segAngle
		curves = append(curves, arcSegmentToCubic(cx, cy, rx, ry, sinPhi, cosPhi, t1, t2))
	}
	return curves
}

func arcSegmentToCubic(cx, cy, rx, ry, sinPhi, cosPhi, t1, t2 float64) [6]float64 {
	alpha := math.Sin(t2-t1) * (math.Sqrt(4+3*math.Pow(math.Tan((t2-t1)/2), 2)) - 1) / 3

	sin1, cos1 := math.Sin(t1), math.Cos(t1)
	sin2, cos2 := math.Sin(t2), math.Cos(t2)

	// End point on the ellipse (before rotation)
	ex1 := rx * cos1
	ey1 := ry * sin1
	ex2 := rx * cos2
	ey2 := ry * sin2

	// Derivatives
	dx1 := -rx * sin1
	dy1 := ry * cos1
	dx2 := -rx * sin2
	dy2 := ry * cos2

	// Control points (before rotation)
	qx1 := ex1 + alpha*dx1
	qy1 := ey1 + alpha*dy1
	qx2 := ex2 - alpha*dx2
	qy2 := ey2 - alpha*dy2

	// Rotate and translate
	cp1x := cosPhi*qx1 - sinPhi*qy1 + cx
	cp1y := sinPhi*qx1 + cosPhi*qy1 + cy
	cp2x := cosPhi*qx2 - sinPhi*qy2 + cx
	cp2y := sinPhi*qx2 + cosPhi*qy2 + cy
	epx := cosPhi*ex2 - sinPhi*ey2 + cx
	epy := sinPhi*ex2 + cosPhi*ey2 + cy

	return [6]float64{cp1x, cp1y, cp2x, cp2y, epx, epy}
}

func vectorAngle(ux, uy, vx, vy float64) float64 {
	sign := 1.0
	if ux*vy-uy*vx < 0 {
		sign = -1
	}
	dot := ux*vx + uy*vy
	uLen := math.Sqrt(ux*ux + uy*uy)
	vLen := math.Sqrt(vx*vx + vy*vy)
	cos := dot / (uLen * vLen)
	// Clamp to [-1, 1] for numerical stability
	if cos < -1 {
		cos = -1
	}
	if cos > 1 {
		cos = 1
	}
	return sign * math.Acos(cos)
}
