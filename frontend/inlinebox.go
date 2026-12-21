package frontend

import (
	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/document"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// The origin of the kerns for the edges of an inline box. The names are
// the physical sides.
const (
	originMarginLeft   = "margin left"
	originMarginRight  = "margin right"
	originPaddingLeft  = "padding left"
	originPaddingRight = "padding right"
)

// isInlineEdge reports whether n is the margin or the padding of an inline
// box. It is not white space and stays at the edge of a paragraph.
func isInlineEdge(n node.Node) bool {
	k, ok := n.(*node.Kern)
	if !ok {
		return false
	}
	switch origin, _ := k.Attributes["origin"].(string); origin {
	case originMarginLeft, originMarginRight, originPaddingLeft, originPaddingRight:
		return true
	}
	return false
}

// isInlineEdgeSetting reports whether k is a margin or a padding of an
// inline box. A child text does not inherit it (CSS 2.1 §8.3, §8.4): the
// space of a box comes once around all of its content.
func isInlineEdgeSetting(k SettingType) bool {
	switch k {
	case SettingMarginLeft, SettingMarginRight, SettingPaddingLeft, SettingPaddingRight:
		return true
	}
	return false
}

// inlineEdge is the space at one side of an inline box.
type inlineEdge struct {
	margin, padding             bag.ScaledPoint
	marginOrigin, paddingOrigin string
}

// inlineBoxEdges returns the edges at the logical start and end of the
// inline box with the settings. The box starts at its left side when its
// direction is left to right and at its right side otherwise (CSS 2.1
// §8.6). Padding cannot be negative (§8.4), a margin can (§8.3).
func inlineBoxEdges(settings TypesettingSettings) (start, end inlineEdge) {
	length := func(k SettingType) bag.ScaledPoint {
		v, _ := settings[k].(bag.ScaledPoint)
		return v
	}
	left := inlineEdge{
		margin:        length(SettingMarginLeft),
		padding:       max(length(SettingPaddingLeft), 0),
		marginOrigin:  originMarginLeft,
		paddingOrigin: originPaddingLeft,
	}
	right := inlineEdge{
		margin:        length(SettingMarginRight),
		padding:       max(length(SettingPaddingRight), 0),
		marginOrigin:  originMarginRight,
		paddingOrigin: originPaddingRight,
	}
	if d, _ := settings[SettingDirection].(Direction); d == DirectionRTL {
		return right, left
	}
	return left, right
}

// inlineBox returns the node list of an inline box: its content nl to end
// (both nil when it is empty) with the margin and the padding of start and
// end around it, and the background markers bgStart (nil without a
// background) between them, so the background covers the padding but not
// the margin. Margin and padding are kerns: rigid space without a break
// opportunity, as CSS allows no line break inside them. A kern takes the
// bidi level of the text at its edge, firstLevel or lastLevel, so the line
// reorder moves it with that text.
func inlineBox(nl, end node.Node, start, stop inlineEdge, bgStart *node.StartStop, firstLevel, lastLevel uint8) (head, tail node.Node) {
	add := func(n node.Node) {
		head = node.InsertAfter(head, tail, n)
		tail = n
	}
	kern := func(wd bag.ScaledPoint, origin string, level uint8) {
		if wd == 0 {
			return
		}
		k := node.NewKern()
		k.Kern = wd
		k.Attributes = node.H{"origin": origin}
		k.SetBidiLevel(level)
		add(k)
	}
	kern(start.margin, start.marginOrigin, firstLevel)
	if bgStart != nil {
		add(bgStart)
	}
	kern(start.padding, start.paddingOrigin, firstLevel)
	if nl != nil {
		head = node.InsertAfter(head, tail, nl)
		tail = end
	}
	kern(stop.padding, stop.paddingOrigin, lastLevel)
	if bgStart != nil {
		add(inlineBackgroundStop(bgStart))
	}
	kern(stop.margin, stop.marginOrigin, lastLevel)
	return head, tail
}

// markActualText marks the glyphs from nl to end, the content of a Text with
// SettingActualText, as one span that stands for actual (see
// document.AttrActualText). A span of a Text inside is replaced: the outer
// text is what the glyphs stand for in the source.
func markActualText(nl, end node.Node, actual string) {
	if nl == nil {
		return
	}
	span := &document.ActualText{Text: actual}
	for n := nl; n != nil; n = n.Next() {
		if g, ok := n.(*node.Glyph); ok {
			if g.Attributes == nil {
				g.Attributes = node.H{}
			}
			g.Attributes[document.AttrActualText] = span
		}
		if n == end {
			break
		}
	}
}
