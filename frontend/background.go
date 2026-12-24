package frontend

import (
	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/color"
	"github.com/boxesandglue/boxesandglue/backend/font"
	"github.com/boxesandglue/boxesandglue/backend/node"
	"github.com/boxesandglue/boxesandglue/frontend/pdfdraw"
)

// attrInlineBackground marks the StartStop pair Mknodes puts around a child
// Text with its own background colour. The opener carries the *color.Color,
// the closer carries nil and points back to the opener via StartNode.
const attrInlineBackground = "inlinebackground"

// attrInlineBackgroundArea is set on an opener whose box is not the em box,
// to its BackgroundArea.
const attrInlineBackgroundArea = "inlinebackgroundarea"

// attrInlineBackgroundBox is set on an opener to the *spaceBox of the Text
// that carries the background, when its font is known. The leading
// underscore keeps it out of --dumpoutput.
const attrInlineBackgroundBox = "_inlinebackgroundbox"

// attrSpaceBox is set on the glue (or rule) of a space set under a background
// to its *spaceBox. The leading underscore keeps it out of --dumpoutput.
const attrSpaceBox = "_inlinebackgroundspace"

// spaceBox is the font a run was set in and its vertical offset: of a space,
// so that a background over spaces alone gets the box its text would have,
// and of the Text that carries a background, whose box it is. CSS paints an
// inline box's content area whatever it holds.
type spaceBox struct {
	font    *font.Font
	yoffset bag.ScaledPoint
	// banded is set when the line model of the Text that carries the
	// background (a node.BackgroundAreaModel) gave the box as ht and dp.
	banded bool
	ht, dp bag.ScaledPoint
}

// inlineBackground is one background box that is open while walking a line.
type inlineBackground struct {
	col  *color.Color
	area BackgroundArea
	// box is the font and offset of the Text that carries the background,
	// nil when its font is not known.
	box *spaceBox
	// start is the opener on the current line, or nil when the box was opened
	// on an earlier line and continues from the start of this one.
	start node.Node
}

// inlineBackgroundStart returns the marker that opens a background box of col
// behind the runs of t. The pair of markers is resolved after line breaking,
// once it is known which lines the Text spans (see postLinebreakBackground).
func (fe *Document) inlineBackgroundStart(t *Text, col *color.Color) *node.StartStop {
	bgStart := node.NewStartStop()
	bgStart.Action = node.ActionUserSetting
	bgStart.SetAttribute(attrInlineBackground, col)
	if area, ok := t.Settings[SettingBackgroundArea].(BackgroundArea); ok && area != BackgroundAreaEmBox {
		bgStart.SetAttribute(attrInlineBackgroundArea, area)
	}
	// The box comes from the font of the Text that carries the background,
	// not from the glyphs under it (CSS content area): a nested family, size
	// or fallback font does not change it. Without it, each glyph's font
	// gives the box.
	fnt, err := fe.textFont(t)
	if err != nil {
		bag.Logger.Error("Cannot load the face for an inline background", "error", err)
	}
	if fnt != nil {
		yoffset, _ := t.Settings[SettingYOffset].(bag.ScaledPoint)
		lineShift, _ := t.Settings[SettingLineShift].(bag.ScaledPoint)
		sb := &spaceBox{font: fnt, yoffset: yoffset + lineShift}
		if m, ok := t.Settings[SettingLineModel].(node.BackgroundAreaModel); ok {
			sb.ht, sb.dp = m.BackgroundArea(fnt)
			sb.banded = true
		}
		bgStart.SetAttribute(attrInlineBackgroundBox, sb)
	}
	return bgStart
}

// inlineBackgroundStop returns the marker that closes the box of bgStart.
func inlineBackgroundStop(bgStart *node.StartStop) *node.StartStop {
	bgStop := node.NewStartStop()
	bgStop.Action = node.ActionUserSetting
	bgStop.StartNode = bgStart
	bgStop.SetAttribute(attrInlineBackground, nil)
	return bgStop
}

// backgroundColorOf resolves a SettingBackgroundColor value, which is either
// a colour name (CSS keyword or a colour defined on the document) or a
// *color.Color. Anything else, including an unknown name, yields nil, and so
// does the color space none (CSS transparent): there is nothing to paint.
func (fe *Document) backgroundColorOf(v any) *color.Color {
	var col *color.Color
	switch t := v.(type) {
	case *color.Color:
		if t != nil && t.Space != color.ColorNone {
			fe.useColor(t)
		}
		col = t
	case string:
		col = fe.GetColor(t)
	}
	if col == nil || col.Space == color.ColorNone {
		return nil
	}
	return col
}

// sameColor reports whether two colours paint the same. Inherited settings
// share the pointer, an explicitly repeated colour compares equal by value.
func sameColor(a, b *color.Color) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

// firstInked walks forward from start to the first node that puts ink on the
// line, so a background continued from the previous line does not start at the
// margin: a centred or right-aligned line begins with the alignment glue.
func firstInked(start, stop node.Node) node.Node {
	for e := start; e != nil; e = e.Next() {
		switch e.(type) {
		case *node.Glue, *node.Penalty:
			if e == stop {
				return start
			}
		default:
			return e
		}
	}
	return start
}

// bgSegment is one filled rectangle of an inline background: a run of nodes
// whose glyphs share the same font box.
type bgSegment struct {
	start, stop node.Node
	wd, ht, dp  bag.ScaledPoint
	// hasGlyph is false while the box is still the fallback taken from the
	// dimensions of non-glyph nodes.
	hasGlyph bool
}

// drawBackground fills the box behind the nodes from start to stop with col
// and returns the list head, which changes when start is the head. The box is
// the CSS content area of the font, by area the em box or its ascent and
// descent (BackgroundArea), not the ink of the glyphs, so "ace" and "Alpha"
// in the same span get the same box. With box, the font of the Text that
// carries the background, that font gives the box for the whole run, as in
// CSS: a nested Text in another family or size, or a glyph from a fallback
// font, does not change it, and a larger one overflows it. Its vertical
// offset (vertical-align on that Text) moves the box; a nested one does not.
// When the line model of that Text decided the box (box.banded), its band
// replaces the font's box and area is not used.
//
// Without box, the font of each glyph gives the box, and where it changes
// within the run the box is split so that each part fits its own text; glyphs
// raised or lowered by vertical-align carry the box with them. A space set
// under the background has its font's box like a glyph (attrSpaceBox), so a
// run of spaces alone is painted too; kerns, markers and other spaces belong
// to the part before them, or to the first part when nothing precedes them. A
// run without any glyph or such space, an inline image say, falls back to the
// dimensions of its nodes.
func drawBackground(head, start, stop node.Node, col *color.Color, area BackgroundArea, box *spaceBox) node.Node {
	var segs []*bgSegment
	var cur *bgSegment
	for e := start; e != nil; e = e.Next() {
		wd, ht, dp := e.Sizes(node.Horizontal)
		var f *font.Font
		var yoffset bag.ScaledPoint
		if box != nil {
			f, yoffset = box.font, box.yoffset
		} else if g, ok := e.(*node.Glyph); ok && g.Font != nil {
			f, yoffset = g.Font, g.YOffset
		} else if v, ok := e.GetAttribute(attrSpaceBox); ok {
			if sb, ok := v.(*spaceBox); ok && sb.font != nil {
				f, yoffset = sb.font, sb.yoffset
			}
		}
		if f != nil {
			if box != nil && box.banded {
				ht, dp = box.ht, box.dp
			} else {
				ht, dp = fontBox(f, area)
			}
			ht, dp = yoffset+ht, dp-yoffset
			switch {
			case cur == nil:
				cur = &bgSegment{start: e}
				segs = append(segs, cur)
			case !cur.hasGlyph:
				// The leading non-glyph nodes join this glyph's part.
			case cur.ht != ht || cur.dp != dp:
				cur = &bgSegment{start: e}
				segs = append(segs, cur)
			}
			cur.hasGlyph = true
			cur.ht, cur.dp = ht, dp
		} else {
			if cur == nil {
				cur = &bgSegment{start: e}
				segs = append(segs, cur)
			}
			if !cur.hasGlyph {
				cur.ht = max(cur.ht, ht)
				cur.dp = max(cur.dp, dp)
			}
		}
		cur.stop = e
		cur.wd += wd
		if e == stop {
			break
		}
	}
	for _, seg := range segs {
		if seg.wd <= 0 || seg.ht+seg.dp <= 0 {
			continue
		}
		pd := pdfdraw.NewStandalone().ColorNonstroking(*col).Rect(0, -seg.dp, seg.wd, seg.ht+seg.dp).Fill()
		r := node.NewRule()
		r.Hide = true
		r.Pre = pd.String()
		r.Attributes = node.H{"origin": "inline background"}
		head = node.InsertBefore(head, seg.start, r)
	}
	return head
}

// fontBox is the height above and the depth below the baseline of a font's
// box for an inline background.
func fontBox(f *font.Font, area BackgroundArea) (ht, dp bag.ScaledPoint) {
	if area == BackgroundAreaAscentDescent {
		if a, d := f.ContentAscent, f.ContentDescent; a+d > 0 {
			return a, d
		}
	}
	return f.Size - f.Depth, f.Depth
}

// postLinebreakBackground paints the inline backgrounds of a paragraph. Boxes
// open at the end of a line continue on the next one, so the stack of open
// boxes lives in one styles value shared by all lines of the paragraph.
func postLinebreakBackground(vl *node.VList) {
	st := &styles{}
	for e := vl.List; e != nil; e = e.Next() {
		if hl, ok := e.(*node.HList); ok {
			hl.List = postLinebreakBackgroundLine(hl.List, st)
		}
	}
}

// postLinebreakBackgroundLine paints the inline backgrounds on one line, the
// node list n, and returns its new head. Inner boxes are drawn after outer
// ones and therefore on top of them. A box nested in the line (an inline
// block, a leader pattern) is a line of its own with its own stack: a box
// open around it is drawn across it, never into it.
func postLinebreakBackgroundLine(n node.Node, st *styles) node.Node {
	head := n
	var tail node.Node
	for e := n; e != nil; e = e.Next() {
		tail = e
		switch t := e.(type) {
		case *node.HList:
			t.List = postLinebreakBackgroundLine(t.List, &styles{})
		case *node.VList:
			postLinebreakBackground(t)
		case *node.StartStop:
			v, ok := t.GetAttribute(attrInlineBackground)
			if !ok {
				continue
			}
			if col, ok := v.(*color.Color); ok && col != nil {
				area, _ := t.Attributes[attrInlineBackgroundArea].(BackgroundArea)
				box, _ := t.Attributes[attrInlineBackgroundBox].(*spaceBox)
				st.backgrounds = append(st.backgrounds, &inlineBackground{col: col, area: area, box: box, start: t})
				continue
			}
			// The closer. Boxes are properly nested, so it closes the
			// innermost open one.
			if len(st.backgrounds) == 0 {
				continue
			}
			bg := st.backgrounds[len(st.backgrounds)-1]
			st.backgrounds = st.backgrounds[:len(st.backgrounds)-1]
			start := bg.start
			if start == nil {
				start = firstInked(head, t)
			}
			head = drawBackground(head, start, t, bg.col, bg.area, bg.box)
		}
	}
	// Whatever is still open runs to the end of the line and continues on the
	// next one. Outer boxes first, so that inner ones are painted on top.
	for _, bg := range st.backgrounds {
		start := bg.start
		if start == nil {
			start = firstInked(head, tail)
		}
		head = drawBackground(head, start, lastInked(start, tail), bg.col, bg.area, bg.box)
		bg.start = nil
	}
	return head
}
