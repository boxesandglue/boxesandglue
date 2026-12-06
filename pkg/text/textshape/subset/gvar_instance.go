package subset

import (
	"encoding/binary"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// contourPointsWithoutVar returns the points of a source glyph without
// variations: the outline points (simple glyph) or one offset per
// component (composite), each component and the last point of each
// contour marked as end point, followed by the four phantom points.
// HarfBuzz equivalent: Glyph::get_all_points_without_var in
// OT/glyf/Glyph.hh:92-137
func (gi *glyfInstancer) contourPointsWithoutVar(gid ot.GlyphID, b []byte) ([]ot.ContourPoint, bool) {
	var points []ot.ContourPoint
	switch glyphTypeOf(b) {
	case glyphSimple:
		if !simpleContourPoints(b, &points) {
			return nil, false
		}
	case glyphComposite:
		for _, r := range compositeRecordsOf(b) {
			_, trans := r.transformation()
			points = append(points, trans)
		}
	}
	_, xMin, _, _, yMax := glyphHeader(b)
	lsb, hAdv, tsb, vAdv := gi.metricsWithoutVar(gid)
	hDelta := xMin - lsb
	vOrig := yMax + tsb
	points = append(points, make([]ot.ContourPoint, phantomCount)...)
	phantoms := points[len(points)-phantomCount:]
	phantoms[phantomLeft].X = float32(hDelta)
	phantoms[phantomRight].X = float32(hAdv + hDelta)
	phantoms[phantomTop].Y = float32(vOrig)
	phantoms[phantomBottom].Y = float32(vOrig - vAdv)
	return points, true
}

// instanceContourPoints returns the points without variations of every
// retained glyph (new_gid_contour_points_map, in new_to_old_gid_list
// order; the .notdef glyph has none unless FlagNotdefOutline is set) and
// whether each is a composite (composite_new_gids, only filled for the
// IUP optimization).
// HarfBuzz equivalent: get_instance_glyphs_contour_points in
// hb-subset-plan-var.cc:851-895
func (p *Plan) instanceContourPoints(glyphs []subsetGlyph) (points [][]ot.ContourPoint, composite []bool, ok bool) {
	gi := p.newGlyfInstancer()
	points = make([][]ot.ContourPoint, len(glyphs))
	composite = make([]bool, len(glyphs))
	for i, g := range glyphs {
		if g.newGID == 0 && p.input.Flags&FlagNotdefOutline == 0 {
			continue
		}
		var b []byte
		if p.glyf != nil {
			b = p.glyf.GetGlyphBytes(g.oldGID)
		}
		pts, ok := gi.contourPointsWithoutVar(g.oldGID, b)
		if !ok {
			return nil, nil, false
		}
		points[i] = pts
		if p.input.Flags&FlagOptimizeIUPDeltas != 0 && glyphTypeOf(b) == glyphComposite {
			composite[i] = true
		}
	}
	return points, composite, true
}

// instantiateGvar writes gvar for an instance with axes left: the tuples
// of every retained glyph rebased to the new axis limits, merged, with
// the inferred deltas of unreferenced points made explicit and, with
// FlagOptimizeIUPDeltas, IUP-optimized; peak coordinates used more than
// once become shared tuples. nil drops the table (HarfBuzz' subset
// returning false), for example when no retained glyph has variations
// left.
// HarfBuzz equivalent: gvar_GVAR::instantiate in
// hb-ot-var-gvar-table.hh:428-447, decompile_glyph_variations at
// :353-376, serialize at :378-426, glyph_variations_t at :61-322
func (p *Plan) instantiateGvar(src []byte) []byte {
	g := parseGvarTable(src, p.source.NumGlyphs())
	if g == nil {
		return nil
	}
	axisCount := int(g.axisCount)
	var sharedTuples []int16
	if n := axisCount * int(g.sharedTupleCount); n > 0 {
		sharedTuples = make([]int16, n)
		for i := range sharedTuples {
			sharedTuples[i] = int16(binary.BigEndian.Uint16(src[int(g.sharedTuples)+2*i:]))
		}
	}

	glyphs := p.newToOldGIDs()
	contourPoints, composite, ok := p.instanceContourPoints(glyphs)
	if !ok {
		return nil
	}

	// create_from_glyphs_var_data
	vars := make([]tupleVariations, len(glyphs))
	for i, sg := range glyphs {
		var varData []byte
		if !(i == 0 && sg.newGID == 0 && p.input.Flags&FlagNotdefOutline == 0) {
			varData = g.glyphVarData(sg.oldGID)
		}
		if len(varData) == 0 || binary.BigEndian.Uint16(varData) == 0 || len(contourPoints[i]) == 0 {
			continue
		}
		var sharedIndices []int
		it, ok := newTupleIterator(varData, 0, axisCount, &sharedIndices)
		if !ok {
			continue
		}
		tv, ok := decompileTupleVariations(it, len(contourPoints[i]), true, p.axesOldIndexTagMap,
			sharedIndices, sharedTuples, composite[i])
		if !ok {
			return nil
		}
		vars[i] = tv
	}

	// instantiate
	optimize := p.input.Flags&FlagOptimizeIUPDeltas != 0
	var scratch iupScratch
	for i := range vars {
		points := contourPoints[i]
		if optimize {
			// IUP adds the rebased constant deltas to the points; keep
			// the plan's points intact.
			points = append([]ot.ContourPoint(nil), points...)
		}
		// avar2 partial instancing: cull unreachable tuples.
		if p.hasAvar2 && len(p.avar2ReachableRanges) > 0 {
			vars[i].cullUnreachable(p.avar2ReachableRanges)
		}
		if !vars[i].instantiateTuples(p.axesLocation, p.axesTripleDistances, points, optimize, &scratch) {
			return nil
		}
	}

	// compile_bytes: the shared tuples first, then every glyph.
	sharedTupleCount, compiledShared, sharedIdx, ok := compileSharedTuples(vars, p.axesIndexMap, p.axesOldIndexTagMap)
	if !ok {
		return nil
	}
	for i := range vars {
		if !vars[i].compileBytes(p.axesIndexMap, p.axesOldIndexTagMap, true, true, sharedIdx) {
			return nil
		}
	}

	// serialize
	numGlyphs := p.numOutputGlyphs
	glyphVarDataSize := 0
	for i := range vars {
		glyphVarDataSize += vars[i].compiledByteSize
	}
	longOffset := glyphVarDataSize > 0x1FFFE
	entry := 2
	if longOffset {
		entry = 4
	}
	offsetsSize := entry * (numGlyphs + 1)
	out := make([]byte, gvarHeaderSize+offsetsSize, gvarHeaderSize+offsetsSize+2*len(compiledShared)+glyphVarDataSize)
	binary.BigEndian.PutUint16(out[0:], 1) // version 1.0
	binary.BigEndian.PutUint16(out[4:], uint16(len(p.axesIndexMap)))
	binary.BigEndian.PutUint16(out[6:], uint16(sharedTupleCount))
	binary.BigEndian.PutUint16(out[12:], uint16(min(numGlyphs, 0xFFFF)))
	if longOffset {
		binary.BigEndian.PutUint16(out[14:], 1)
	}
	binary.BigEndian.PutUint32(out[8:], uint32(len(out)))
	for _, c := range compiledShared {
		out = binary.BigEndian.AppendUint16(out, uint16(c))
	}
	dataOff := len(out)
	binary.BigEndian.PutUint32(out[16:], uint32(dataOff))

	// serialize_glyph_var_data
	putOffset := func(i, glyphOffset int) {
		if longOffset {
			binary.BigEndian.PutUint32(out[gvarHeaderSize+4*i:], uint32(glyphOffset))
		} else {
			binary.BigEndian.PutUint16(out[gvarHeaderSize+2*i:], uint16(glyphOffset/2))
		}
	}
	glyphOffset, last := 0, 0
	for i, sg := range glyphs {
		gid := int(sg.newGID)
		for ; last < gid; last++ {
			putOffset(last+1, glyphOffset)
		}
		before := len(out)
		out, ok = vars[i].serialize(out, true)
		if !ok {
			return nil
		}
		glyphOffset += len(out) - before
		putOffset(gid+1, glyphOffset)
		last++
	}
	for ; last < numGlyphs; last++ {
		putOffset(last+1, glyphOffset)
	}
	return out
}

// compileSharedTuples compiles the coordinates of every tuple and makes
// the peaks used more than once shared tuples, most used first, then by
// their bytes; at most 4096. ok is false when there is no tuple at all.
// HarfBuzz equivalent: glyph_variations_t::compile_shared_tuples and
// _cmp_coords in hb-ot-var-gvar-table.hh:188-255
func compileSharedTuples(vars []tupleVariations, axesIndexMap map[int]int, axesOldIndexTagMap map[int]ot.Tag) (count int, compiled []int16, idx map[string]int, ok bool) {
	counts := make(map[string]int)
	coords := make(map[string][]int16)
	for i := range vars {
		for j := range vars[i].tupleVars {
			t := &vars[i].tupleVars[j]
			t.compileCoords(axesIndexMap, axesOldIndexTagMap)
			k := int16sKey(t.compiledPeakCoords)
			counts[k]++
			coords[k] = t.compiledPeakCoords
		}
	}
	idx = make(map[string]int)
	if len(counts) == 0 {
		return 0, nil, idx, false
	}
	var shared []string
	for k, c := range counts {
		if c > 1 {
			shared = append(shared, k)
		}
	}
	if len(shared) == 0 {
		return 0, nil, idx, true
	}
	sort.Slice(shared, func(a, b int) bool {
		if counts[shared[a]] != counts[shared[b]] {
			return counts[shared[a]] > counts[shared[b]]
		}
		return shared[a] < shared[b]
	})
	count = min(0xFFF+1, len(shared))
	for i := 0; i < count; i++ {
		idx[shared[i]] = i
		compiled = append(compiled, coords[shared[i]]...)
	}
	return count, compiled, idx, true
}
