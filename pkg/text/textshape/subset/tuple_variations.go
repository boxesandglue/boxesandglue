package subset

// Instancing of TupleVariationData (gvar per glyph, cvar): the tuples
// are decompiled with a delta for every point, rebased to the new axis
// limits like the item variations, merged, optionally IUP-optimized, and
// compiled back with shared point sets (gvar) and shared tuples (gvar,
// see gvar_instance.go).
//
// The anti-DoS budget of HarfBuzz (hb_budget_spend, HB_BUDGET_*) is not
// ported, as for the item variations.

import (
	"encoding/binary"
	"math"
	"strings"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Flags of a TupleVariationHeader's tupleIndex and of tupleVarCount.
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

// tupleIterator walks the TupleVariationHeaders of a TupleVariationData.
// table is the table the serialized data offset counts from (the glyph
// variation data for gvar, the whole table for cvar), varStart where
// the TupleVariationData starts in it; the data reaches to the end of
// table (var_data_bytes).
// HarfBuzz equivalent: TupleVariationData::tuple_iterator_t in
// hb-ot-var-common.hh:1506-1575
type tupleIterator struct {
	table            []byte
	varStart         int
	tuplesLeft       int
	axisCount        int
	dataOffset       int
	current          int // offset of the current header in table
	currentTupleSize int
}

// newTupleIterator is get_tuple_iterator: init, the shared point numbers
// and is_valid.
// HarfBuzz equivalent: hb-ot-var-common.hh:1577-1586
func newTupleIterator(table []byte, varStart, axisCount int, sharedIndices *[]int) (*tupleIterator, bool) {
	if varStart+tupleVariationDataMinSize > len(table) {
		return nil, false
	}
	count := binary.BigEndian.Uint16(table[varStart:])
	it := &tupleIterator{
		table:      table,
		varStart:   varStart,
		tuplesLeft: int(count & tupleCountMask),
		axisCount:  axisCount,
		current:    varStart + 4,
	}
	if count&tupleSharedPointNumbers != 0 {
		base := it.serializedBase()
		p := base
		if !ot.DecompilePoints(table, &p, sharedIndices) {
			return nil, false
		}
		it.dataOffset = p - base
	}
	return it, it.isValid()
}

func (it *tupleIterator) u16(off int) uint16 { return binary.BigEndian.Uint16(it.table[off:]) }

// serializedBase is &(table_base+var_data->data).
func (it *tupleIterator) serializedBase() int { return int(it.u16(it.varStart + 2)) }

func (it *tupleIterator) tupleIndex() uint16 { return it.u16(it.current + 2) }
func (it *tupleIterator) dataSize() int      { return int(it.u16(it.current)) }

// HarfBuzz equivalent: tuple_iterator_t::is_valid
func (it *tupleIterator) isValid() bool {
	if it.tuplesLeft <= 0 || it.current+4 > len(it.table) {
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
	return it.current+it.currentTupleSize <= len(it.table)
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

// unpackAxisTuples reads the region of the current tuple: the tent of
// every axis with a non-zero peak.
// HarfBuzz equivalent: TupleVariationHeader::unpack_axis_tuples in
// hb-ot-var-common.hh:60-110
func (it *tupleIterator) unpackAxisTuples(sharedTuples []int16, axesOldIndexTagMap map[int]ot.Tag) (axisTuples, bool) {
	idx := it.tupleIndex()
	n := it.axisCount
	coord := func(off int) float32 { return float32(int16(it.u16(off))) / 16384 }
	var peak func(i int) float32
	off := it.current + 4
	if idx&tupleEmbeddedPeakTuple != 0 {
		peakOff := off
		peak = func(i int) float32 { return coord(peakOff + 2*i) }
		off += 2 * n
	} else {
		index := int(idx & tupleIndexMask)
		if (index+1)*n > len(sharedTuples) {
			return nil, false
		}
		shared := sharedTuples[n*index : n*index+n]
		peak = func(i int) float32 { return float32(shared[i]) / 16384 }
	}
	hasInterm := idx&tupleIntermediateRegion != 0
	startOff, endOff := off, off+2*n
	out := make(axisTuples)
	for i := 0; i < n; i++ {
		pk := peak(i)
		if pk == 0 {
			continue
		}
		tag, ok := axesOldIndexTagMap[i]
		if !ok {
			return nil, false
		}
		var start, end float32
		if hasInterm {
			start, end = coord(startOff+2*i), coord(endOff+2*i)
		} else {
			start, end = min(pk, 0), max(pk, 0)
		}
		out[tag] = triple{start, pk, end}
	}
	return out, true
}

// decompileTupleVariations reads the tuples of a TupleVariationData,
// every tuple with an entry per point. It returns ok false for malformed
// data and for a tuple without any axis.
// HarfBuzz equivalent: tuple_variations_t::create_from_tuple_var_data in
// hb-ot-var-common.hh:1022-1098
func decompileTupleVariations(it *tupleIterator, pointCount int, isGvar bool,
	axesOldIndexTagMap map[int]ot.Tag, sharedIndices []int, sharedTuples []int16,
	isComposite bool) (tupleVariations, bool) {
	var tv tupleVariations
	var privateIndices []int
	var deltasX, deltasY []int
	for {
		p := it.serializedData()
		length := it.dataSize()
		if p < it.varStart || p+length > len(it.table) {
			return tv, false
		}
		region, ok := it.unpackAxisTuples(sharedTuples, axesOldIndexTagMap)
		if !ok || len(region) == 0 {
			return tv, false
		}
		end := p + length
		data := it.table[:end]
		hasPrivate := it.tupleIndex()&tuplePrivatePointNumbers != 0
		if hasPrivate && !ot.DecompilePoints(data, &p, &privateIndices) {
			return tv, false
		}
		indices := sharedIndices
		if hasPrivate {
			indices = privateIndices
		}
		applyToAll := len(indices) == 0
		numDeltas := len(indices)
		if applyToAll {
			numDeltas = pointCount
		}
		deltasX = resizeInts(deltasX, numDeltas)
		if !ot.DecompileDeltas(data, &p, deltasX, end) {
			return tv, false
		}
		if isGvar {
			deltasY = resizeInts(deltasY, numDeltas)
			if !ot.DecompileDeltas(data, &p, deltasY, end) {
				return tv, false
			}
		}
		v := tupleDelta{
			axisTuples: region,
			indices:    make([]bool, pointCount),
			deltasX:    make([]float32, pointCount),
		}
		if isGvar {
			v.deltasY = make([]float32, pointCount)
		}
		for i := 0; i < numDeltas; i++ {
			idx := i
			if !applyToAll {
				idx = indices[i]
			}
			if idx >= pointCount {
				continue
			}
			v.indices[idx] = true
			v.deltasX[idx] = float32(deltasX[i])
			if isGvar {
				v.deltasY[idx] = float32(deltasY[i])
			}
		}
		tv.tupleVars = append(tv.tupleVars, v)
		if !it.moveToNext() {
			break
		}
	}
	tv.isComposite = isComposite
	return tv, true
}

func resizeInts(s []int, n int) []int {
	if cap(s) < n {
		return make([]int, n)
	}
	return s[:n]
}

// boolsKey identifies a point set by content (the hash map keys of
// tuple_variations_t deref the vector pointers).
func boolsKey(v []bool) string {
	var sb strings.Builder
	sb.Grow(len(v))
	for _, b := range v {
		if b {
			sb.WriteByte(1)
		} else {
			sb.WriteByte(0)
		}
	}
	return sb.String()
}

// int16sKey identifies compiled coordinates by content.
func int16sKey(v []int16) string {
	b := make([]byte, 0, 2*len(v))
	for _, c := range v {
		b = binary.BigEndian.AppendUint16(b, uint16(c))
	}
	return string(b)
}

// f2dot14Int is F2DOT14::set_float as the stored signed value.
func f2dot14Int(f float32) int16 { return int16(f2dot14(f)) }

// compileCoords sets the peak and, if needed, the intermediate
// coordinates of the tuple for the retained axes.
// HarfBuzz equivalent: tuple_delta_t::compile_coords in
// hb-ot-var-common.hh:458-527
func (t *tupleDelta) compileCoords(axesIndexMap map[int]int, axesOldIndexTagMap map[int]ot.Tag) {
	cur := len(axesIndexMap)
	t.compiledPeakCoords = make([]int16, cur)
	t.compiledIntermCoords = nil
	var startCoords, endCoords []int16
	j := 0
	for i := 0; i < len(axesOldIndexTagMap); i++ {
		if _, ok := axesIndexMap[i]; !ok {
			continue
		}
		tag := axesOldIndexTagMap[i]
		if c, ok := t.axisTuples[tag]; ok {
			minV, val, maxV := c.minimum, c.middle, c.maximum
			t.compiledPeakCoords[j] = f2dot14Int(val)
			if minV != min(val, 0) || maxV != max(val, 0) {
				if t.compiledIntermCoords == nil {
					t.compiledIntermCoords = make([]int16, 2*cur)
					startCoords = t.compiledIntermCoords[:cur]
					endCoords = t.compiledIntermCoords[cur:]
					for k := 0; k < j; k++ {
						peak := t.compiledPeakCoords[k]
						if peak == 0 {
							continue
						}
						startCoords[k] = min(peak, 0)
						endCoords[k] = max(peak, 0)
					}
				}
			}
			if t.compiledIntermCoords != nil {
				startCoords[j] = f2dot14Int(minV)
				endCoords[j] = f2dot14Int(maxV)
			}
		}
		j++
	}
}

// compileTupleVarHeader writes the header of the tuple: data size,
// tupleIndex, the peak (unless shared) and the intermediate coordinates.
// The deltas must be compiled before. sharedTuplesIdx is nil for cvar,
// whose coordinates are compiled here.
// HarfBuzz equivalent: tuple_delta_t::compile_tuple_var_header in
// hb-ot-var-common.hh:531-584, encode_peak_coords and encode_interm_coords
// at :586-604
func (t *tupleDelta) compileTupleVarHeader(axesIndexMap map[int]int, pointsDataLength int,
	axesOldIndexTagMap map[int]ot.Tag, sharedTuplesIdx map[string]int) bool {
	// compiled_deltas could be empty after iup delta optimization
	if len(t.compiledDeltas) == 0 {
		return true
	}
	if sharedTuplesIdx == nil {
		t.compileCoords(axesIndexMap, axesOldIndexTagMap)
	}
	flag := 0
	var coords []int16
	if idx, ok := sharedTuplesIdx[int16sKey(t.compiledPeakCoords)]; ok && sharedTuplesIdx != nil {
		flag = idx
	} else {
		if len(t.compiledPeakCoords) == 0 {
			return false
		}
		coords = append(coords, t.compiledPeakCoords...)
		flag |= tupleEmbeddedPeakTuple
	}
	if len(t.compiledIntermCoords) > 0 {
		coords = append(coords, t.compiledIntermCoords...)
		flag |= tupleIntermediateRegion
	}
	if pointsDataLength != 0 {
		flag |= tuplePrivatePointNumbers
	}
	h := make([]byte, 4, 4+2*len(coords))
	binary.BigEndian.PutUint16(h, uint16(pointsDataLength+len(t.compiledDeltas)))
	binary.BigEndian.PutUint16(h[2:], uint16(flag))
	for _, c := range coords {
		h = binary.BigEndian.AppendUint16(h, uint16(c))
	}
	t.compiledTupleHeader = h
	return true
}

// compileDeltas packs the rounded deltas of the referenced points, x
// then y (gvar).
// HarfBuzz equivalent: tuple_delta_t::compile_deltas in
// hb-ot-var-common.hh:606-661
func compileTupleDeltas(indices []bool, deltasX, deltasY []float32) []byte {
	var rounded []int
	for i, ref := range indices {
		if ref {
			rounded = append(rounded, roundDelta(deltasX[i]))
		}
	}
	if len(rounded) == 0 {
		return nil
	}
	out := compileTupleValues(nil, rounded)
	if len(deltasY) > 0 {
		rounded = rounded[:0]
		for i, ref := range indices {
			if ref {
				rounded = append(rounded, roundDelta(deltasY[i]))
			}
		}
		out = compileTupleValues(out, rounded)
	}
	return out
}

// compileTupleValues appends the packed values.
// HarfBuzz equivalent: TupleValues::compile_unsafe and the
// encode_value_run_as_* functions in hb-open-type.hh:1525-1741
func compileTupleValues(out []byte, values []int) []byte {
	n := len(values)
	fitsInt8 := func(v int) bool { return int(int8(v)) == v }
	fitsInt16 := func(v int) bool { return int(int16(v)) == v }
	writeRuns := func(flag byte, start, runLength int, put func(v int)) {
		for runLength >= 64 {
			out = append(out, flag|63)
			for j := 0; j < 64; j++ {
				put(values[start+j])
			}
			start += 64
			runLength -= 64
		}
		if runLength > 0 {
			out = append(out, flag|byte(runLength-1))
			for j := 0; j < runLength; j++ {
				put(values[start+j])
			}
		}
	}
	i := 0
	for i < n {
		val := values[i]
		switch {
		case val == 0:
			runLength := 0
			for i < n && values[i] == 0 {
				i++
				runLength++
			}
			for runLength >= 64 {
				out = append(out, valuesAreZeros|63)
				runLength -= 64
			}
			if runLength > 0 {
				out = append(out, valuesAreZeros|byte(runLength-1))
			}
		case fitsInt8(val):
			start := i
			for i < n {
				v := values[i]
				if !fitsInt8(v) {
					break
				}
				// from fonttools: two or more zeros start a new run
				if v == 0 && i+1 < n && values[i+1] == 0 {
					break
				}
				i++
			}
			writeRuns(valuesAreBytes, start, i-start, func(v int) { out = append(out, byte(v)) })
		case fitsInt16(val):
			start := i
			for i < n {
				v := values[i]
				if !fitsInt16(v) {
					break
				}
				// a single zero starts a new run
				if v == 0 {
					break
				}
				// from fonttools: two byte-sized values in a row start a
				// new run
				if fitsInt8(v) && i+1 < n && fitsInt8(values[i+1]) {
					break
				}
				i++
			}
			writeRuns(valuesAreWords, start, i-start, func(v int) {
				out = binary.BigEndian.AppendUint16(out, uint16(int16(v)))
			})
		default:
			start := i
			for i < n {
				if fitsInt16(values[i]) {
					break
				}
				i++
			}
			writeRuns(valuesAreLongs, start, i-start, func(v int) {
				out = binary.BigEndian.AppendUint32(out, uint32(int32(v)))
			})
		}
	}
	return out
}

// Packed value flags.
// HarfBuzz equivalent: TupleValues in hb-open-type.hh:1513-1523
const (
	valuesAreZeros = 0x80
	valuesAreBytes = 0x00
	valuesAreWords = 0x40
	valuesAreLongs = 0xC0
)

// compilePointSet packs the referenced point numbers: nothing for no
// point, a single zero byte for all points.
// HarfBuzz equivalent: tuple_delta_t::compile_point_set in
// hb-ot-var-common.hh:841-924
func compilePointSet(pointIndices []bool) []byte {
	numPoints := 0
	for _, i := range pointIndices {
		if i {
			numPoints++
		}
	}
	if numPoints == 0 {
		return nil
	}
	n := len(pointIndices)
	if numPoints == n {
		return []byte{0}
	}
	out := make([]byte, 0, 2+3*numPoints)
	if numPoints < 0x80 {
		out = append(out, byte(numPoints))
	} else {
		out = append(out, byte(numPoints>>8|0x80), byte(numPoints))
	}
	const maxRunLength = 0x7F
	i, lastValue, numEncoded := 0, 0, 0
	for i < n && numEncoded < numPoints {
		runLength := 0
		headerPos := len(out)
		out = append(out, 0)
		useByteEncoding := false
		newRun := true
		for i < n && numEncoded < numPoints && runLength <= maxRunLength {
			for i < n && !pointIndices[i] {
				i++
			}
			if i >= n {
				break
			}
			cur := i
			delta := cur - lastValue
			if newRun {
				useByteEncoding = delta <= 0xFF
				newRun = false
			}
			if useByteEncoding && delta > 0xFF {
				break
			}
			if useByteEncoding {
				out = append(out, byte(delta))
			} else {
				out = append(out, byte(delta>>8), byte(delta))
			}
			i++
			lastValue = cur
			runLength++
			numEncoded++
		}
		if useByteEncoding {
			out[headerPos] = byte(runLength - 1)
		} else {
			out[headerPos] = byte(runLength-1) | 0x80
		}
	}
	return out
}

// calcInferredDeltas infers the deltas of the unreferenced points of
// every contour (IUP) and references all points; points without a
// referenced neighbor in their contour get delta 0.
// HarfBuzz equivalent: tuple_delta_t::calc_inferred_deltas in
// hb-ot-var-common.hh:669-761
func (t *tupleDelta) calcInferredDeltas(origPoints []ot.ContourPoint) bool {
	pointCount := len(origPoints)
	if pointCount != len(t.indices) {
		return false
	}
	refCount := 0
	var endPoints []int
	for i := 0; i < pointCount; i++ {
		if t.indices[i] {
			refCount++
		}
		if origPoints[i].IsEndPoint {
			endPoints = append(endPoints, i)
		}
	}
	if refCount == pointCount {
		return true
	}
	nextIndex := func(i, start, end int) int {
		if i >= end {
			return start
		}
		return i + 1
	}
	inferred := make([]bool, pointCount)
	startPoint := 0
	for _, endPoint := range endPoints {
		unrefCount := 0
		for i := startPoint; i < endPoint+1; i++ {
			if t.indices[i] {
				unrefCount++
			}
		}
		unrefCount = (endPoint - startPoint + 1) - unrefCount
		j := startPoint
		if unrefCount == 0 || unrefCount > endPoint-startPoint {
			startPoint = endPoint + 1
			continue
		}
	gaps:
		for {
			var prev, next, i int
			for {
				i = j
				j = nextIndex(i, startPoint, endPoint)
				if t.indices[i] && !t.indices[j] {
					break
				}
			}
			prev, j = i, i
			for {
				i = j
				j = nextIndex(i, startPoint, endPoint)
				if !t.indices[i] && t.indices[j] {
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
				t.deltasX[i] = ot.InferDelta(origPoints[i].X, origPoints[prev].X, origPoints[next].X,
					t.deltasX[prev], t.deltasX[next])
				t.deltasY[i] = ot.InferDelta(origPoints[i].Y, origPoints[prev].Y, origPoints[next].Y,
					t.deltasY[prev], t.deltasY[next])
				inferred[i] = true
				unrefCount--
				if unrefCount == 0 {
					break gaps
				}
			}
		}
		startPoint = endPoint + 1
	}
	for i := 0; i < pointCount; i++ {
		if !t.indices[i] {
			if !inferred[i] {
				t.deltasX[i] = 0
				t.deltasY[i] = 0
			}
			t.indices[i] = true
		}
	}
	return true
}

// optimize drops the points whose deltas IUP can infer within the
// tolerance, if that makes the tuple smaller. A composite glyph without
// deltas keeps one point with delta 0.
// HarfBuzz equivalent: tuple_delta_t::optimize in hb-ot-var-common.hh:763-839
func (t *tupleDelta) optimize(contourPoints []ot.ContourPoint, isComposite bool, scratch *iupScratch) bool {
	const tolerance = 0.5 + 1e-10
	count := len(contourPoints)
	if len(t.deltasX) != count || len(t.deltasY) != count {
		return false
	}
	roundedX := make([]int, count)
	roundedY := make([]int, count)
	for i := 0; i < count; i++ {
		roundedX[i] = roundDelta(t.deltasX[i])
		roundedY[i] = roundDelta(t.deltasY[i])
	}
	optIndices, ok := iupDeltaOptimize(contourPoints, roundedX, roundedY, tolerance, scratch)
	if !ok {
		return false
	}
	refCount := 0
	for _, r := range optIndices {
		if r {
			refCount++
		}
	}
	if refCount == count {
		return true
	}
	var optDeltasX, optDeltasY []float32
	compWithoutDeltas := isComposite && refCount == 0
	if compWithoutDeltas {
		optDeltasX = make([]float32, count)
		optDeltasY = make([]float32, count)
		optIndices[0] = true
		for i := 1; i < count; i++ {
			optIndices[i] = false
		}
	}
	optPointData := compilePointSet(optIndices)
	var optDeltasData []byte
	if compWithoutDeltas {
		optDeltasData = compileTupleDeltas(optIndices, optDeltasX, optDeltasY)
	} else {
		optDeltasData = compileTupleDeltas(optIndices, t.deltasX, t.deltasY)
	}
	pointData := compilePointSet(t.indices)
	deltasData := compileTupleDeltas(t.indices, t.deltasX, t.deltasY)
	if len(optPointData)+len(optDeltasData) < len(pointData)+len(deltasData) {
		t.indices = optIndices
		if compWithoutDeltas {
			t.deltasX = optDeltasX
			t.deltasY = optDeltasY
		}
	}
	return true
}

// mergeWithPoints is merge_tuple_variations with contour points: the
// deltas of tuples whose axes are all pinned are added to the points.
// HarfBuzz equivalent: tuple_variations_t::merge_tuple_variations in
// hb-ot-var-common.hh:1221-1264
func (tv *tupleVariations) mergeWithPoints(contourPoints []ot.ContourPoint) bool {
	var newVars []tupleDelta
	m := make(map[string]int)
	for _, v := range tv.tupleVars {
		if len(v.axisTuples) == 0 {
			if contourPoints != nil {
				if len(v.indices) != len(v.deltasX) || len(v.indices) != len(v.deltasY) {
					return false
				}
				for i, ref := range v.indices {
					if !ref {
						continue
					}
					// contour_point_t::add_delta
					contourPoints[i].X += v.deltasX[i]
					contourPoints[i].Y += v.deltasY[i]
				}
			}
			continue
		}
		k := v.axisTuples.key()
		if idx, ok := m[k]; ok {
			newVars[idx].add(&v)
			continue
		}
		newVars = append(newVars, v)
		m[k] = len(newVars) - 1
	}
	tv.tupleVars = newVars
	return true
}

// instantiateTuples rebases the tuples to the new limits; for gvar
// (contourPoints set) it infers the deltas of unreferenced points first,
// and with optimize it adds the deltas of the dropped tuples to the
// points, rounds them (not the phantom points) and IUP-optimizes the
// tuples.
// HarfBuzz equivalent: tuple_variations_t::instantiate in
// hb-ot-var-common.hh:1359-1396
func (tv *tupleVariations) instantiateTuples(location map[ot.Tag]triple, distances map[ot.Tag]tripleDistances,
	contourPoints []ot.ContourPoint, optimize bool, scratch *iupScratch) bool {
	if len(tv.tupleVars) == 0 {
		return true
	}
	tv.changeAxisLimits(location, distances)
	if contourPoints != nil {
		for i := range tv.tupleVars {
			if !tv.tupleVars[i].calcInferredDeltas(contourPoints) {
				return false
			}
		}
	}
	if optimize && contourPoints == nil {
		return false
	}
	var pts []ot.ContourPoint
	if optimize {
		pts = contourPoints
	}
	if !tv.mergeWithPoints(pts) {
		return false
	}
	if optimize {
		for i := 0; i+4 < len(contourPoints); i++ {
			contourPoints[i].X = roundf32(contourPoints[i].X)
			contourPoints[i].Y = roundf32(contourPoints[i].Y)
		}
		for i := range tv.tupleVars {
			if !tv.tupleVars[i].optimize(contourPoints, tv.isComposite, scratch) {
				return false
			}
		}
	}
	return true
}

// compileAllPointSets compiles every distinct point set once and counts
// its uses; pointSetOrder records the iteration order of HarfBuzz'
// point_data_map.
// HarfBuzz equivalent: tuple_variations_t::compile_all_point_sets in
// hb-ot-var-common.hh:1266-1293
func (tv *tupleVariations) compileAllPointSets() {
	tv.pointData = make(map[string][]byte)
	tv.pointSetCount = make(map[string]int)
	tv.pointSetOrder = hbHashmapOrder{}
	var keys []string
	for _, t := range tv.tupleVars {
		k := boolsKey(t.indices)
		if _, ok := tv.pointData[k]; ok {
			tv.pointSetCount[k]++
			continue
		}
		tv.pointData[k] = compilePointSet(t.indices)
		tv.pointSetCount[k] = 1
		tv.pointSetOrder.insert(hbHashBools(t.indices), len(keys))
		keys = append(keys, k)
	}
	tv.pointSetKeys = keys
}

// findSharedPoints picks the point set that saves most bytes when
// shared; none if any point set is used only once.
// HarfBuzz equivalent: tuple_variations_t::find_shared_points in
// hb-ot-var-common.hh:1295-1319
func (tv *tupleVariations) findSharedPoints() {
	maxSaved := 0
	tv.hasSharedPoints = false
	for _, ki := range tv.pointSetOrder.order() {
		k := tv.pointSetKeys[ki]
		n := len(tv.pointData[k])
		if n == 0 {
			continue
		}
		count := tv.pointSetCount[k]
		if count <= 1 {
			tv.hasSharedPoints = false
			return
		}
		saved := n * (count - 1)
		if saved > maxSaved {
			maxSaved = saved
			tv.sharedPointsKey = k
			tv.hasSharedPoints = true
		}
	}
}

// compileBytes compiles the point sets, deltas and headers and the size
// of the TupleVariationData.
// HarfBuzz equivalent: tuple_variations_t::compile_bytes in
// hb-ot-var-common.hh:1398-1455
func (tv *tupleVariations) compileBytes(axesIndexMap map[int]int, axesOldIndexTagMap map[int]ot.Tag,
	useSharedPoints, isGvar bool, sharedTuplesIdx map[string]int) bool {
	if len(tv.tupleVars) == 0 {
		return true
	}
	tv.compileAllPointSets()
	tv.compiledByteSize += 4
	if useSharedPoints {
		tv.findSharedPoints()
		if tv.hasSharedPoints {
			tv.compiledByteSize += len(tv.pointData[tv.sharedPointsKey])
		}
	}
	for i := range tv.tupleVars {
		t := &tv.tupleVars[i]
		k := boolsKey(t.indices)
		pointsData := tv.pointData[k]
		if len(pointsData) == 0 {
			continue
		}
		t.compiledDeltas = compileTupleDeltas(t.indices, t.deltasX, t.deltasY)
		pointsDataLength := len(pointsData)
		if tv.hasSharedPoints && k == tv.sharedPointsKey {
			pointsDataLength = 0
		}
		if !t.compileTupleVarHeader(axesIndexMap, pointsDataLength, axesOldIndexTagMap, sharedTuplesIdx) {
			return false
		}
		tv.compiledByteSize += len(t.compiledTupleHeader) + pointsDataLength + len(t.compiledDeltas)
	}
	if isGvar && tv.compiledByteSize%2 != 0 {
		tv.needsPadding = true
		tv.compiledByteSize++
	}
	return true
}

// varCount is tupleVarCount: the tuples with deltas and the shared
// points flag.
// HarfBuzz equivalent: tuple_variations_t::get_var_count in
// hb-ot-var-common.hh:1006-1017
func (tv *tupleVariations) varCount() int {
	count := 0
	for _, t := range tv.tupleVars {
		if len(t.compiledDeltas) > 0 {
			count++
		}
	}
	if tv.hasSharedPoints && len(tv.pointData[tv.sharedPointsKey]) > 0 {
		count |= tupleSharedPointNumbers
	}
	return count
}

// serialize appends the TupleVariationData; nothing for no tuples. The
// data offset of cvar counts from the table start, 4 bytes before.
// HarfBuzz equivalent: TupleVariationData::serialize in
// hb-ot-var-common.hh:1775-1800, serialize_var_headers and
// serialize_var_data at :1457-1503
func (tv *tupleVariations) serialize(out []byte, isGvar bool) ([]byte, bool) {
	if len(tv.tupleVars) == 0 {
		return out, true
	}
	count := tv.varCount()
	if count > math.MaxUint16 {
		return out, false
	}
	start := len(out)
	out = append(out, 0, 0, 0, 0)
	binary.BigEndian.PutUint16(out[start:], uint16(count))
	totalHeaderLen := 0
	for _, t := range tv.tupleVars {
		out = append(out, t.compiledTupleHeader...)
		totalHeaderLen += len(t.compiledTupleHeader)
	}
	dataOffset := tupleVariationDataMinSize + totalHeaderLen
	if !isGvar {
		dataOffset += 4
	}
	if dataOffset > math.MaxUint16 {
		return out, false
	}
	binary.BigEndian.PutUint16(out[start+2:], uint16(dataOffset))
	if isGvar && tv.hasSharedPoints {
		out = append(out, tv.pointData[tv.sharedPointsKey]...)
	}
	for _, t := range tv.tupleVars {
		k := boolsKey(t.indices)
		if !isGvar || !tv.hasSharedPoints || k != tv.sharedPointsKey {
			out = append(out, tv.pointData[k]...)
		}
		out = append(out, t.compiledDeltas...)
	}
	if isGvar && tv.needsPadding {
		out = append(out, 0)
	}
	return out, true
}
