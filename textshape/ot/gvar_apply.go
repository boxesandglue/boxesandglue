package ot

import "encoding/binary"

// ContourPoint is a point of a TrueType outline in font units, or a
// phantom point, as HarfBuzz keeps it while applying variations: float
// coordinates, the glyf flag byte, and whether it ends a contour.
// HarfBuzz equivalent: contour_point_t in hb-subset-plan.hh:107-132
type ContourPoint struct {
	X, Y       float32
	Flag       uint8
	IsEndPoint bool
}

// Transform applies a 2x2 matrix (xx, yx, xy, yy) to the point.
// HarfBuzz equivalent: contour_point_t::transform in hb-subset-plan.hh:112-117
func (p *ContourPoint) Transform(m [4]float32) {
	// The explicit conversions keep Go from fusing the multiply-adds,
	// HarfBuzz rounds each product.
	x := float32(p.X*m[0]) + float32(p.Y*m[2])
	p.Y = float32(p.X*m[1]) + float32(p.Y*m[3])
	p.X = x
}

// Tuple flags of a TupleVariationHeader and its TupleVarCount.
// HarfBuzz equivalent: TupleIndex in hb-ot-var-common.hh:216-224,
// TupleVarCount in :1802-1818
const (
	tupleEmbeddedPeakTuple   = 0x8000
	tupleIntermediateRegion  = 0x4000
	tuplePrivatePointNumbers = 0x2000
	tupleIndexMask           = 0x0FFF
	tupleSharedPointNumbers  = 0x8000
	tupleCountMask           = 0x0FFF
)

// Packed deltas.
// HarfBuzz equivalent: TupleValues in hb-open-type.hh:1513-1523
const (
	valuesAreZeros    = 0x80
	valuesAreBytes    = 0x00
	valuesAreWords    = 0x40
	valuesAreLongs    = 0xC0
	valuesSizeMask    = 0xC0
	valueRunCountMask = 0x3F
)

// glyphVarDataBytes returns the GlyphVariationData of a glyph, nil if it
// is shorter than the 4-byte header.
// HarfBuzz equivalent: gvar_GVAR::get_glyph_var_data_bytes in
// hb-ot-var-gvar-table.hh:636-646
func (g *Gvar) glyphVarDataBytes(glyph GlyphID) []byte {
	start, end := g.glyphVarDataOffsets[glyph], g.glyphVarDataOffsets[glyph+1]
	if end < start {
		return nil
	}
	base := int(g.glyphVarDataOffset)
	if base > len(g.data) {
		return nil
	}
	data := g.data[base:]
	s, e := int(start), int(end)
	if s > len(data) {
		s = len(data)
	}
	if e > len(data) {
		e = len(data)
	}
	if e-s < 4 {
		return nil
	}
	return data[s:e]
}

// sharedTuple returns the coordinate at index i of the shared tuples
// array, 0 out of range (hb_array_t returns the Null object).
func (g *Gvar) sharedTupleCoord(i int) int {
	if i >= g.sharedTupleCount*g.axisCount {
		return 0
	}
	off := int(g.sharedTuplesOffset) + i*2
	if off+2 > len(g.data) {
		return 0
	}
	return int(int16(binary.BigEndian.Uint16(g.data[off:])))
}

// tupleIterator walks the TupleVariationHeaders of a GlyphVariationData.
// HarfBuzz equivalent: TupleVariationData::tuple_iterator_t in
// hb-ot-var-common.hh:1506-1575
type tupleIterator struct {
	varData          []byte
	tuplesLeft       int
	axisCount        int
	dataOffset       int
	current          int // offset of the current header in varData
	currentTupleSize int
}

// init and getSharedIndices together are get_tuple_iterator.
// HarfBuzz equivalent: hb-ot-var-common.hh:1577-1586
func newTupleIterator(varData []byte, axisCount int, sharedIndices *[]int) (*tupleIterator, bool) {
	it := &tupleIterator{
		varData:    varData,
		tuplesLeft: int(binary.BigEndian.Uint16(varData) & tupleCountMask),
		axisCount:  axisCount,
		current:    4,
	}
	if binary.BigEndian.Uint16(varData)&tupleSharedPointNumbers != 0 {
		p := it.serializedBase()
		start := p
		if !decompilePoints(varData, &p, sharedIndices) {
			return it, false
		}
		it.dataOffset = p - start
	}
	return it, it.isValid()
}

func (it *tupleIterator) u16(off int) uint16 { return binary.BigEndian.Uint16(it.varData[off:]) }

// serializedBase is &(table_base+var_data->data), the start of the
// serialized data.
func (it *tupleIterator) serializedBase() int { return int(it.u16(2)) }

func (it *tupleIterator) tupleIndex() uint16 { return it.u16(it.current + 2) }
func (it *tupleIterator) dataSize() int      { return int(it.u16(it.current)) }

// HarfBuzz equivalent: tuple_iterator_t::is_valid
func (it *tupleIterator) isValid() bool {
	if it.tuplesLeft <= 0 {
		return false
	}
	if it.current+4 > len(it.varData) {
		return false
	}
	idx := it.tupleIndex()
	n := 0
	if idx&tupleEmbeddedPeakTuple != 0 {
		n++
	}
	if idx&tupleIntermediateRegion != 0 {
		n += 2
	}
	it.currentTupleSize = 4 + n*it.axisCount*2
	return it.current+it.currentTupleSize <= len(it.varData)
}

// HarfBuzz equivalent: tuple_iterator_t::move_to_next
func (it *tupleIterator) moveToNext() bool {
	it.dataOffset += it.dataSize()
	it.current += it.currentTupleSize
	it.tuplesLeft--
	return it.isValid()
}

// serializedData is get_serialized_data.
func (it *tupleIterator) serializedData() int { return it.serializedBase() + it.dataOffset }

// calculateScalar is the scalar of the current tuple at coords, in float.
// The shared-tuple scalar cache is left out, it only saves work.
// HarfBuzz equivalent: TupleVariationHeader::calculate_scalar in
// hb-ot-var-common.hh:113-206
func (g *Gvar) calculateScalarF(it *tupleIterator, coords []int) float32 {
	tupleIndex := it.tupleIndex()
	index := int(tupleIndex & tupleIndexMask)
	coordCount := g.axisCount
	tuple := func(base, i int) int {
		return int(int16(it.u16(base + i*2)))
	}
	var peak func(i int) int
	tuplesBase := it.current + 4
	if tupleIndex&tupleEmbeddedPeakTuple != 0 {
		peak = func(i int) int { return tuple(tuplesBase, i) }
	} else {
		if (index+1)*coordCount > g.sharedTupleCount*g.axisCount {
			return 0
		}
		peak = func(i int) int { return g.sharedTupleCoord(coordCount*index + i) }
	}
	hasInterm := tupleIndex&tupleIntermediateRegion != 0
	startBase, endBase := 0, 0
	if hasInterm {
		startBase = tuplesBase
		if tupleIndex&tupleEmbeddedPeakTuple != 0 {
			startBase += coordCount * 2
		}
		endBase = startBase + coordCount*2
	}

	scalar := float32(1)
	for i := 0; i < coordCount; i++ {
		pk := peak(i)
		if pk == 0 {
			continue
		}
		v := 0
		if i < len(coords) {
			v = coords[i]
		}
		if v == 0 {
			scalar = 0
			break
		}
		if v == pk {
			continue
		}
		if hasInterm {
			start := tuple(startBase, i)
			end := tuple(endBase, i)
			if start > pk || pk > end || (start < 0 && end > 0 && pk != 0) {
				continue
			}
			if v < start || v > end {
				scalar = 0
				break
			}
			if v < pk {
				if pk != start {
					scalar *= float32(v-start) / float32(pk-start)
				}
			} else {
				if pk != end {
					scalar *= float32(end-v) / float32(end-pk)
				}
			}
		} else if v < min(0, pk) || v > max(0, pk) {
			scalar = 0
			break
		} else {
			scalar *= float32(v) / float32(pk)
		}
	}
	return scalar
}

// decompilePoints reads packed point numbers at *p.
// HarfBuzz equivalent: TupleVariationData::decompile_points in
// hb-ot-var-common.hh:1689-1739
func decompilePoints(data []byte, p *int, points *[]int) bool {
	end := len(data)
	if *p+1 > end {
		return false
	}
	count := int(data[*p])
	*p++
	if count&0x80 != 0 {
		if *p+1 > end {
			return false
		}
		count = (count&0x7F)<<8 | int(data[*p])
		*p++
	}
	pts := (*points)[:0]
	if cap(pts) < count {
		pts = make([]int, 0, count)
	}
	pts = pts[:count]
	n := 0
	i := 0
	for i < count {
		if *p+1 > end {
			return false
		}
		control := int(data[*p])
		*p++
		runCount := control&0x7F + 1
		stop := i + runCount
		if stop > count {
			return false
		}
		if control&0x80 != 0 {
			if *p+runCount*2 > end {
				return false
			}
			for ; i < stop; i++ {
				n += int(binary.BigEndian.Uint16(data[*p:]))
				pts[i] = n
				*p += 2
			}
		} else {
			if *p+runCount > end {
				return false
			}
			for ; i < stop; i++ {
				n += int(data[*p])
				pts[i] = n
				*p++
			}
		}
	}
	*points = pts
	return true
}

// decompileDeltas reads len(values) packed deltas at *p, up to end.
// HarfBuzz equivalent: TupleValues::decompile in hb-open-type.hh:1775-1870
// (consume_all false, start 0)
func decompileDeltas(data []byte, p *int, values []int, end int) bool {
	i := 0
	count := len(values)
	for i < count {
		if *p >= end {
			return false
		}
		control := int(data[*p])
		*p++
		runCount := control&valueRunCountMask + 1
		stop := i + runCount
		if stop > count {
			return false
		}
		switch control & valuesSizeMask {
		case valuesAreZeros:
			for ; i < stop; i++ {
				values[i] = 0
			}
		case valuesAreWords:
			if end-*p < runCount*2 {
				return false
			}
			for ; i < stop; i++ {
				values[i] = int(int16(binary.BigEndian.Uint16(data[*p:])))
				*p += 2
			}
		case valuesAreLongs:
			if end-*p < runCount*4 {
				return false
			}
			for ; i < stop; i++ {
				values[i] = int(int32(binary.BigEndian.Uint32(data[*p:])))
				*p += 4
			}
		case valuesAreBytes:
			if end-*p < runCount {
				return false
			}
			for ; i < stop; i++ {
				values[i] = int(int8(data[*p]))
				*p++
			}
		}
	}
	return true
}

// decompileDeltasAddToPoints reads packed deltas for every point and adds
// them, times scalar, to x (isX) or y.
// HarfBuzz equivalent: gvar_GVAR::accelerator_t::decompile_deltas_add_to_points
// in hb-ot-var-gvar-table.hh:716-790 (start 0)
func decompileDeltasAddToPoints(data []byte, p *int, points []ContourPoint, scalar float32, end int, isX bool) bool {
	i := 0
	count := len(points)
	add := func(i int, v float32) {
		if isX {
			points[i].X += v
		} else {
			points[i].Y += v
		}
	}
	for i < count {
		if *p+1 > end {
			return false
		}
		control := int(data[*p])
		*p++
		runCount := control&valueRunCountMask + 1
		stop := i + runCount
		if stop > count {
			return false
		}
		switch control & valuesSizeMask {
		case valuesAreZeros:
			i = stop
		case valuesAreWords:
			if *p+runCount*2 > end {
				return false
			}
			for ; i < stop; i++ {
				add(i, float32(float32(int16(binary.BigEndian.Uint16(data[*p:])))*scalar))
				*p += 2
			}
		case valuesAreLongs:
			if *p+runCount*4 > end {
				return false
			}
			for ; i < stop; i++ {
				add(i, float32(float32(int32(binary.BigEndian.Uint32(data[*p:])))*scalar))
				*p += 4
			}
		case valuesAreBytes:
			if *p+runCount > end {
				return false
			}
			for ; i < stop; i++ {
				add(i, float32(float32(int8(data[*p]))*scalar))
				*p++
			}
		}
	}
	return true
}

// gvarDelta is a delta of a point while a tuple is applied; flag marks a
// point with an explicit delta.
type gvarDelta struct {
	x, y float32
	flag bool
}

// inferDelta interpolates the delta of an unreferenced point between the
// referenced points prev and next of its contour.
// HarfBuzz equivalent: gvar_GVAR::accelerator_t::infer_delta in
// hb-ot-var-gvar-table.hh:687-708
func inferDelta(targetVal, prevVal, nextVal, prevDelta, nextDelta float32) float32 {
	if prevVal == nextVal {
		if prevDelta == nextDelta {
			return prevDelta
		}
		return 0
	} else if targetVal <= min(prevVal, nextVal) {
		if prevVal < nextVal {
			return prevDelta
		}
		return nextDelta
	} else if targetVal >= max(prevVal, nextVal) {
		if prevVal > nextVal {
			return prevDelta
		}
		return nextDelta
	}
	r := (targetVal - prevVal) / (nextVal - prevVal)
	return prevDelta + float32(r*(nextDelta-prevDelta))
}

// ApplyDeltasToPoints adds the gvar deltas of glyph at the normalized
// coordinates coords (F2DOT14) to points, which hold the outline points
// of the glyph (or the component offsets of a composite) followed by the
// four phantom points. Deltas of points without an explicit delta are
// inferred per contour (IUP). It returns false for malformed data.
// HarfBuzz equivalent: gvar_GVAR::accelerator_t::apply_deltas_to_points
// in hb-ot-var-gvar-table.hh:791-1085 (phantom_only false, no scalar
// cache, no budget)
func (g *Gvar) ApplyDeltasToPoints(glyph GlyphID, coords []int, points []ContourPoint) bool {
	if g == nil || int(glyph) >= g.glyphCount {
		return true
	}
	varData := g.glyphVarDataBytes(glyph)
	if varData == nil || binary.BigEndian.Uint16(varData) == 0 {
		return true
	}

	var sharedIndices []int
	it, hasTuples := newTupleIterator(varData, g.axisCount, &sharedIndices)
	if !hasTuples {
		return true
	}

	anyPrivatePoints := false
	privatePointsChecked := false
	var origPoints []ContourPoint
	var deltas []gvarDelta
	var privateIndices []int
	var xDeltas, yDeltas []int

	count := len(points)
	flush := false
	for ok := true; ok; ok = it.moveToNext() {
		scalar := g.calculateScalarF(it, coords)
		if scalar == 0 {
			continue
		}
		if !privatePointsChecked {
			scan := *it
			for {
				if scan.tupleIndex()&tuplePrivatePointNumbers != 0 {
					anyPrivatePoints = true
					break
				}
				if !scan.moveToNext() {
					break
				}
			}
			privatePointsChecked = true
		}
		p := it.serializedData()
		length := it.dataSize()
		if p < 0 || p+length > len(varData) {
			return false
		}
		if deltas == nil {
			deltas = make([]gvarDelta, count)
		}
		end := p + length

		hasPrivatePoints := it.tupleIndex()&tuplePrivatePointNumbers != 0
		if hasPrivatePoints {
			if !decompilePoints(varData[:end], &p, &privateIndices) {
				return false
			}
		}
		indices := sharedIndices
		if hasPrivatePoints {
			indices = privateIndices
		}

		applyToAll := len(indices) == 0
		numDeltas := len(indices)
		if applyToAll {
			numDeltas = count
		}

		if applyToAll && !anyPrivatePoints {
			if !decompileDeltasAddToPoints(varData, &p, points, scalar, end, true) {
				return false
			}
			if !decompileDeltasAddToPoints(varData, &p, points, scalar, end, false) {
				return false
			}
			continue
		}

		xDeltas = resizeInts(xDeltas, numDeltas)
		if !decompileDeltas(varData, &p, xDeltas, end) {
			return false
		}
		yDeltas = resizeInts(yDeltas, numDeltas)
		if !decompileDeltas(varData, &p, yDeltas, end) {
			return false
		}

		if !applyToAll {
			if origPoints == nil {
				origPoints = append([]ContourPoint(nil), points...)
			}
			if flush {
				for i := 0; i < count; i++ {
					points[i].X += deltas[i].x
					points[i].Y += deltas[i].y
				}
			}
			for i := range deltas {
				deltas[i] = gvarDelta{}
			}
		}

		if scalar != 1 {
			if applyToAll {
				for i := 0; i < count; i++ {
					deltas[i].x += float32(float32(xDeltas[i]) * scalar)
					deltas[i].y += float32(float32(yDeltas[i]) * scalar)
				}
			} else {
				for i := 0; i < numDeltas; i++ {
					pt := indices[i]
					if pt >= len(deltas) {
						continue
					}
					deltas[pt].flag = true
					deltas[pt].x += float32(float32(xDeltas[i]) * scalar)
					deltas[pt].y += float32(float32(yDeltas[i]) * scalar)
				}
			}
		} else {
			if applyToAll {
				for i := 0; i < count; i++ {
					deltas[i].x += float32(xDeltas[i])
					deltas[i].y += float32(yDeltas[i])
				}
			} else {
				for i := 0; i < numDeltas; i++ {
					pt := indices[i]
					if pt >= len(deltas) {
						continue
					}
					deltas[pt].flag = true
					deltas[pt].x += float32(xDeltas[i])
					deltas[pt].y += float32(yDeltas[i])
				}
			}
		}

		// Infer deltas for unreferenced points.
		if !applyToAll {
			inferContourDeltas(points, origPoints, deltas)
		}
		flush = true
	}

	if flush {
		for i := 0; i < count; i++ {
			points[i].X += deltas[i].x
			points[i].Y += deltas[i].y
		}
	}
	return true
}

// inferContourDeltas fills the deltas of the unreferenced points of each
// contour from the referenced points around them.
// HarfBuzz equivalent: hb-ot-var-gvar-table.hh:1006-1060
func inferContourDeltas(points, origPoints []ContourPoint, deltas []gvarDelta) {
	count := len(points)
	nextIndex := func(i, start, end int) int {
		if i >= end {
			return start
		}
		return i + 1
	}
	startPoint, endPoint := 0, 0
	for {
		for endPoint < count && !points[endPoint].IsEndPoint {
			endPoint++
		}
		if endPoint == count {
			break
		}
		unrefCount := 0
		for i := startPoint; i < endPoint+1; i++ {
			if deltas[i].flag {
				unrefCount++
			}
		}
		unrefCount = (endPoint - startPoint + 1) - unrefCount

		j := startPoint
		if unrefCount == 0 || unrefCount > endPoint-startPoint {
			startPoint = endPoint + 1
			endPoint = startPoint
			continue
		}
	gaps:
		for {
			var prev, next, i int
			for {
				i = j
				j = nextIndex(i, startPoint, endPoint)
				if deltas[i].flag && !deltas[j].flag {
					break
				}
			}
			prev = i
			j = i
			for {
				i = j
				j = nextIndex(i, startPoint, endPoint)
				if !deltas[i].flag && deltas[j].flag {
					break
				}
			}
			next = j
			i = prev
			for {
				i = nextIndex(i, startPoint, endPoint)
				if i == next {
					break
				}
				deltas[i].x = inferDelta(origPoints[i].X, origPoints[prev].X, origPoints[next].X, deltas[prev].x, deltas[next].x)
				deltas[i].y = inferDelta(origPoints[i].Y, origPoints[prev].Y, origPoints[next].Y, deltas[prev].y, deltas[next].y)
				unrefCount--
				if unrefCount == 0 {
					break gaps
				}
			}
		}
		startPoint = endPoint + 1
		endPoint = startPoint
	}
}

func resizeInts(s []int, n int) []int {
	if cap(s) < n {
		return make([]int, n)
	}
	return s[:n]
}

// InferDelta is inferDelta for the subsetter's instancer.
// HarfBuzz equivalent: tuple_delta_t::infer_delta in
// hb-ot-var-common.hh:926-937
func InferDelta(targetVal, prevVal, nextVal, prevDelta, nextDelta float32) float32 {
	return inferDelta(targetVal, prevVal, nextVal, prevDelta, nextDelta)
}

// DecompilePoints reads packed point numbers at *p, up to the end of
// data, for the subsetter's instancer.
// HarfBuzz equivalent: TupleVariationData::decompile_points in
// hb-ot-var-common.hh:1689-1739
func DecompilePoints(data []byte, p *int, points *[]int) bool {
	return decompilePoints(data, p, points)
}

// DecompileDeltas reads len(values) packed deltas at *p, up to end.
// HarfBuzz equivalent: TupleValues::decompile in hb-open-type.hh
// (consume_all false, start 0)
func DecompileDeltas(data []byte, p *int, values []int, end int) bool {
	return decompileDeltas(data, p, values, end)
}
