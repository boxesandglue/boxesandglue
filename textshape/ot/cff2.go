package ot

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// TagCFF2 is the table tag for CFF2 data.
var TagCFF2 = MakeTag('C', 'F', 'F', '2')

// CFF2 DICT operators that CFF1 does not have.
// https://learn.microsoft.com/en-us/typography/opentype/spec/cff2#table-9-top-dict-operator-entries
const (
	dictVsindex = 22 // Private DICT
	dictBlend   = 23 // Private DICT
	dictVstore  = 24 // Top DICT
)

// CFF2 CharString operators that Type 2 CharStrings do not have.
// https://learn.microsoft.com/en-us/typography/opentype/spec/cff2charstr
const (
	csVsindex = 15
	csBlend   = 16
)

// CFF2 represents a parsed CFF2 table, the outline format of variable
// OpenType fonts with PostScript outlines. It has no Name and String
// INDEX and no charset; every glyph belongs to a Font DICT of the
// FDArray, and its CharString may blend operands with the deltas of the
// ItemVariationStore.
// HarfBuzz equivalent: OT::cff2::accelerator_templ_t in hb-ot-cff2-table.hh:378-527
type CFF2 struct {
	data []byte

	// TopDictOps holds every operator of the Top DICT in font order.
	TopDictOps []DictOp
	// Offsets from the start of the table, 0 when the operator is missing.
	CharStringsOffset int
	FDArrayOffset     int
	FDSelectOffset    int
	VarStoreOffset    int

	GlobalSubrs [][]byte
	CharStrings [][]byte
	FDArray     []CFF2FontDict
	// FDSelect holds the Font DICT index of every glyph (formats 0, 3
	// and 4 expanded), nil when the font has no FDSelect or an invalid
	// one; then every glyph uses Font DICT 0. Use FDIndex.
	FDSelect []uint16

	// VarStore is the ItemVariationStore the CharStrings blend with, nil
	// when the font has none.
	VarStore *ItemVariationStore
	// VarStoreData holds the store as it appears in the font, without
	// the leading length field.
	VarStoreData []byte
}

// CFF2FontDict is one Font DICT of a CFF2 FDArray together with its
// Private DICT.
// HarfBuzz equivalent: cff2_font_dict_values_t and
// cff2_private_dict_values_base_t in hb-ot-cff2-table.hh:175-237
type CFF2FontDict struct {
	Ops        []DictOp // every operator of the Font DICT in font order
	Private    [2]int   // [size, offset]
	PrivateOps []DictOp // every operator of the Private DICT in font order
	// Subrs is the offset of the Local Subrs INDEX relative to the
	// Private DICT, 0 when there are none.
	Subrs      int
	LocalSubrs [][]byte
	// IVS is the VarData index the CharStrings of this Font DICT blend
	// with until a vsindex operator selects another (the vsindex of the
	// Private DICT, 0 by default).
	IVS int
}

// ParseCFF2 parses a CFF2 table. numGlyphs is the number of glyphs of the
// font (maxp); a CFF2 table with a different number of CharStrings is
// invalid, as in HarfBuzz.
// HarfBuzz equivalent: cff2::accelerator_templ_t constructor in
// hb-ot-cff2-table.hh:383-458
func ParseCFF2(data []byte, numGlyphs int) (*CFF2, error) {
	// HarfBuzz equivalent: cff2::sanitize in hb-ot-cff2-table.hh:369-375
	if len(data) < 5 {
		return nil, errors.New("CFF2: data too short")
	}
	if data[0] != 2 {
		return nil, fmt.Errorf("CFF2: unsupported version %d.%d", data[0], data[1])
	}
	hdrSize := int(data[2])
	topDictSize := int(binary.BigEndian.Uint16(data[3:]))
	if hdrSize+topDictSize > len(data) {
		return nil, errors.New("CFF2: Top DICT extends beyond the table")
	}

	c := &CFF2{data: data}

	// HarfBuzz equivalent: cff2_top_dict_opset_t::process_op in
	// hb-ot-cff2-table.hh:138-173 (on top of top_dict_opset_t)
	c.TopDictOps = parseDictOps(data[hdrSize : hdrSize+topDictSize])
	for _, op := range c.TopDictOps {
		if len(op.Args) == 0 {
			continue
		}
		last := op.Args[len(op.Args)-1]
		switch op.Op {
		case dictCharStrings:
			c.CharStringsOffset = last
		case dictFDArray:
			c.FDArrayOffset = last
		case dictFDSelect:
			c.FDSelectOffset = last
		case dictVstore:
			c.VarStoreOffset = last
		}
	}

	// The Global Subrs INDEX follows the Top DICT.
	var err error
	if c.GlobalSubrs, _, err = parseIndexN(data[hdrSize+topDictSize:], 4); err != nil {
		return nil, fmt.Errorf("CFF2: parsing Global Subrs INDEX: %w", err)
	}

	if c.CharStringsOffset <= 0 || c.CharStringsOffset >= len(data) {
		return nil, errors.New("CFF2: no CharStrings INDEX")
	}
	if c.CharStrings, _, err = parseIndexN(data[c.CharStringsOffset:], 4); err != nil {
		return nil, fmt.Errorf("CFF2: parsing CharStrings INDEX: %w", err)
	}
	if len(c.CharStrings) != numGlyphs {
		return nil, fmt.Errorf("CFF2: %d CharStrings for %d glyphs", len(c.CharStrings), numGlyphs)
	}

	if c.FDArrayOffset <= 0 || c.FDArrayOffset >= len(data) {
		return nil, errors.New("CFF2: no FDArray")
	}
	fontDicts, _, err := parseIndexN(data[c.FDArrayOffset:], 4)
	if err != nil {
		return nil, fmt.Errorf("CFF2: parsing FDArray: %w", err)
	}
	c.FDArray = make([]CFF2FontDict, len(fontDicts))
	for i, fdData := range fontDicts {
		if err := c.parseFontDict(&c.FDArray[i], fdData); err != nil {
			return nil, fmt.Errorf("CFF2: Font DICT %d: %w", i, err)
		}
	}

	// An FDSelect that is missing or does not sanitize reads as Null in
	// HarfBuzz, which maps every glyph to Font DICT 0.
	if c.FDSelectOffset > 0 && c.FDSelectOffset < len(data) {
		c.FDSelect = parseCFF2FDSelect(data[c.FDSelectOffset:], numGlyphs, len(c.FDArray))
	}

	// HarfBuzz equivalent: CFF2ItemVariationStore in hb-ot-cff2-table.hh:106-131,
	// a uint16 length followed by the store. One that does not sanitize
	// reads as Null (size 0), which turns blending off.
	if off := c.VarStoreOffset; off > 0 && off+2 <= len(data) {
		size := int(binary.BigEndian.Uint16(data[off:]))
		if off+2+size <= len(data) {
			if vs, err := parseItemVariationStore(data[off+2 : off+2+size]); err == nil && size > 0 {
				c.VarStore = vs
				c.VarStoreData = data[off+2 : off+2+size]
			}
		}
	}
	return c, nil
}

// parseFontDict parses a Font DICT and the Private DICT it points to.
// HarfBuzz equivalent: cff2_font_dict_opset_t::process_op and
// cff2_private_dict_opset_t::process_op in hb-ot-cff2-table.hh:187-284,
// the per-FD loop in hb-ot-cff2-table.hh:432-452
func (c *CFF2) parseFontDict(fd *CFF2FontDict, fdData []byte) error {
	fd.Ops = parseDictOps(fdData)
	for _, op := range fd.Ops {
		if op.Op == dictPrivate && len(op.Args) >= 2 {
			fd.Private[0] = op.Args[len(op.Args)-2] // size
			fd.Private[1] = op.Args[len(op.Args)-1] // offset
		}
	}
	size, off := fd.Private[0], fd.Private[1]
	if size == 0 {
		return nil
	}
	if size < 0 || off <= 0 || off+size > len(c.data) {
		return errors.New("Private DICT out of range")
	}
	priv := c.data[off : off+size]
	fd.PrivateOps = parseDictOps(priv)
	seenVsindex := false
	for _, op := range fd.PrivateOps {
		if len(op.Args) == 0 {
			continue
		}
		last := op.Args[len(op.Args)-1]
		switch op.Op {
		case dictSubrs:
			fd.Subrs = last
		case dictVsindex:
			// HarfBuzz equivalent: cff2_priv_dict_interp_env_t::process_vsindex
			// in hb-ot-cff2-table.hh:243-250 (only the first one counts)
			if !seenVsindex {
				if last < 0 {
					last = 0
				}
				fd.IVS = last
			}
			seenVsindex = true
		}
	}
	if fd.Subrs > 0 && off+fd.Subrs < len(c.data) {
		subrs, _, err := parseIndexN(c.data[off+fd.Subrs:], 4)
		if err == nil {
			fd.LocalSubrs = subrs
		}
	}
	return nil
}

// parseCFF2FDSelect reads an FDSelect of format 0, 3 or 4 and returns the
// Font DICT index of each of the numGlyphs glyphs, nil when it does not
// sanitize.
// HarfBuzz equivalent: CFF2FDSelect::sanitize and get_fd in
// hb-ot-cff2-table.hh:50-104, FDSelect0 and FDSelect3_4 in
// hb-ot-cff-common.hh:184-280
func parseCFF2FDSelect(data []byte, numGlyphs, fdCount int) []uint16 {
	if len(data) < 2 {
		return nil
	}
	fds := make([]uint16, numGlyphs)
	switch data[0] {
	case 0:
		if len(data) < 1+numGlyphs {
			return nil
		}
		for g := range fds {
			fds[g] = uint16(data[1+g])
		}
		return fds
	case 3, 4:
		gidSize, fdSize := 2, 1
		if data[0] == 4 {
			gidSize, fdSize = 4, 2
		}
		read := func(p, n int) int {
			if n == 1 {
				return int(data[p])
			}
			return readOffset(data[p:], n)
		}
		if len(data) < 1+gidSize {
			return nil
		}
		nRanges := read(1, gidSize)
		rangeSize := gidSize + fdSize
		base := 1 + gidSize
		if nRanges == 0 || len(data) < base+nRanges*rangeSize+gidSize {
			return nil
		}
		first := func(i int) int { return read(base+i*rangeSize, gidSize) }
		fdOf := func(i int) int { return read(base+i*rangeSize+gidSize, fdSize) }
		if first(0) != 0 {
			return nil
		}
		for i := 0; i < nRanges; i++ {
			if first(i) >= numGlyphs || fdOf(i) >= fdCount {
				return nil
			}
			if i > 0 && first(i-1) >= first(i) {
				return nil
			}
		}
		sentinel := read(base+nRanges*rangeSize, gidSize)
		if sentinel != numGlyphs {
			return nil
		}
		for i := 0; i < nRanges; i++ {
			end := sentinel
			if i+1 < nRanges {
				end = first(i + 1)
			}
			for g := first(i); g < end; g++ {
				fds[g] = uint16(fdOf(i))
			}
		}
		return fds
	}
	return nil
}

// NumGlyphs returns the number of CharStrings.
func (c *CFF2) NumGlyphs() int {
	return len(c.CharStrings)
}

// FDIndex returns the Font DICT index of glyph gid.
// HarfBuzz equivalent: CFF2FDSelect::get_fd in hb-ot-cff2-table.hh:72-84
func (c *CFF2) FDIndex(gid GlyphID) int {
	if int(gid) >= len(c.FDSelect) {
		return 0
	}
	return int(c.FDSelect[gid])
}

// fontDict returns the Font DICT of glyph gid, an empty one when its
// index is out of range (HarfBuzz reads Crap there).
func (c *CFF2) fontDict(gid GlyphID) CFF2FontDict {
	fd := c.FDIndex(gid)
	if fd >= len(c.FDArray) {
		return CFF2FontDict{}
	}
	return c.FDArray[fd]
}

// GlyphOutline returns the outline of glyph gid at the normalized
// variation coordinates coords (F2DOT14, after avar, one per fvar axis).
// Without coords, or in a font without an ItemVariationStore, it is the
// outline at the default location.
// HarfBuzz equivalent: OT::cff2::accelerator_t::get_path_at in
// hb-ot-cff2-table.cc:219-235
func (c *CFF2) GlyphOutline(gid GlyphID, coords []int) (GlyphOutline, bool) {
	interp, ok := c.drawCharString(gid, coords, false)
	if !ok || len(interp.segments) == 0 {
		return GlyphOutline{}, false
	}
	return GlyphOutline{Segments: interp.segments}, true
}

// drawCharString interprets the CharString of glyph gid at coords; false
// when the glyph does not exist or the CharString is invalid. With
// points64 the interpreter keeps the points in float64.
func (c *CFF2) drawCharString(gid GlyphID, coords []int, points64 bool) (*cffDrawInterpreter, bool) {
	if c == nil || int(gid) >= len(c.CharStrings) {
		return nil, false
	}
	cs := c.CharStrings[gid]
	fd := c.fontDict(gid)

	// HarfBuzz equivalent: cff2_cs_interp_env_t constructor in
	// hb-cff2-interp-cs.hh:72-84
	interp := &cffDrawInterpreter{
		stack:        make([]float64, 0, 48),
		globalSubrs:  c.GlobalSubrs,
		localSubrs:   fd.LocalSubrs,
		globalBias:   calcSubrBias(len(c.GlobalSubrs)),
		localBias:    calcSubrBias(len(fd.LocalSubrs)),
		keepPoints64: points64,
		// A CFF2 CharString has no width operand.
		processedWidth: true,
		cff2: &cff2BlendEnv{
			varStore: c.VarStore,
			coords:   coords,
			doBlend:  len(coords) > 0 && c.VarStore != nil,
			ivs:      fd.IVS,
		},
	}
	interp.execute(cs)
	if interp.err {
		return nil, false
	}
	return interp, true
}

// CFF2Extents are the extents of a glyph in font units, as HarfBuzz
// reports them: YBearing is the top, Height is negative.
type CFF2Extents struct {
	XBearing, YBearing, Width, Height int
}

// GlyphExtentsAt returns the extents of glyph gid at the normalized
// variation coordinates coords (F2DOT14, after avar): the bounds of the
// on-curve and the control points of the drawn segments, as float32. A
// lone moveto does not count, an axis without extent collapses to the
// origin. Unscaled, the bounds are rounded to nearest (C round, half away
// from zero); scaled (at a scale of upem), outwards with floorf and
// ceilf as hb_font_get_glyph_extents does. False when the glyph does not
// exist or its CharString is invalid; a glyph without outline has zero
// extents.
// HarfBuzz equivalent: OT::cff2::accelerator_t::get_extents_at in
// hb-ot-cff2-table.cc:113-150 with cff2_extents_param_t and
// cff2_path_procs_extents_t, hb_extents_t::to_glyph_extents in
// hb-geometry.hh:100-122 (scaled false), hb_font_t::scale_glyph_extents
// and round_glyph_extents in hb-font.hh:214-234 (scaled true,
// em_fscalef the identity at a scale of upem)
func (c *CFF2) GlyphExtentsAt(gid GlyphID, coords []int, scaled bool) (CFF2Extents, bool) {
	interp, ok := c.drawCharString(gid, coords, true)
	if !ok {
		return CFF2Extents{}, false
	}
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	pts := interp.points64
	update := func(i int) {
		x, y := pts[2*i], pts[2*i+1]
		minX, maxX = min(minX, x), max(maxX, x)
		minY, maxY = min(minY, y), max(maxY, y)
	}
	var curX, curY float64
	pathOpen := false
	pi := 0 // index of the next point
	for _, seg := range interp.segments {
		switch seg.Op {
		case SegmentMoveTo:
			pathOpen = false
			curX, curY = pts[2*pi], pts[2*pi+1]
			pi++
		case SegmentLineTo, SegmentCubeTo:
			if !pathOpen {
				pathOpen = true
				minX, maxX = min(minX, curX), max(maxX, curX)
				minY, maxY = min(minY, curY), max(maxY, curY)
			}
			n := 1
			if seg.Op == SegmentCubeTo {
				n = 3 // the control points count
			}
			for j := 0; j < n; j++ {
				update(pi + j)
			}
			pi += n
			curX, curY = pts[2*pi-2], pts[2*pi-1]
		}
	}
	// HarfBuzz: hb_extents_t<float> bounds
	var xmin, ymin, xmax, ymax float32
	if minX < maxX {
		xmin, xmax = float32(minX), float32(maxX)
	}
	if minY < maxY {
		ymin, ymax = float32(minY), float32(maxY)
	}
	clamp := func(v float64) int {
		return int(max(math.MinInt32, min(math.MaxInt32, v)))
	}
	var e CFF2Extents
	if scaled {
		// round_glyph_extents: both axes run forward at a positive scale
		e.XBearing = clamp(math.Floor(float64(xmin)))
		e.YBearing = clamp(math.Ceil(float64(ymax)))
		e.Width = clamp(math.Ceil(float64(xmax)) - float64(e.XBearing))
		e.Height = clamp(math.Floor(float64(ymin)) - float64(e.YBearing))
		return e, true
	}
	x0, y0 := math.Round(float64(xmin)), math.Round(float64(ymin))
	x1, y1 := math.Round(float64(xmax)), math.Round(float64(ymax))
	e.XBearing = clamp(x0)
	e.YBearing = clamp(y1)
	e.Width = clamp(x1 - x0)
	e.Height = clamp(y0 - y1)
	return e, true
}

// cff2BlendEnv holds the variation state of a CFF2 CharString.
// HarfBuzz equivalent: the blend fields of cff2_cs_interp_env_t in
// hb-cff2-interp-cs.hh:66-233
type cff2BlendEnv struct {
	varStore    *ItemVariationStore
	coords      []int
	doBlend     bool
	ivs         int
	seenVsindex bool
	seenBlend   bool
	regionCount int
	// scalars holds the region scalars of VarData ivs. HarfBuzz keeps
	// them in a vector of float.
	scalars []float32
}

// processBlend computes the region scalars at the first blend.
// HarfBuzz equivalent: cff2_cs_interp_env_t::process_blend in
// hb-cff2-interp-cs.hh:150-169
func (e *cff2BlendEnv) processBlend() {
	if e.seenBlend {
		return
	}
	e.regionCount = e.varStore.RegionIndexCount(e.ivs)
	if e.doBlend {
		e.scalars = e.varStore.RegionScalars(e.ivs, e.coords, e.regionCount)
	}
	e.seenBlend = true
}

// blendDeltas returns the variation of a blended operand.
// HarfBuzz equivalent: cff2_cs_interp_env_t::blend_deltas in
// hb-cff2-interp-cs.hh:193-205
func (e *cff2BlendEnv) blendDeltas(deltas []float64) float64 {
	var v float64
	if e.doBlend && len(e.scalars) == len(deltas) {
		for i, s := range e.scalars {
			v += float64(s) * deltas[i]
		}
	}
	return v
}

// processBlendOp applies the blend operator to the argument stack of di:
// n default values, followed by n*k deltas, followed by n, become the n
// blended values.
// HarfBuzz equivalent: cff2_cs_opset_t::process_blend in
// hb-cff2-interp-cs.hh:290-314 (ELEM number_t, process_arg_blend at
// :274-283)
func (di *cffDrawInterpreter) processBlendOp() {
	e := di.cff2
	e.processBlend()
	k := e.regionCount
	n, ok := di.popUint()
	if !ok {
		return
	}
	count := len(di.stack)
	total := (k + 1) * n
	if total > count || total < 0 {
		di.err = true
		return
	}
	start := count - total
	for i := 0; i < n; i++ {
		blends := di.stack[start+n+i*k : start+n+i*k+k]
		di.stack[start+i] += e.blendDeltas(blends)
	}
	di.stack = di.stack[:count-k*n]
}

// processVsindexOp selects the VarData of the following blends.
// HarfBuzz equivalent: cff2_cs_interp_env_t::process_vsindex in
// hb-cff2-interp-cs.hh:171-183 and cff2_cs_opset_t::process_vsindex at
// :316-320
func (di *cffDrawInterpreter) processVsindexOp() {
	e := di.cff2
	index, ok := di.popUint()
	if ok {
		if e.seenVsindex || e.seenBlend {
			di.err = true
		} else {
			e.ivs = index
		}
	}
	e.seenVsindex = true
	di.clearArgs()
}

// popUint pops a non-negative integer operand.
// HarfBuzz equivalent: arg_stack_t::pop_uint in hb-cff-interp-common.hh:452-458
// (pop_int truncates the number towards zero)
func (di *cffDrawInterpreter) popUint() (int, bool) {
	if len(di.stack) == 0 {
		di.err = true
		return 0, false
	}
	v := int(di.popArg())
	if v < 0 {
		di.err = true
		return 0, false
	}
	return v, true
}
