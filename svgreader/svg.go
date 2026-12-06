// Package svgreader parses SVG documents and renders them as PDF content streams.
//
// The package supports a practical subset of SVG: paths, basic shapes (rect,
// circle, ellipse, line, polyline, polygon), groups with transforms, and
// fill/stroke styling. Text elements are parsed and can be rendered using an
// external text shaper (e.g. textshape).
//
// Usage:
//
//	doc, err := svgreader.Parse(reader)
//	pdfStream := doc.RenderPDF(svgreader.RenderOptions{Width: widthPt, Height: heightPt})
package svgreader

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Document represents a parsed SVG document.
type Document struct {
	Width      float64              // Document width in points; a user unit is PointsPerUserUnit points
	Height     float64              // Document height in points
	ViewBox    ViewBox              // ViewBox specification
	Elements   []Element            // Child elements in document order
	FontFamily string               // Default font-family from the <svg> element
	Defs       map[string]*Gradient // Gradient definitions keyed by id
	// sheet holds the rules of the document's <style> elements.
	sheet *styleSheet
	// style holds the presentation attributes of the svg element itself,
	// which its children inherit.
	style StyleAttrs
	// depth and count are the nesting and the number of the elements parsed
	// so far, for the limits.
	depth, count int
}

// ViewBox defines the SVG coordinate system.
type ViewBox struct {
	MinX, MinY    float64
	Width, Height float64
}

// Element is the interface implemented by all SVG elements.
type Element interface {
	elementTag() string
}

// Group represents an SVG <g> element.
type Group struct {
	Style     StyleAttrs
	Transform string
	Children  []Element
}

func (Group) elementTag() string { return "g" }

// Path represents an SVG <path> element.
type Path struct {
	D         string
	Style     StyleAttrs
	Transform string
}

func (Path) elementTag() string { return "path" }

// Rect represents an SVG <rect> element.
type Rect struct {
	X, Y          float64
	Width, Height float64
	Rx, Ry        float64
	Style         StyleAttrs
	Transform     string
}

func (Rect) elementTag() string { return "rect" }

// Circle represents an SVG <circle> element.
type Circle struct {
	Cx, Cy    float64
	R         float64
	Style     StyleAttrs
	Transform string
}

func (Circle) elementTag() string { return "circle" }

// Ellipse represents an SVG <ellipse> element.
type Ellipse struct {
	Cx, Cy    float64
	Rx, Ry    float64
	Style     StyleAttrs
	Transform string
}

func (Ellipse) elementTag() string { return "ellipse" }

// Line represents an SVG <line> element.
type Line struct {
	X1, Y1    float64
	X2, Y2    float64
	Style     StyleAttrs
	Transform string
}

func (Line) elementTag() string { return "line" }

// Polyline represents an SVG <polyline> element.
type Polyline struct {
	Points    []Point
	Style     StyleAttrs
	Transform string
}

func (Polyline) elementTag() string { return "polyline" }

// Polygon represents an SVG <polygon> element.
type Polygon struct {
	Points    []Point
	Style     StyleAttrs
	Transform string
}

func (Polygon) elementTag() string { return "polygon" }

// Text represents an SVG <text> element.
// Text rendering requires an external shaper (e.g. textshape).
type Text struct {
	X, Y       float64
	Content    string
	FontFamily string
	FontSize   float64
	FontWeight string
	FontStyle  string
	TextAnchor string // "start", "middle", "end"
	Style      StyleAttrs
	Transform  string
}

func (Text) elementTag() string { return "text" }

// Point is a 2D coordinate.
type Point struct {
	X, Y float64
}

// StyleAttrs holds SVG presentation attributes.
type StyleAttrs struct {
	Fill             string
	FillOpacity      string
	Stroke           string
	StrokeWidth      string
	StrokeOpacity    string
	StrokeLinecap    string
	StrokeLinejoin   string
	StrokeDasharray  string
	StrokeDashoffset string
	Opacity          string
	FillRule         string
	ClipPath         string
	// Color is the color property, the value of currentColor in fill and
	// stroke.
	Color string
}

// textAttrs are the presentation attributes a <text> takes from itself or,
// when it does not set them, from its nearest ancestor that does: the
// inherited properties of SVG 1.1 §10.10 that matter for shaping. A <g>
// merges its own values over what it received and hands the result down.
type textAttrs struct {
	fontFamily string
	fontSize   string
	fontWeight string
	fontStyle  string
	textAnchor string
}

// inherit returns parent overridden by the attributes set on the element,
// the style attribute winning over the presentation attribute as in
// extractStyle.
func (parent textAttrs) inherit(attrs map[string]string) textAttrs {
	t := parent
	pick := func(name string, dst *string) {
		if v := firstOf(styleValue(attrs, name), attrs[name]); v != "" {
			*dst = v
		}
	}
	pick("font-family", &t.fontFamily)
	pick("font-size", &t.fontSize)
	pick("font-weight", &t.fontWeight)
	pick("font-style", &t.fontStyle)
	pick("text-anchor", &t.textAnchor)
	return t
}

// Limits on a document, so that one written by a stranger cannot exhaust
// memory or the stack (a Go stack overflow is fatal and cannot be recovered).
const (
	// MaxDepth is the deepest nesting of elements Parse accepts.
	MaxDepth = 256
	// MaxElements is the most elements Parse accepts in a document.
	MaxElements = 100_000
	// MaxInputBytes is the largest document Parse reads.
	MaxInputBytes = 16 << 20
)

// ErrLimit is wrapped by the error Parse returns for a document that crosses
// MaxDepth, MaxElements or MaxInputBytes.
var ErrLimit = errors.New("svgreader: limit exceeded")

// Parse parses an SVG document from a reader. A document that crosses
// MaxDepth, MaxElements or MaxInputBytes gives an error that wraps ErrLimit.
func Parse(r io.Reader) (*Document, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxInputBytes+1))
	if err != nil {
		return nil, fmt.Errorf("svgreader: %w", err)
	}
	if len(data) > MaxInputBytes {
		return nil, fmt.Errorf("%w: more than %d bytes", ErrLimit, MaxInputBytes)
	}
	sheet := collectStyleSheet(data)
	dec := xml.NewDecoder(bytes.NewReader(data))

	// Find the <svg> start element
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("svgreader: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local == "svg" {
			return parseSVG(dec, se, sheet)
		}
	}
}

func parseSVG(dec *xml.Decoder, start xml.StartElement, sheet *styleSheet) (*Document, error) {
	doc := &Document{Defs: map[string]*Gradient{}, sheet: sheet}
	attrs := doc.elementAttrs(start)

	if v, ok := attrs["width"]; ok {
		doc.Width = parseSize(v)
	}
	if v, ok := attrs["height"]; ok {
		doc.Height = parseSize(v)
	}
	if v, ok := attrs["viewBox"]; ok {
		doc.ViewBox = parseViewBox(v)
	}
	doc.FontFamily = attrs["font-family"]

	// If no viewBox, derive from width/height: the user units that fit.
	if doc.ViewBox.Width == 0 && doc.Width > 0 {
		doc.ViewBox = ViewBox{Width: doc.Width / PointsPerUserUnit, Height: doc.Height / PointsPerUserUnit}
	}
	// A side that is not given follows from the viewBox, like its aspect
	// ratio from the other side.
	vb := doc.ViewBox
	switch {
	case doc.Width == 0 && doc.Height == 0:
		doc.Width, doc.Height = vb.Width*PointsPerUserUnit, vb.Height*PointsPerUserUnit
	case doc.Width == 0 && vb.Height > 0:
		doc.Width = doc.Height * vb.Width / vb.Height
	case doc.Height == 0 && vb.Width > 0:
		doc.Height = doc.Width * vb.Height / vb.Width
	}

	doc.style = extractStyle(attrs)
	elements, err := parseChildren(dec, doc, textAttrs{}.inherit(attrs))
	if err != nil {
		return nil, err
	}
	doc.Elements = elements
	return doc, nil
}

func parseChildren(dec *xml.Decoder, doc *Document, inherited textAttrs) ([]Element, error) {
	var elements []Element

	doc.depth++
	defer func() { doc.depth-- }()
	if doc.depth > MaxDepth {
		return nil, fmt.Errorf("%w: elements nested deeper than %d", ErrLimit, MaxDepth)
	}

	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("svgreader: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			elem, err := parseElement(dec, t, doc, inherited)
			if err != nil {
				return nil, err
			}
			if elem != nil {
				elements = append(elements, elem)
			}
		case xml.EndElement:
			return elements, nil
		}
	}
}

func parseElement(dec *xml.Decoder, start xml.StartElement, doc *Document, inherited textAttrs) (Element, error) {
	if doc.count++; doc.count > MaxElements {
		return nil, fmt.Errorf("%w: more than %d elements", ErrLimit, MaxElements)
	}
	attrs := doc.elementAttrs(start)
	style := extractStyle(attrs)
	transform := attrs["transform"]

	switch start.Name.Local {
	case "defs":
		if err := parseDefs(dec, doc); err != nil {
			return nil, err
		}
		return nil, nil

	case "linearGradient", "radialGradient":
		// A gradient can appear either inside <defs> or directly in
		// document/group flow (Adobe Illustrator does the latter). Route
		// both into the shared defs map; the element does not produce any
		// drawing output.
		g, err := parseGradient(dec, start, doc)
		if err != nil {
			return nil, err
		}
		if g != nil && g.ID != "" {
			doc.Defs[g.ID] = g
		}
		return nil, nil

	case "g":
		children, err := parseChildren(dec, doc, inherited.inherit(attrs))
		if err != nil {
			return nil, err
		}
		return Group{Style: style, Transform: transform, Children: children}, nil

	case "path":
		skipElement(dec)
		return Path{D: attrs["d"], Style: style, Transform: transform}, nil

	case "rect":
		skipElement(dec)
		return Rect{
			X: attrLength(doc, attrs, "x", axisX), Y: attrLength(doc, attrs, "y", axisY),
			Width: attrLength(doc, attrs, "width", axisX), Height: attrLength(doc, attrs, "height", axisY),
			Rx: attrLength(doc, attrs, "rx", axisX), Ry: attrLength(doc, attrs, "ry", axisY),
			Style: style, Transform: transform,
		}, nil

	case "circle":
		skipElement(dec)
		return Circle{
			Cx: attrLength(doc, attrs, "cx", axisX), Cy: attrLength(doc, attrs, "cy", axisY),
			R:     attrLength(doc, attrs, "r", axisOther),
			Style: style, Transform: transform,
		}, nil

	case "ellipse":
		skipElement(dec)
		return Ellipse{
			Cx: attrLength(doc, attrs, "cx", axisX), Cy: attrLength(doc, attrs, "cy", axisY),
			Rx: attrLength(doc, attrs, "rx", axisX), Ry: attrLength(doc, attrs, "ry", axisY),
			Style: style, Transform: transform,
		}, nil

	case "line":
		skipElement(dec)
		return Line{
			X1: attrLength(doc, attrs, "x1", axisX), Y1: attrLength(doc, attrs, "y1", axisY),
			X2: attrLength(doc, attrs, "x2", axisX), Y2: attrLength(doc, attrs, "y2", axisY),
			Style: style, Transform: transform,
		}, nil

	case "polyline":
		skipElement(dec)
		return Polyline{
			Points: parsePoints(attrs["points"]),
			Style:  style, Transform: transform,
		}, nil

	case "polygon":
		skipElement(dec)
		return Polygon{
			Points: parsePoints(attrs["points"]),
			Style:  style, Transform: transform,
		}, nil

	case "text":
		content, err := parseTextContent(dec, 0)
		if err != nil {
			return nil, err
		}
		// The font properties are inherited: a <text> without its own
		// font-family takes the one of the enclosing <g> or <svg>.
		ta := inherited.inherit(attrs)
		return Text{
			X: attrLength(doc, attrs, "x", axisX), Y: attrLength(doc, attrs, "y", axisY),
			Content:    content,
			FontFamily: ta.fontFamily,
			FontSize:   parseDimension(firstOf(ta.fontSize, "12")),
			FontWeight: ta.fontWeight,
			FontStyle:  ta.fontStyle,
			TextAnchor: ta.textAnchor,
			Style:      style,
			Transform:  transform,
		}, nil

	default:
		// Skip unknown elements
		skipElement(dec)
		return nil, nil
	}
}

// parseTextContent collects the text of an element and of the elements in it;
// depth is how many elements deep the call already is.
func parseTextContent(dec *xml.Decoder, depth int) (string, error) {
	if depth > MaxDepth {
		return "", fmt.Errorf("%w: text elements nested deeper than %d", ErrLimit, MaxDepth)
	}
	var buf strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			buf.Write(t)
		case xml.EndElement:
			return strings.TrimSpace(buf.String()), nil
		case xml.StartElement:
			// Skip nested elements like <tspan> for now,
			// but collect their text content
			inner, err := parseTextContent(dec, depth+1)
			if err != nil {
				return "", err
			}
			buf.WriteString(inner)
		}
	}
}

// extractStyle reads SVG presentation attributes, with the style attribute
// taking precedence over individual attributes (CSS specificity).
func extractStyle(attrs map[string]string) StyleAttrs {
	s := StyleAttrs{
		Fill:             attrs["fill"],
		FillOpacity:      attrs["fill-opacity"],
		Stroke:           attrs["stroke"],
		StrokeWidth:      attrs["stroke-width"],
		StrokeOpacity:    attrs["stroke-opacity"],
		StrokeLinecap:    attrs["stroke-linecap"],
		StrokeLinejoin:   attrs["stroke-linejoin"],
		StrokeDasharray:  attrs["stroke-dasharray"],
		StrokeDashoffset: attrs["stroke-dashoffset"],
		Opacity:          attrs["opacity"],
		FillRule:         attrs["fill-rule"],
		ClipPath:         attrs["clip-path"],
		Color:            attrs["color"],
	}

	// The style attribute overrides individual attributes
	if cssStyle, ok := attrs["style"]; ok {
		parseInlineCSS(cssStyle, &s)
	}
	return s
}

func parseInlineCSS(css string, s *StyleAttrs) {
	for _, decl := range strings.Split(css, ";") {
		decl = strings.TrimSpace(decl)
		if decl == "" {
			continue
		}
		parts := strings.SplitN(decl, ":", 2)
		if len(parts) != 2 {
			continue
		}
		prop := strings.TrimSpace(parts[0])
		val := strings.TrimSpace(parts[1])
		switch prop {
		case "fill":
			s.Fill = val
		case "fill-opacity":
			s.FillOpacity = val
		case "stroke":
			s.Stroke = val
		case "stroke-width":
			s.StrokeWidth = val
		case "stroke-opacity":
			s.StrokeOpacity = val
		case "stroke-linecap":
			s.StrokeLinecap = val
		case "stroke-linejoin":
			s.StrokeLinejoin = val
		case "stroke-dasharray":
			s.StrokeDasharray = val
		case "stroke-dashoffset":
			s.StrokeDashoffset = val
		case "opacity":
			s.Opacity = val
		case "fill-rule":
			s.FillRule = val
		case "color":
			s.Color = val
		}
	}
}

// styleValue extracts a property from the inline style attribute.
func styleValue(attrs map[string]string, prop string) string {
	css, ok := attrs["style"]
	if !ok {
		return ""
	}
	for _, decl := range strings.Split(css, ";") {
		parts := strings.SplitN(strings.TrimSpace(decl), ":", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) == prop {
			return strings.TrimSpace(parts[1])
		}
	}
	return ""
}

// Helper functions

func attrMap(attrs []xml.Attr) map[string]string {
	m := make(map[string]string, len(attrs))
	for _, a := range attrs {
		m[a.Name.Local] = a.Value
	}
	return m
}

// PointsPerUserUnit is the size of a user unit in points. As in a browser a
// user unit is a CSS pixel, 1/96 inch.
const PointsPerUserUnit = 0.75

// lengthAxis tells what a percentage of a length refers to.
type lengthAxis int

const (
	axisX     lengthAxis = iota // the width of the viewBox
	axisY                       // the height of the viewBox
	axisOther                   // the normalized diagonal of the viewBox
)

// attrLength reads the length attribute name in user units. A percentage
// refers to the viewBox of doc along axis.
func attrLength(doc *Document, attrs map[string]string, name string, axis lengthAxis) float64 {
	v, ok := attrs[name]
	if !ok {
		return 0
	}
	return doc.length(v, axis)
}

// length reads s in user units. A percentage refers to the viewBox along axis.
func (doc *Document) length(s string, axis lengthAxis) float64 {
	s = strings.TrimSpace(s)
	if !strings.HasSuffix(s, "%") {
		return parseDimension(s)
	}
	return parseDimension(s) / 100 * doc.ViewBox.reference(axis)
}

// reference is the length a percentage along axis refers to (SVG 2 §8.9).
func (vb ViewBox) reference(axis lengthAxis) float64 {
	switch axis {
	case axisX:
		return vb.Width
	case axisY:
		return vb.Height
	}
	return math.Sqrt((vb.Width*vb.Width + vb.Height*vb.Height) / 2)
}

// pointsPer holds the points of one absolute unit of CSS. A length without a
// unit is in user units, pixels.
var pointsPer = map[string]float64{
	"":   PointsPerUserUnit,
	"px": PointsPerUserUnit,
	"pt": 1,
	"pc": 12,
	"in": 72,
	"cm": 72 / 2.54,
	"mm": 72 / 25.4,
	"q":  72 / 101.6,
}

// splitUnit splits a length into its number and its unit in lower case, as
// units are case-insensitive in CSS.
func splitUnit(s string) (float64, string) {
	s = strings.TrimSpace(s)
	num, unit := s, ""
	if i := strings.LastIndexFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && r != '%' }); i < len(s)-1 {
		num, unit = s[:i+1], strings.ToLower(s[i+1:])
	}
	f, _ := strconv.ParseFloat(strings.TrimSpace(num), 64)
	return f, unit
}

// parseDimension parses a length like "100", "100px" or "10mm" in user units.
// A percentage and em or ex give the number as it is, the caller knows what
// they refer to; so does a unit that is not known.
func parseDimension(s string) float64 {
	f, unit := splitUnit(s)
	if unit == "" || unit == "px" {
		return f
	}
	if p, ok := pointsPer[unit]; ok {
		return f * p / PointsPerUserUnit
	}
	return f
}

// parseSize parses the width or height of the svg element, in points. A
// percentage refers to the container and tells nothing about the image, so it
// counts as not set.
func parseSize(s string) float64 {
	f, unit := splitUnit(s)
	if unit == "%" {
		return 0
	}
	if p, ok := pointsPer[unit]; ok {
		return f * p
	}
	return f * PointsPerUserUnit
}

func parseViewBox(s string) ViewBox {
	fields := strings.Fields(strings.ReplaceAll(s, ",", " "))
	if len(fields) < 4 {
		return ViewBox{}
	}
	vb := ViewBox{}
	vb.MinX, _ = strconv.ParseFloat(fields[0], 64)
	vb.MinY, _ = strconv.ParseFloat(fields[1], 64)
	vb.Width, _ = strconv.ParseFloat(fields[2], 64)
	vb.Height, _ = strconv.ParseFloat(fields[3], 64)
	return vb
}

func parsePoints(s string) []Point {
	s = strings.ReplaceAll(s, ",", " ")
	fields := strings.Fields(s)
	var pts []Point
	for i := 0; i+1 < len(fields); i += 2 {
		x, _ := strconv.ParseFloat(fields[i], 64)
		y, _ := strconv.ParseFloat(fields[i+1], 64)
		pts = append(pts, Point{x, y})
	}
	return pts
}

func firstOf(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// skipElement skips the rest of the current element. Its error is dropped on
// purpose: a decoder keeps the first syntax error, and the next Token reports
// it.
func skipElement(dec *xml.Decoder) {
	_ = dec.Skip()
}
