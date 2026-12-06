package subset

import (
	"encoding/binary"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// glyf instancing, ported from HarfBuzz' OT/glyf (Glyph.hh get_points,
// compile_bytes_with_deltas, compile_header_bytes, update_mtx;
// SimpleGlyph.hh and CompositeGlyph.hh compile_bytes_with_deltas): every
// glyph is recompiled with the gvar deltas at the instance, its bounding
// box and the metrics (advances and side bearings from the phantom
// points) are recomputed, and so are the font bounding box and the maxp
// maxima.

// Limits of the glyph graph.
// HarfBuzz equivalent: hb-limits.hh:57, :115, :153
const (
	glyfMaxNestingLevel = 64
	glyfMaxEdgeCount    = 16384
	glyfMaxPoints       = 200000
)

// Phantom points.
// HarfBuzz equivalent: phantom_point_index_t in OT/glyf/Glyph.hh:19-26
const (
	phantomLeft   = 0
	phantomRight  = 1
	phantomTop    = 2
	phantomBottom = 3
	phantomCount  = 4
)

// More flags of simple glyphs and composite records.
// HarfBuzz equivalent: OT/glyf/SimpleGlyph.hh:14-25,
// OT/glyf/CompositeGlyph.hh:16-33
const (
	simpleFlagOnCurve       = 0x01
	simpleFlagOverlapSimple = 0x40
	simpleFlagCubic         = 0x80

	compositeArgsAreXYValues       = 0x0002
	compositeUseMyMetrics          = 0x0200
	compositeScaledComponentOffset = 0x0800
	compositeUnscaledComponentOff  = 0x1000
)

// decycler is hb_decycler_t: Brent's cycle detection over the stack of
// composite levels. Each level is a node; a value is compared only with
// the tortoise node's value.
// HarfBuzz equivalent: hb-decycler.hh:87-163
type decycler struct {
	values        []ot.GlyphID
	tortoise      int
	tortoiseAwake bool
}

// push is the hb_decycler_node_t constructor; it returns the node index.
func (d *decycler) push() int {
	d.tortoiseAwake = !d.tortoiseAwake
	if len(d.values) == 0 {
		d.tortoise = 0
	} else if d.tortoiseAwake {
		d.tortoise++
	}
	d.values = append(d.values, 0)
	return len(d.values) - 1
}

// pop is the hb_decycler_node_t destructor.
func (d *decycler) pop() {
	d.values = d.values[:len(d.values)-1]
	if d.tortoiseAwake {
		d.tortoise--
	}
	d.tortoiseAwake = !d.tortoiseAwake
}

// visit is hb_decycler_node_t::visit: false on a cycle.
func (d *decycler) visit(node int, value ot.GlyphID) bool {
	d.values[node] = value
	if d.tortoise == node {
		return true
	}
	return d.values[d.tortoise] != value
}

// glyfInstancer instances the glyphs of a plan.
type glyfInstancer struct {
	p      *Plan
	coords []int // the font's normalized coordinates, nil when all zero
	gvar   *ot.Gvar
	vmtx   *ot.Vmtx
	upem   int

	// scratch (hb_glyf_scratch_t): the component offsets of the
	// composite levels and the decycler.
	compPoints []ot.ContourPoint
	decycler   decycler
	edgeCount  int
}

// newGlyfInstancer returns the instancer of a plan with
// normalized_coords, set to the instance like _create_font_for_instancing
// does: the coordinates of a font with the variations of
// user_axes_location.
// HarfBuzz equivalent: glyf::_create_font_for_instancing in
// OT/glyf/glyf.hh:742-778, and the coords handling of Glyph::get_points
// in Glyph.hh:344-356
func (p *Plan) newGlyfInstancer() *glyfInstancer {
	gi := &glyfInstancer{p: p, upem: p.upem()}
	for _, c := range p.fontCoords {
		if c != 0 {
			gi.coords = p.fontCoords
			break
		}
	}
	if gi.coords != nil {
		gi.gvar = p.gvar
	}
	if vhea, err := p.source.TableData(ot.TagVhea); err == nil && len(vhea) >= 36 {
		if data, err := p.source.TableData(ot.TagVmtx); err == nil {
			gi.vmtx, _ = ot.ParseVmtx(data, int(binary.BigEndian.Uint16(vhea[34:])), p.source.NumGlyphs())
		}
	}
	return gi
}

// upem is hb_face_get_upem: unitsPerEm of head, 1000 if it is invalid.
func (p *Plan) upem() int {
	head, err := p.source.TableData(ot.TagHead)
	if err != nil || len(head) < 20 {
		return 1000
	}
	upem := int(binary.BigEndian.Uint16(head[18:]))
	if upem < 16 || upem > 16384 {
		return 1000
	}
	return upem
}

// leadingBearingsAndAdvances returns the metrics of a glyph without
// variations: the left side bearing and advance from hmtx, the top side
// bearing and advance height from vmtx (0 and the upem without vmtx).
// HarfBuzz equivalent: hmtxvmtx::accelerator_t::get_leading_bearing_without_var_unscaled
// and get_advance_without_var_unscaled in hb-ot-hmtx-table.hh:315-345
func (gi *glyfInstancer) metricsWithoutVar(gid ot.GlyphID) (lsb, hAdv, tsb, vAdv int) {
	if h := gi.p.hmtx; h != nil {
		lsb = int(h.GetLsb(gid))
		hAdv = int(h.GetAdvanceWidth(gid))
	}
	if gi.vmtx != nil {
		tsb = int(gi.vmtx.GetTsb(gid))
		vAdv = int(gi.vmtx.GetAdvanceHeight(gid))
	} else {
		vAdv = gi.upem // default_advance of the vertical direction
	}
	return
}

// glyphHeader returns numberOfContours and the bounding box of a glyph,
// zeros for bytes shorter than the header (the Null GlyphHeader).
func glyphHeader(b []byte) (numContours int, xMin, yMin, xMax, yMax int) {
	if len(b) < glyphHeaderSize {
		return
	}
	i16 := func(off int) int { return int(int16(binary.BigEndian.Uint16(b[off:]))) }
	return i16(0), i16(2), i16(4), i16(6), i16(8)
}

// simpleContourPoints appends the points of a simple glyph to points.
// HarfBuzz equivalent: SimpleGlyph::get_contour_points, read_flags and
// read_points in OT/glyf/SimpleGlyph.hh:126-224 (extended false)
func simpleContourPoints(b []byte, points *[]ot.ContourPoint) bool {
	numContours := int(int16(binary.BigEndian.Uint16(b)))
	endPts := glyphHeaderSize
	// One extra item at the end, for the instruction count.
	if endPts+2*(numContours+1) > len(b) {
		return false
	}
	numPoints := int(binary.BigEndian.Uint16(b[endPts+2*(numContours-1):])) + 1
	if numPoints < numContours {
		return false
	}
	oldLength := len(*points)
	*points = append(*points, make([]ot.ContourPoint, numPoints)...)
	pts := (*points)[oldLength:]
	for i := 0; i < numContours; i++ {
		e := int(binary.BigEndian.Uint16(b[endPts+2*i:]))
		if e < len(pts) {
			pts[e].IsEndPoint = true
		}
	}
	// Skip the instructions.
	p := endPts + 2*(numContours+1) + int(binary.BigEndian.Uint16(b[endPts+2*numContours:]))
	end := len(b)
	if p >= end {
		return false
	}
	// read_flags
	for i := 0; i < numPoints; {
		if p+1 > end {
			return false
		}
		flag := b[p] &^ simpleFlagCubic
		p++
		pts[i].Flag = flag
		i++
		if flag&simpleFlagRepeat != 0 {
			if p+1 > end {
				return false
			}
			stop := min(i+int(b[p]), numPoints)
			p++
			for ; i < stop; i++ {
				pts[i].Flag = flag
			}
		}
	}
	// read_points
	readPoints := func(isX bool, shortFlag, sameFlag uint8) bool {
		v := 0
		for i := range pts {
			flag := pts[i].Flag
			if flag&shortFlag != 0 {
				if p+1 > end {
					return false
				}
				if flag&sameFlag != 0 {
					v += int(b[p])
				} else {
					v -= int(b[p])
				}
				p++
			} else if flag&sameFlag == 0 {
				if p+2 > end {
					return false
				}
				v += int(int16(binary.BigEndian.Uint16(b[p:])))
				p += 2
			}
			if isX {
				pts[i].X = float32(v)
			} else {
				pts[i].Y = float32(v)
			}
		}
		return true
	}
	return readPoints(true, simpleFlagXShort, simpleFlagXSame) &&
		readPoints(false, simpleFlagYShort, simpleFlagYSame)
}

// compositeRecord is a CompositeGlyphRecord at off in the glyph bytes b.
type compositeRecord struct {
	b   []byte
	off int
}

func (r compositeRecord) flags() uint16    { return binary.BigEndian.Uint16(r.b[r.off:]) }
func (r compositeRecord) size() int        { return compositeRecordSize(r.flags()) }
func (r compositeRecord) gid() ot.GlyphID  { return ot.GlyphID(binary.BigEndian.Uint16(r.b[r.off+2:])) }
func (r compositeRecord) isAnchored() bool { return r.flags()&compositeArgsAreXYValues == 0 }
func (r compositeRecord) useMyMetrics() bool {
	return r.flags()&compositeUseMyMetrics != 0
}

// scaledOffsets is CompositeGlyphRecord::scaled_offsets.
func (r compositeRecord) scaledOffsets() bool {
	return r.flags()&(compositeScaledComponentOffset|compositeUnscaledComponentOff) == compositeScaledComponentOffset
}

// args returns the position of arg1 and arg2.
func (r compositeRecord) argsOffset() int { return r.off + 4 }

// anchorPoints returns the point numbers of an anchored component.
// HarfBuzz equivalent: CompositeGlyphRecord::get_anchor_points in
// OT/glyf/CompositeGlyph.hh:68-84
func (r compositeRecord) anchorPoints() (p1, p2 int) {
	a := r.argsOffset()
	if r.flags()&compositeArg1And2AreWords != 0 {
		return int(binary.BigEndian.Uint16(r.b[a:])), int(binary.BigEndian.Uint16(r.b[a+2:]))
	}
	return int(r.b[a]), int(r.b[a+1])
}

// transformation returns the matrix and the offset of the component, the
// offset marked as an end point (for IUP).
// HarfBuzz equivalent: CompositeGlyphRecord::get_transformation in
// OT/glyf/CompositeGlyph.hh:224-268
func (r compositeRecord) transformation() (m [4]float32, trans ot.ContourPoint) {
	m = [4]float32{1, 0, 0, 1}
	flags := r.flags()
	p := r.argsOffset()
	var tx, ty int
	if flags&compositeArg1And2AreWords != 0 {
		tx = int(int16(binary.BigEndian.Uint16(r.b[p:])))
		ty = int(int16(binary.BigEndian.Uint16(r.b[p+2:])))
		p += 4
	} else {
		tx = int(int8(r.b[p]))
		ty = int(int8(r.b[p+1]))
		p += 2
	}
	if r.isAnchored() {
		tx, ty = 0, 0
	}
	trans = ot.ContourPoint{X: float32(tx), Y: float32(ty), IsEndPoint: true}
	f2 := func(i int) float32 { return float32(int16(binary.BigEndian.Uint16(r.b[p+2*i:]))) / 16384 }
	switch {
	case flags&compositeHaveScale != 0:
		m[0] = f2(0)
		m[3] = m[0]
	case flags&compositeHaveXAndYScale != 0:
		m[0] = f2(0)
		m[3] = f2(1)
	case flags&compositeHaveTwoByTwo != 0:
		m[0], m[1], m[2], m[3] = f2(0), f2(1), f2(2), f2(3)
	}
	return
}

// compositeRecordsOf returns the component records of a composite glyph.
func compositeRecordsOf(b []byte) []compositeRecord {
	var recs []compositeRecord
	for _, off := range compositeRecords(b) {
		recs = append(recs, compositeRecord{b: b, off: off})
	}
	return recs
}

// translatePoints adds trans to the points.
// HarfBuzz equivalent: CompositeGlyphRecord::translate in
// OT/glyf/CompositeGlyph.hh:96-118
func translatePoints(trans ot.ContourPoint, points []ot.ContourPoint) {
	switch {
	case trans.X != 0 && trans.Y != 0:
		for i := range points {
			points[i].X += trans.X
			points[i].Y += trans.Y
		}
	case trans.X != 0:
		for i := range points {
			points[i].X += trans.X
		}
	case trans.Y != 0:
		for i := range points {
			points[i].Y += trans.Y
		}
	}
}

// transformPoints applies the matrix and the offset of a component.
// HarfBuzz equivalent: CompositeGlyphRecord::transform and
// transform_points in OT/glyf/CompositeGlyph.hh:87-134
func transformPoints(r compositeRecord, points []ot.ContourPoint, m [4]float32, trans ot.ContourPoint) {
	transform := func() {
		if m[0] != 1 || m[1] != 0 || m[2] != 0 || m[3] != 1 {
			for i := range points {
				points[i].Transform(m)
			}
		}
	}
	if r.scaledOffsets() {
		translatePoints(trans, points)
		transform()
	} else {
		transform()
		translatePoints(trans, points)
	}
}

// getPoints appends the points of a glyph with the deltas of the instance
// applied and the four phantom points to allPoints, recursing into
// components. With pointsWithDeltas, a top-level composite stores its
// component offsets and phantom points there. info and
// compositeContours collect the maxp maxima.
// HarfBuzz equivalent: Glyph::get_points in OT/glyf/Glyph.hh:319-546
// (phantom_only false, no budget)
func (gi *glyfInstancer) getPoints(gid ot.GlyphID, b []byte, allPoints, pointsWithDeltas *[]ot.ContourPoint,
	info *headMaxpInfo, compositeContours *uint, shiftPointsHori, useMyMetrics bool, depth int) bool {
	if depth > glyfMaxNestingLevel {
		return false
	}
	if gi.edgeCount > glyfMaxEdgeCount {
		return false
	}
	gi.edgeCount++

	if info != nil {
		info.maxComponentDepth = max(info.maxComponentDepth, uint(depth))
	}

	typ := glyphTypeOf(b)
	numContours, xMin, _, _, yMax := glyphHeader(b)
	points := &gi.compPoints
	if typ == glyphSimple {
		points = allPoints
	}
	oldLength := len(*points)

	var recs []compositeRecord
	switch typ {
	case glyphSimple:
		if depth == 0 && info != nil {
			info.maxContours = max(info.maxContours, uint(numContours))
		}
		if depth > 0 && compositeContours != nil {
			*compositeContours += uint(numContours)
		}
		if !simpleContourPoints(b, allPoints) {
			return false
		}
	case glyphComposite:
		recs = compositeRecordsOf(b)
		for _, r := range recs {
			_, trans := r.transformation()
			*points = append(*points, trans)
		}
	}

	// Phantom points. A component glyph ID beyond the font is the empty
	// Glyph () of glyph_for_gid, whose gid is -1: no metrics, no deltas.
	valid := int(gid) < gi.p.source.NumGlyphs()
	lsb, hAdv, tsb, vAdv := 0, 0, 0, 0
	if valid {
		lsb, hAdv, tsb, vAdv = gi.metricsWithoutVar(gid)
	} else if gi.vmtx == nil {
		vAdv = gi.upem
	}
	hDelta := xMin - lsb
	vOrig := yMax + tsb
	*points = append(*points, make([]ot.ContourPoint, phantomCount)...)
	phantoms := (*points)[len(*points)-phantomCount:]
	phantoms[phantomLeft].X = float32(hDelta)
	phantoms[phantomRight].X = float32(hAdv + hDelta)
	phantoms[phantomTop].Y = float32(vOrig)
	phantoms[phantomBottom].Y = float32(vOrig - vAdv)

	if gi.coords != nil && valid {
		if !gi.gvar.ApplyDeltasToPoints(gid, gi.coords, (*points)[oldLength:]) {
			*points = (*points)[:oldLength]
			return false
		}
	}

	// Used by the composite to compute the new offsets, so the child
	// glyphs' points are not needed.
	if pointsWithDeltas != nil && depth == 0 && typ == glyphComposite {
		*pointsWithDeltas = append((*pointsWithDeltas)[:0], *points...)
	}

	var shift float32
	switch typ {
	case glyphSimple:
		if depth == 0 && info != nil {
			info.maxPoints = max(info.maxPoints, uint(len(*allPoints)-oldLength-4))
		}
		shift = phantoms[phantomLeft].X
	case glyphComposite:
		if !gi.compositePoints(recs, points, oldLength, allPoints, pointsWithDeltas, info, compositeContours, shiftPointsHori, useMyMetrics, depth) {
			*points = (*points)[:oldLength]
			return false
		}
		phantoms = (*allPoints)[len(*allPoints)-phantomCount:]
		shift = phantoms[phantomLeft].X
	case glyphEmpty:
		*allPoints = append(*allPoints, phantoms...)
		shift = phantoms[phantomLeft].X
		*points = (*points)[:oldLength]
	}

	if depth == 0 && shiftPointsHori && shift != 0 {
		// Undocumented rasterizer behavior: shift points horizontally by
		// the updated left side bearing.
		for i := range *allPoints {
			(*allPoints)[i].X -= shift
		}
	}
	return true
}

// compositePoints is the COMPOSITE branch of get_points after the deltas:
// the points of each component, transformed, with this level's phantom
// points appended to allPoints at the end.
// HarfBuzz equivalent: OT/glyf/Glyph.hh:457-526
func (gi *glyfInstancer) compositePoints(recs []compositeRecord, points *[]ot.ContourPoint, oldLength int,
	allPoints, pointsWithDeltas *[]ot.ContourPoint, info *headMaxpInfo, compositeContours *uint,
	shiftPointsHori, useMyMetrics bool, depth int) bool {
	startPoint := len(*allPoints)
	node := gi.decycler.push()
	defer gi.decycler.pop()

	compIndex := 0
	for _, r := range recs {
		itemGID := r.gid()
		if !gi.decycler.visit(node, itemGID) {
			compIndex++
			continue
		}
		copyMetrics := useMyMetrics && r.useMyMetrics()
		oldCount := len(*allPoints)

		child := gi.p.glyf.GetGlyphBytes(itemGID)
		if !gi.getPoints(itemGID, child, allPoints, pointsWithDeltas, info, compositeContours, shiftPointsHori, useMyMetrics, depth+1) {
			return false
		}
		// points might have been reallocated.
		phantoms := (*points)[len(*points)-phantomCount:]
		compPts := (*allPoints)[oldCount:]

		// Copy the phantom points of a USE_MY_METRICS component.
		if copyMetrics {
			copy(phantoms, compPts[len(compPts)-phantomCount:])
		}

		m, _ := r.transformation()
		transformPoints(r, compPts, m, (*points)[oldLength+compIndex])

		if r.isAnchored() {
			p1, p2 := r.anchorPoints()
			if p1 < len(*allPoints)-startPoint && p2 < len(compPts) {
				delta := ot.ContourPoint{
					X: (*allPoints)[startPoint+p1].X - compPts[p2].X,
					Y: (*allPoints)[startPoint+p1].Y - compPts[p2].Y,
				}
				translatePoints(delta, compPts)
			}
		}

		*allPoints = (*allPoints)[:len(*allPoints)-phantomCount]
		if len(*allPoints) > glyfMaxPoints {
			return false
		}
		compIndex++
	}

	if info != nil && depth == 0 {
		if compositeContours != nil {
			info.maxCompositeContours = max(info.maxCompositeContours, *compositeContours)
		}
		info.maxCompositePoints = max(info.maxCompositePoints, uint(len(*allPoints)))
		info.maxComponentElements = max(info.maxComponentElements, uint(compIndex))
	}
	phantoms := (*points)[len(*points)-phantomCount:]
	*allPoints = append(*allPoints, phantoms...)
	*points = (*points)[:oldLength]
	return true
}

// int16Round is hb_clamp_to<int16_t> (roundf (v)).
func int16Round(v float32) int {
	return max(-32768, min(32767, int(roundf32(v))))
}

// intRound is hb_clamp_to<int> (roundf (v)).
func intRound(v float32) int {
	return int(roundf32(v))
}

// compileSimpleWithDeltas encodes the points of a simple glyph (without
// the glyph header); the instructions are kept unless noHinting.
// HarfBuzz equivalent: SimpleGlyph::compile_bytes_with_deltas,
// encode_coord and encode_flag in OT/glyf/SimpleGlyph.hh:226-348
func compileSimpleWithDeltas(b []byte, allPoints []ot.ContourPoint, noHinting bool) []byte {
	numContours, _, _, _, _ := glyphHeader(b)
	if numContours == 0 || len(allPoints) <= 4 {
		return nil
	}
	numPoints := len(allPoints) - 4

	flags := make([]byte, 0, numPoints)
	xCoords := make([]byte, 0, 2*numPoints)
	yCoords := make([]byte, 0, 2*numPoints)
	encodeCoord := func(value int, flag *uint8, shortFlag, sameFlag uint8, coords []byte) []byte {
		switch {
		case value == 0:
			*flag |= sameFlag
		case value >= -255 && value <= 255:
			*flag |= shortFlag
			if value > 0 {
				*flag |= sameFlag
			} else {
				value = -value
			}
			coords = append(coords, uint8(value))
		default:
			v := int16(value)
			coords = append(coords, byte(uint16(v)>>8), byte(v))
		}
		return coords
	}

	lastflag, repeat := uint(255), uint(0)
	prevX, prevY := 0, 0
	for i := 0; i < numPoints; i++ {
		flag := allPoints[i].Flag & (simpleFlagOnCurve | simpleFlagOverlapSimple | simpleFlagCubic)
		curX := int16Round(allPoints[i].X)
		curY := int16Round(allPoints[i].Y)
		xCoords = encodeCoord(curX-prevX, &flag, simpleFlagXShort, simpleFlagXSame, xCoords)
		yCoords = encodeCoord(curY-prevY, &flag, simpleFlagYShort, simpleFlagYSame, yCoords)
		// encode_flag
		if uint(flag) == lastflag && repeat != 255 {
			repeat++
			if repeat == 1 {
				flags = append(flags, flag)
			} else {
				n := len(flags)
				flags[n-2] = flag | simpleFlagRepeat
				flags[n-1] = uint8(repeat)
			}
		} else {
			repeat = 0
			flags = append(flags, flag)
		}
		prevX, prevY = curX, curY
		lastflag = uint(flag)
	}

	lenBeforeInstrs := 2*numContours + 2
	src := b[glyphHeaderSize:]
	out := make([]byte, 0, lenBeforeInstrs+len(flags)+len(xCoords)+len(yCoords)+simpleInstructionsLength(b))
	out = append(out, src[:lenBeforeInstrs]...)
	if !noHinting {
		n := simpleInstructionsLength(b)
		out = append(out, src[lenBeforeInstrs:lenBeforeInstrs+n]...)
	}
	out = append(out, flags...)
	out = append(out, xCoords...)
	return append(out, yCoords...)
}

// compileCompositeWithDeltas writes the component records of a composite
// glyph (without the glyph header) with the offsets from
// pointsWithDeltas; anchored components and the instructions are copied.
// HarfBuzz equivalent: CompositeGlyph::compile_bytes_with_deltas in
// OT/glyf/CompositeGlyph.hh:367-428, CompositeGlyphRecord::compile_with_point
// in :146-210
func compileCompositeWithDeltas(source []byte, pointsWithDeltas []ot.ContourPoint) ([]byte, bool) {
	numContours, _, _, _, _ := glyphHeader(source)
	if len(source) <= glyphHeaderSize || numContours != -1 {
		return nil, true
	}
	out := make([]byte, 0, 2*(len(source)-glyphHeaderSize))
	sourceCompLen := 0
	for i, r := range compositeRecordsOf(source) {
		// The last 4 points are phantom points.
		if i >= len(pointsWithDeltas)-4 {
			return nil, false
		}
		compLen := r.size()
		rec := source[r.off : r.off+compLen]
		if r.isAnchored() {
			out = append(out, rec...)
		} else {
			pt := pointsWithDeltas[i]
			lenBeforeVal := 4
			newX, newY := int16Round(pt.X), int16Round(pt.Y)
			switch {
			case r.flags()&compositeArg1And2AreWords != 0:
				start := len(out)
				out = append(out, rec...)
				binary.BigEndian.PutUint16(out[start+lenBeforeVal:], uint16(int16(newX)))
				binary.BigEndian.PutUint16(out[start+lenBeforeVal+2:], uint16(int16(newY)))
			case newX <= 127 && newX >= -128 && newY <= 127 && newY >= -128:
				start := len(out)
				out = append(out, rec...)
				out[start+lenBeforeVal] = byte(int8(newX))
				out[start+lenBeforeVal+1] = byte(int8(newY))
			default:
				// The new offset overflows int8: switch to words.
				start := len(out)
				out = append(out, rec[:lenBeforeVal]...)
				binary.BigEndian.PutUint16(out[start:], r.flags()|compositeArg1And2AreWords)
				out = binary.BigEndian.AppendUint16(out, uint16(int16(newX)))
				out = binary.BigEndian.AppendUint16(out, uint16(int16(newY)))
				out = append(out, rec[lenBeforeVal+2:]...)
			}
		}
		sourceCompLen += compLen
	}
	// Copy the instructions, if any.
	sourceLen := len(source) - glyphHeaderSize
	if sourceLen > sourceCompLen {
		out = append(out, source[glyphHeaderSize+sourceCompLen:]...)
	}
	return out, true
}

// instanceGlyph recompiles a subset glyph at the instance: g.destStart
// becomes the new glyph header (or the instructions of an empty glyph),
// g.destEnd the rest. It updates the metrics and maxima in m.
// HarfBuzz equivalent: Glyph::compile_bytes_with_deltas in
// OT/glyf/Glyph.hh:229-313
func (gi *glyfInstancer) instanceGlyph(g *subsetGlyph, source []byte, m *instanceMetrics) bool {
	p := gi.p
	typ := glyphTypeOf(source)
	notdefEmpty := g.oldGID == 0 && p.input.Flags&FlagNotdefOutline == 0
	var info *headMaxpInfo = &m.head
	compositeContours := new(uint)
	// No head/maxp values for empty glyphs and for the .notdef glyph
	// without FlagNotdefOutline.
	if typ == glyphEmpty || notdefEmpty {
		info = nil
		compositeContours = nil
	}

	gi.compPoints = gi.compPoints[:0]
	gi.decycler = decycler{}
	gi.edgeCount = 0
	var allPoints, pointsWithDeltas []ot.ContourPoint
	if !gi.getPoints(g.oldGID, source, &allPoints, &pointsWithDeltas, info, compositeContours, false, false, 0) {
		return false
	}

	// The .notdef glyph is set to empty: only its metrics are updated.
	if notdefEmpty {
		typ = glyphEmpty
		g.destStart, g.destEnd = nil, nil
	}

	noHinting := p.input.Flags&FlagNoHinting != 0
	switch typ {
	case glyphComposite:
		out, ok := compileCompositeWithDeltas(g.destStart, pointsWithDeltas)
		if !ok {
			return false
		}
		g.destEnd = out
	case glyphSimple:
		g.destEnd = compileSimpleWithDeltas(source, allPoints, noHinting)
	case glyphEmpty:
		g.destStart, g.destEnd = nil, nil
		// Zero-contour glyphs may carry instructions for phantom points.
		if numContours, _, _, _, _ := glyphHeader(source); !noHinting && len(source) >= glyphHeaderSize && numContours == 0 {
			if n := simpleInstructionsLength(source); n != 0 {
				length := simpleInstructionLenOffset(source) + 2 + n
				g.destStart = append([]byte(nil), source[:length]...)
			}
		}
	}

	gi.compileHeaderBytes(g, source, typ, allPoints, m)
	return true
}

// compileHeaderBytes computes the bounding box of the instanced points,
// writes the glyph header to g.destStart (not for empty glyphs) and
// updates the metrics.
// HarfBuzz equivalent: Glyph::compile_header_bytes in
// OT/glyf/Glyph.hh:176-227
func (gi *glyfInstancer) compileHeaderBytes(g *subsetGlyph, source []byte, typ glyphType, allPoints []ot.ContourPoint, m *instanceMetrics) {
	var xMin, xMax, yMin, yMax float32
	if len(allPoints) > 4 {
		xMin, xMax = allPoints[0].X, allPoints[0].X
		yMin, yMax = allPoints[0].Y, allPoints[0].Y
		for _, pt := range allPoints[1 : len(allPoints)-4] {
			xMin = min(xMin, pt.X)
			xMax = max(xMax, pt.X)
			yMin = min(yMin, pt.Y)
			yMax = max(yMax, pt.Y)
		}
	}
	// Destined for 16-bit fields.
	rxMin, rxMax := int16Round(xMin), int16Round(xMax)
	ryMin, ryMax := int16Round(yMin), int16Round(yMax)

	gi.updateMtx(g.newGID, typ, rxMin, rxMax, ryMin, ryMax, allPoints, m)

	if typ != glyphEmpty {
		m.head.xMin = min(m.head.xMin, rxMin)
		m.head.yMin = min(m.head.yMin, ryMin)
		m.head.xMax = max(m.head.xMax, rxMax)
		m.head.yMax = max(m.head.yMax, ryMax)
	}

	// Empty glyphs only include phantom points.
	if typ == glyphEmpty || len(allPoints) < 4 {
		return
	}
	header := make([]byte, glyphHeaderSize)
	copy(header, source[:2]) // numberOfContours
	binary.BigEndian.PutUint16(header[2:], uint16(int16(rxMin)))
	binary.BigEndian.PutUint16(header[4:], uint16(int16(ryMin)))
	binary.BigEndian.PutUint16(header[6:], uint16(int16(rxMax)))
	binary.BigEndian.PutUint16(header[8:], uint16(int16(ryMax)))
	g.destStart = header
}

// updateMtx stores the bounds and the metrics of a glyph from its
// phantom points.
// HarfBuzz equivalent: Glyph::update_mtx in OT/glyf/Glyph.hh:139-174
func (gi *glyfInstancer) updateMtx(newGID ot.GlyphID, typ glyphType, xMin, xMax, yMin, yMax int, allPoints []ot.ContourPoint, m *instanceMetrics) {
	if typ != glyphEmpty {
		m.boundsWidth[newGID] = uint32(xMax - xMin)
		m.boundsHeight[newGID] = uint32(yMax - yMin)
	}
	n := len(allPoints)
	leftSideX := allPoints[n-4].X
	rightSideX := allPoints[n-3].X
	topSideY := allPoints[n-2].Y
	bottomSideY := allPoints[n-1].Y

	horiAW := intRound(rightSideX - leftSideX)
	if horiAW < 0 {
		horiAW = 0
	}
	lsb := intRound(float32(xMin) - leftSideX)
	m.hmtxMap[newGID] = mtxEntry{advance: uint(horiAW), sb: lsb}
	// The flag is computed from the non-empty glyphs.
	if typ != glyphEmpty && lsb != xMin {
		m.head.allXMinIsLsb = false
	}

	vertAW := intRound(topSideY - bottomSideY)
	if vertAW < 0 {
		vertAW = 0
	}
	tsb := intRound(topSideY - float32(yMax))
	m.vmtxMap[newGID] = mtxEntry{advance: uint(vertAW), sb: tsb}
}

// instanceGlyphs recompiles the subset glyphs at the instance and sets
// the instance metrics of the plan.
// HarfBuzz equivalent: glyf::_populate_subset_glyphs in
// OT/glyf/glyf.hh:688-740 (the font branch)
func (p *Plan) instanceGlyphs(glyphs []subsetGlyph, sources [][]byte) bool {
	m := &instanceMetrics{
		hmtxMap:      make(map[ot.GlyphID]mtxEntry),
		vmtxMap:      make(map[ot.GlyphID]mtxEntry),
		boundsWidth:  make([]uint32, p.numOutputGlyphs),
		boundsHeight: make([]uint32, p.numOutputGlyphs),
		head:         headMaxpInfo{xMin: 0x7FFF, xMax: -0x7FFF, yMin: 0x7FFF, yMax: -0x7FFF, allXMinIsLsb: true},
	}
	for i := range m.boundsWidth {
		m.boundsWidth[i] = noBounds
		m.boundsHeight[i] = noBounds
	}
	gi := p.newGlyfInstancer()
	for i := range glyphs {
		if !gi.instanceGlyph(&glyphs[i], sources[i], m) {
			return false
		}
	}
	// All retained glyphs can be empty: no inverted sentinels in head.
	if m.head.xMin > m.head.xMax {
		m.head.xMin, m.head.xMax, m.head.yMin, m.head.yMax = 0, 0, 0, 0
	}
	p.instMetrics = m
	return true
}
