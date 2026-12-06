package subset

import (
	"encoding/binary"
	"math"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// cvarVersionSize is the FixedVersion at the start of cvar, before its
// TupleVariationData.
const cvarVersionSize = 4

// cvarSane is cvar::sanitize: version 1.x and room for the
// TupleVariationData header; otherwise HarfBuzz sees the Null table.
// HarfBuzz equivalent: cvar::sanitize in hb-ot-var-cvar-table.hh:44-51
func cvarSane(b []byte) bool {
	return len(b) >= cvarVersionSize+tupleVariationDataMinSize && binary.BigEndian.Uint16(b) == 1
}

// subsetCvar instances cvar for an instance with axes left: the tuples
// rebased to the new axis limits and merged, without shared points. nil
// drops the table (no tuple left, or malformed data).
// HarfBuzz equivalent: cvar::subset in hb-ot-var-cvar-table.hh:132-168,
// decompile_tuple_variations at :55-77, serialize at :122-130
func (p *Plan) subsetCvar(src []byte) []byte {
	if p.allAxesPinned || !cvarSane(src) {
		return nil
	}
	axisCount := len(p.axesOldIndexTagMap)
	pointCount := 0
	if cvt, err := p.source.TableData(ot.TagCvt); err == nil {
		pointCount = len(cvt) / 2
	}
	var sharedIndices []int
	it, ok := newTupleIterator(src, cvarVersionSize, axisCount, &sharedIndices)
	if !ok {
		return nil
	}
	tv, ok := decompileTupleVariations(it, pointCount, false, p.axesOldIndexTagMap, sharedIndices, nil, false)
	if !ok {
		return nil
	}
	if !tv.instantiateTuples(p.axesLocation, p.axesTripleDistances, nil, false, nil) {
		return nil
	}
	if !tv.compileBytes(p.axesIndexMap, p.axesOldIndexTagMap, false, false, nil) {
		return nil
	}
	if len(tv.tupleVars) == 0 {
		return nil
	}
	out := append([]byte(nil), src[:cvarVersionSize]...)
	out, ok = tv.serialize(out, false)
	if !ok {
		return nil
	}
	return out
}

// cvtWithCvarDeltas returns cvt with the cvar deltas at the instance's
// default location added, each rounded and clamped; nil if cvt is
// missing.
// HarfBuzz equivalent: cvar::add_cvt_and_apply_deltas in
// hb-ot-var-cvar-table.hh:178-223, calculate_cvt_deltas at :79-120
func (p *Plan) cvtWithCvarDeltas(cvar []byte) []byte {
	cvt, err := p.source.TableData(ot.TagCvt)
	if err != nil {
		return nil
	}
	numItems := len(cvt) / 2
	deltas := make([]float32, numItems)
	coords := p.normalizedCoords
	if len(coords) > 0 && cvarSane(cvar) {
		var sharedIndices []int
		if it, ok := newTupleIterator(cvar, cvarVersionSize, len(coords), &sharedIndices); ok {
			var privateIndices []int
			var unpacked []int
			for {
				if scalar := it.calculateScalar(coords, nil); scalar != 0 {
					p0 := it.serializedData()
					length := it.dataSize()
					if p0 < it.varStart || p0+length > len(it.table) {
						return nil
					}
					end := p0 + length
					data := it.table[:end]
					pos := p0
					hasPrivate := it.tupleIndex()&tuplePrivatePointNumbers != 0
					if hasPrivate && !ot.DecompilePoints(data, &pos, &privateIndices) {
						return nil
					}
					indices := sharedIndices
					if hasPrivate {
						indices = privateIndices
					}
					applyToAll := len(indices) == 0
					numDeltas := len(indices)
					if applyToAll {
						numDeltas = numItems
					}
					unpacked = resizeInts(unpacked, numDeltas)
					if !ot.DecompileDeltas(data, &pos, unpacked, end) {
						return nil
					}
					for i := 0; i < numDeltas; i++ {
						idx := i
						if !applyToAll {
							idx = indices[i]
						}
						if idx >= numItems {
							continue
						}
						if scalar != 1 {
							deltas[idx] += float32(float32(unpacked[i]) * scalar)
						} else {
							deltas[idx] += float32(unpacked[i])
						}
					}
				}
				if !it.moveToNext() {
					break
				}
			}
		}
	}
	out := make([]byte, 2*numItems, len(cvt))
	for i := 0; i < numItems; i++ {
		v := float64(int16(binary.BigEndian.Uint16(cvt[2*i:]))) + float64(roundf32(deltas[i]))
		v = math.Max(-32768, math.Min(32767, v))
		binary.BigEndian.PutUint16(out[2*i:], uint16(int16(v)))
	}
	// hb_blob_copy_writable_or_fail keeps an odd trailing byte.
	return append(out, cvt[2*numItems:]...)
}

// calculateScalar is the scalar of the current tuple at the normalized
// coordinates coords (F2DOT14), as many axes as coords.
// HarfBuzz equivalent: TupleVariationHeader::calculate_scalar in
// hb-ot-var-common.hh:111-206 (no scalar cache)
func (it *tupleIterator) calculateScalar(coords []int, sharedTuples []int16) float32 {
	tupleIndex := it.tupleIndex()
	index := int(tupleIndex & tupleIndexMask)
	coordCount := len(coords)
	at := func(off int) int { return int(int16(it.u16(off))) }
	base := it.current + 4
	var peak func(i int) int
	if tupleIndex&tupleEmbeddedPeakTuple != 0 {
		peak = func(i int) int { return at(base + 2*i) }
	} else {
		if (index+1)*coordCount > len(sharedTuples) {
			return 0
		}
		shared := sharedTuples[coordCount*index:]
		peak = func(i int) int { return int(shared[i]) }
	}
	hasInterm := tupleIndex&tupleIntermediateRegion != 0
	startBase := base
	if tupleIndex&tupleEmbeddedPeakTuple != 0 {
		startBase += 2 * coordCount
	}
	endBase := startBase + 2*coordCount
	scalar := float32(1)
	for i := 0; i < coordCount; i++ {
		pk := peak(i)
		if pk == 0 {
			continue
		}
		v := coords[i]
		if v == 0 {
			scalar = 0
			break
		}
		if v == pk {
			continue
		}
		if hasInterm {
			start, end := at(startBase+2*i), at(endBase+2*i)
			if start > pk || pk > end || (start < 0 && end > 0) {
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
			} else if pk != end {
				scalar *= float32(end-v) / float32(end-pk)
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
