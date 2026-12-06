package subset

// avar version 2 of partial instances (has_avar2): the segment maps are
// instantiated in intermediate space, and the avar2 ItemVariationStore
// gets offset-compensation deltas so that the final coordinates of the
// instance equal those of the original font over the retained ranges.
//
// HarfBuzz equivalent: hb-ot-var-avar-table.hh:389-615 (the offset
// helpers) and avar::_subset_avar2 at :923-1290.

import (
	"encoding/binary"
	"math"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// HB_AVAR2_MAX_DELTAS_FACTOR and HB_AVAR2_MAX_DELTAS_MIN in hb-limits.hh.
const (
	hbAvar2MaxDeltasFactor = 128
	hbAvar2MaxDeltasMin    = 65536
)

// avar2OffsetKnot is one knot of the offset-compensation function
// offset(z) = inv_renorm(z) - z, in new intermediate space.
// HarfBuzz equivalent: avar2_offset_knot_t in hb-ot-var-avar-table.hh:391-395
type avar2OffsetKnot struct {
	z, offset float64
}

// avar2AddKnot inserts a knot keeping the knots sorted by z; the first
// insertion wins on duplicate z.
// HarfBuzz equivalent: _avar2_add_knot in hb-ot-var-avar-table.hh:409-421
func avar2AddKnot(knots []avar2OffsetKnot, z, offset float64) []avar2OffsetKnot {
	i := 0
	for i < len(knots) && knots[i].z < z {
		i++
	}
	if i < len(knots) && knots[i].z == z {
		return knots
	}
	knots = append(knots, avar2OffsetKnot{})
	copy(knots[i+1:], knots[i:])
	knots[i] = avar2OffsetKnot{z, offset}
	return knots
}

// avar2SortKnots sorts knots by z, keeping only the first of those with
// equal z.
// HarfBuzz equivalent: _avar2_sort_knots in hb-ot-var-avar-table.hh:426-448
func avar2SortKnots(knots []avar2OffsetKnot) []avar2OffsetKnot {
	sorted := append([]avar2OffsetKnot(nil), knots...)
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].z < sorted[b].z })
	out := sorted[:0]
	for _, k := range sorted {
		if len(out) == 0 || out[len(out)-1].z != k.z {
			out = append(out, k)
		}
	}
	return out
}

// avar2EvalOffset evaluates the piecewise-linear offset function over the
// sorted knots.
// HarfBuzz equivalent: _avar2_eval_offset in hb-ot-var-avar-table.hh:452-471
func avar2EvalOffset(knots []avar2OffsetKnot, z float64) float64 {
	n := len(knots)
	// The first knot not below z.
	i := n
	if !math.IsNaN(z) {
		i = 0
		for i < n && !(z <= knots[i].z) {
			i++
		}
	}
	if i < n {
		if z == knots[i].z {
			return knots[i].offset
		}
		if z < knots[i].z {
			if i == 0 {
				return knots[0].offset
			}
			before, after := knots[i-1], knots[i]
			denom := after.z - before.z
			return before.offset + (after.offset-before.offset)*(z-before.z)/denom
		}
	}
	if n > 0 {
		return knots[n-1].offset
	}
	return 0
}

// coordF returns coordinate k (0 from, 1 to) of a mapping as a double.
func (m avarValueMap) coordF(k int) float64 {
	return float64(float32(m[k]) * (1.0 / 16384))
}

// avar2NewMappingScan returns the index of the first mapping whose
// coordinate fromOffset is not below v, scanning from i.
// HarfBuzz equivalent: _avar2_new_mapping_scan in hb-ot-var-avar-table.hh:476-487
func avar2NewMappingScan(mappings []avarValueMap, v float64, fromOffset, i int) int {
	for ; i < len(mappings); i++ {
		from := mappings[i].coordF(fromOffset)
		if v == from || v < from {
			break
		}
	}
	return i
}

// avar2MapNewMappingAt evaluates the instantiated mappings at v, given i
// from avar2NewMappingScan.
// HarfBuzz equivalent: _avar2_map_new_mapping_at in hb-ot-var-avar-table.hh:491-515
func avar2MapNewMappingAt(mappings []avarValueMap, v float64, i, fromOffset, toOffset int) float64 {
	n := len(mappings)
	if n == 0 {
		return v
	}
	if i < n {
		from := mappings[i].coordF(fromOffset)
		if v == from {
			return mappings[i].coordF(toOffset)
		}
		if v < from {
			to := mappings[i].coordF(toOffset)
			if i == 0 {
				return v - from + to
			}
			prevFrom := mappings[i-1].coordF(fromOffset)
			prevTo := mappings[i-1].coordF(toOffset)
			denom := from - prevFrom
			if denom == 0 {
				return prevTo
			}
			return prevTo + (to-prevTo)*(v-prevFrom)/denom
		}
	}
	return v - mappings[n-1].coordF(fromOffset) + mappings[n-1].coordF(toOffset)
}

// avar2MapNewMapping evaluates the sorted instantiated mappings at v (a
// binary search in HarfBuzz finds the index the scan finds).
// HarfBuzz equivalent: _avar2_map_new_mapping in hb-ot-var-avar-table.hh:522-528
func avar2MapNewMapping(mappings []avarValueMap, v float64) float64 {
	i := len(mappings)
	if !math.IsNaN(v) {
		i = avar2NewMappingScan(mappings, v, 0, 0)
	}
	return avar2MapNewMappingAt(mappings, v, i, 0, 1)
}

// avar2NormalizeValue normalizes a user value against a user-space
// (min, default, max) triple, without avar.
// HarfBuzz equivalent: _avar2_normalize_value in hb-ot-var-avar-table.hh:533-540
func avar2NormalizeValue(v, minV, def, maxV float64) float64 {
	v = hbClamp64(v, minV, maxV)
	if v == def {
		return 0
	}
	if v < def {
		if def == minV {
			return 0
		}
		return (v - def) / (def - minV)
	}
	if def == maxV {
		return 0
	}
	return (v - def) / (maxV - def)
}

// avar2DenormalizeValue maps a normalized value back to user space.
// HarfBuzz equivalent: _avar2_denormalize_value in hb-ot-var-avar-table.hh:543-548
func avar2DenormalizeValue(v, minV, def, maxV float64) float64 {
	if v == 0 {
		return def
	}
	if v < 0 {
		return def + v*(def-minV)
	}
	return def + v*(maxV-def)
}

// segmentMapIsSorted reports whether the fromCoords ascend.
// HarfBuzz equivalent: SegmentMaps::is_sorted in hb-ot-var-avar-table.hh:182-188
func segmentMapIsSorted(segs [][2]int16) bool {
	for i := 1; i < len(segs); i++ {
		if segs[i][0] < segs[i-1][0] {
			return false
		}
	}
	return true
}

// avar2EstimateOffsetError estimates the residual offset-compensation
// error of a restricted axis, the max |old final - (new avar1 + offset)|
// over the retained user range in F2Dot14 units, on a uniform grid plus
// the preimages of every kink.
// HarfBuzz equivalent: _avar2_estimate_offset_error in
// hb-ot-var-avar-table.hh:563-615
func (p *Plan) avar2EstimateOffsetError(axis int, newMapping []avarValueMap, oldMin, oldDef, oldMax, newMin, newDef, newMax float64, knots []avar2OffsetKnot) int {
	oldSeg := p.avar.SegmentMap(axis)
	if !segmentMapIsSorted(oldSeg) {
		return 0
	}
	const samples = 257
	us := make([]float64, 0, samples+len(oldSeg)+len(newMapping)+len(knots))
	for i := 0; i < samples; i++ {
		us = append(us, newMin+(newMax-newMin)*float64(i)/(samples-1))
	}
	for _, s := range oldSeg {
		us = append(us, avar2DenormalizeValue(float64(float32(s[0])*(1.0/16384)), oldMin, oldDef, oldMax))
	}
	for _, m := range newMapping {
		us = append(us, avar2DenormalizeValue(m.coordF(0), newMin, newDef, newMax))
	}
	j := 0
	for _, knot := range knots {
		j = avar2NewMappingScan(newMapping, knot.z, 1, j)
		us = append(us, avar2DenormalizeValue(avar2MapNewMappingAt(newMapping, knot.z, j, 1, 0), newMin, newDef, newMax))
	}
	maxErr := 0
	for _, u := range us {
		if u < newMin || u > newMax {
			continue
		}
		nOld := avar2NormalizeValue(u, oldMin, oldDef, oldMax)
		oldFinal := float64(p.avar.MapFloat(axis, float32(nOld)))
		nNew := avar2NormalizeValue(u, newMin, newDef, newMax)
		z := avar2MapNewMapping(newMapping, nNew)
		newFinal := z + avar2EvalOffset(knots, z)
		e := int(roundf32(float32(oldFinal*16384.0))) - int(roundf32(float32(newFinal*16384.0)))
		if e < 0 {
			e = -e
		}
		maxErr = max(maxErr, e)
	}
	return maxErr
}

// avar2IndexMapPlan returns the DeltaSetIndexMap entries of the retained
// axes with the narrowest width and inner bit count.
// HarfBuzz equivalent: avar::avar2_index_map_plan_t::init in
// hb-ot-var-avar-table.hh:872-910
func avar2IndexMapPlan(mapping []uint32, axesIndexMap map[int]int, axisCount int) (outputMap []uint32, width, innerBitCount int) {
	hasNoVariation := false
	maxOuter, maxInner := uint32(0), uint32(0)
	for i := 0; i < axisCount; i++ {
		if _, ok := axesIndexMap[i]; !ok {
			continue
		}
		v := mapping[i]
		outputMap = append(outputMap, v)
		if v == hbNoVariationsIndex {
			hasNoVariation = true
			continue
		}
		maxOuter = max(maxOuter, v>>16)
		maxInner = max(maxInner, v&0xFFFF)
	}
	if hasNoVariation {
		return outputMap, 4, 16
	}
	innerBitCount = max(1, bitStorage(maxInner))
	outerBitCount := max(1, bitStorage(maxOuter))
	width = min(max((innerBitCount+outerBitCount+7)/8, 1), 4)
	if innerBitCount+outerBitCount > width*8 {
		innerBitCount = width*8 - outerBitCount
	}
	return outputMap, width, innerBitCount
}

// subsetAvar2Tail writes the avar2 part of a partial instance: the
// VarIdxMap and ItemVariationStore after rebasing the regions to the
// intermediate ranges and adding offset compensation. It returns the
// avarV2Tail offsets (relative to the start of avar at tailOff) and the
// objects, nil on failure.
// HarfBuzz equivalent: avar::_subset_avar2 in hb-ot-var-avar-table.hh:923-1290
func (p *Plan) subsetAvar2Tail(newMappings [][]avarValueMap, tailOff int) []byte {
	axisCount := p.avar.AxisCount()
	varStore, varIdxMap, ok := p.avar.V2StoreAndMap()
	if !ok {
		return nil
	}
	storeData := p.avar.V2StoreData()
	fvarAxes := p.fvar.AxisInfos()

	// 2. Default deltas: the VarStore at the old defaults.
	defaultCoords := make([]int, axisCount)
	for i := 0; i < axisCount; i++ {
		if tag, ok := p.axesOldIndexTagMap[i]; ok {
			if oi, ok := p.oldIntermediates[tag]; ok {
				defaultCoords[i] = int(roundf32(oi.middle * 16384))
			}
		}
	}
	defaultDeltas := make([]float32, axisCount)
	for i := 0; i < axisCount; i++ {
		if v := varIdxMap.Map(uint32(i)); v != hbNoVariationsIndex {
			defaultDeltas[i] = varStore.GetDeltaFloat32(v, defaultCoords)
		}
	}

	// 3. Rebase the IVS regions to the intermediate ranges.
	var iv itemVariations
	if storeData != nil && !iv.createFromItemVarStore(storeData, p.axesOldIndexTagMap, nil) {
		return nil
	}
	iv.instantiateTupleVarsNoRegions(p.oldIntermediates, p.axesTripleDistances)

	// 5. Per-axis variation indices; those that do not resolve to a row
	// behave as "no variation" and get fresh rows.
	newVarIdxMapping := make([]uint32, axisCount)
	for i := range newVarIdxMapping {
		v := varIdxMap.Map(uint32(i))
		if v != hbNoVariationsIndex && (storeData == nil || !varStoreHasDeltaSet(storeData, v)) {
			v = hbNoVariationsIndex
		}
		newVarIdxMapping[i] = v
	}

	// 5.5. Privatize shared rows before adding offset compensation: give
	// each offset-receiving axis whose row is shared its own copy.
	refCount := make(map[uint32]int)
	for i := 0; i < axisCount; i++ {
		if _, ok := p.axesIndexMap[i]; !ok {
			continue // self-contained: dropped
		}
		if v := newVarIdxMapping[i]; v != hbNoVariationsIndex {
			refCount[v]++
		}
	}
	for i := 0; i < axisCount; i++ {
		tag, ok := p.axesOldIndexTagMap[i]
		if !ok {
			return nil
		}
		if _, ok := p.axesIndexMap[i]; !ok {
			continue
		}
		if _, ok := p.userAxesLocation[tag]; !ok {
			continue
		}
		v := newVarIdxMapping[i]
		if v == hbNoVariationsIndex || refCount[v] <= 1 {
			continue
		}
		outer := int(v >> 16)
		newInner := iv.duplicateRow(outer, int(v&0xFFFF))
		if newInner < 0 {
			return nil
		}
		newVarIdxMapping[i] = uint32(outer)<<16 | uint32(newInner)
		refCount[v]--
	}

	// 6. Offset compensation tuples.
	processed := make(map[uint32]bool)
	avarData, _ := p.source.TableData(ot.TagAvar)
	deltaBudget := max(int64(hbAvar2MaxDeltasMin), int64(hbAvar2MaxDeltasFactor)*int64(len(avarData)))
	for i := 0; i < axisCount; i++ {
		tag, ok := p.axesOldIndexTagMap[i]
		if !ok {
			return nil
		}
		// Self-contained pinned axes are removed from fvar and avar.
		if _, ok := p.axesIndexMap[i]; !ok {
			continue
		}
		newUser, restricted := p.userAxesLocation[tag]
		if !restricted {
			// Free or private axis: add a non-zero default delta back as
			// a bias, once per shared variation index.
			v := newVarIdxMapping[i]
			if v == hbNoVariationsIndex || processed[v] {
				continue
			}
			processed[v] = true
			outer, inner := int(v>>16), int(v&0xFFFF)
			if dd := int(roundf32(defaultDeltas[i])); dd != 0 {
				itemCount := iv.itemCount(outer)
				if !hbBudgetSpend(&deltaBudget, 1, int64(itemCount)) {
					return nil
				}
				iv.addTuple(outer, axisTuples{}, inner, dd, itemCount)
			}
			continue
		}

		oi, ok := p.oldIntermediates[tag]
		if !ok {
			return nil
		}
		a, d, b := oi.minimum, oi.middle, oi.maximum
		dInt := int(roundf32(d * 16384))
		isPinned := newUser.IsPoint()

		var outer, inner, itemCount int
		if v := newVarIdxMapping[i]; v == hbNoVariationsIndex {
			// No existing avar2 mapping: a new VarData.
			outer = iv.addVarData(1)
			inner = 0
			itemCount = 1
			newVarIdxMapping[i] = uint32(outer) << 16
			defaultDeltas[i] = 0
		} else {
			outer, inner = int(v>>16), int(v&0xFFFF)
			itemCount = iv.itemCount(outer)
		}

		// Empty-region bias: d_int + round(defaultDelta).
		if bias := dInt + int(roundf32(defaultDeltas[i])); bias != 0 {
			if !hbBudgetSpend(&deltaBudget, 1, int64(itemCount)) {
				return nil
			}
			iv.addTuple(outer, axisTuples{}, inner, bias, itemCount)
		}
		if isPinned {
			continue
		}

		// offset(z) = inv_renorm(z) - z at the knots z = -1 (a+1),
		// 0 (d) and +1 (b-1) of the new intermediate space.
		var knots []avar2OffsetKnot
		knots = avar2AddKnot(knots, -1, float64(a)+1)
		knots = avar2AddKnot(knots, 0, float64(d))
		knots = avar2AddKnot(knots, 1, float64(b)-1)

		newMapping := newMappings[i]
		var oldMin, oldDef, oldMax float64
		if i < len(fvarAxes) {
			oldMin, oldDef, oldMax = float64(fvarAxes[i].MinValue), float64(fvarAxes[i].DefaultValue), float64(fvarAxes[i].MaxValue)
		}
		newMin, newDef, newMax := float64(newUser.Min), float64(newUser.Default), float64(newUser.Max)

		// A moved default kinks inv_renorm where the old default lands in
		// the new space: z = z_old -> -z_old.
		zOld := avar2NormalizeValue(oldDef, newMin, newDef, newMax)
		zOld = avar2MapNewMapping(newMapping, zOld)
		zOld = float64(roundf32(float32(zOld*16384.0))) / 16384.0
		if -1 < zOld && zOld < 1 {
			knots = avar2AddKnot(knots, zOld, -zOld)
		}

		// Interior avar v1 breakpoints inside the retained range each put
		// a kink in offset(z).
		withBreakpoints := append([]avar2OffsetKnot(nil), knots...)
		if segmentMapIsSorted(p.avar.SegmentMap(i)) {
			for _, m := range newMapping {
				from := m.coordF(0)
				if from == -1 || from == 0 || from == 1 {
					continue // anchors already seeded
				}
				z := m.coordF(1)
				if !(-1 < z && z < 1) {
					continue
				}
				user := avar2DenormalizeValue(from, newMin, newDef, newMax)
				nOld := avar2NormalizeValue(user, oldMin, oldDef, oldMax)
				xOld := float64(p.avar.MapFloat(i, float32(nOld)))
				xOld = float64(roundf32(float32(xOld*16384.0))) / 16384.0
				withBreakpoints = append(withBreakpoints, avar2OffsetKnot{z, xOld - z})
			}
		}
		withBreakpoints = avar2SortKnots(withBreakpoints)

		// Keep the interior breakpoints only when they do not increase the
		// estimated residual.
		errAnchors := p.avar2EstimateOffsetError(i, newMapping, oldMin, oldDef, oldMax, newMin, newDef, newMax, knots)
		if len(withBreakpoints) != len(knots) {
			errWith := p.avar2EstimateOffsetError(i, newMapping, oldMin, oldDef, oldMax, newMin, newDef, newMax, withBreakpoints)
			if errWith <= errAnchors {
				knots = withBreakpoints
			}
		}

		// Tents: each knot's delta is offset(z) - offset(0); the base value
		// offset(0) = d is carried by the bias above.
		for k := range knots {
			z := knots[k].z
			if z == 0 {
				continue
			}
			delta := int(roundf32(float32((knots[k].offset - float64(d)) * 16384.0)))
			if delta == 0 {
				continue
			}
			var lower, upper float64
			if z > 0 {
				lower = knots[k-1].z
				upper = z
				if k+1 < len(knots) {
					upper = knots[k+1].z
				}
			} else {
				upper = knots[k+1].z
				lower = z
				if k > 0 {
					lower = knots[k-1].z
				}
			}
			if !hbBudgetSpend(&deltaBudget, 1, int64(itemCount)) {
				return nil
			}
			iv.addTuple(outer, axisTuples{tag: triple{float32(lower), float32(z), float32(upper)}}, inner, delta, itemCount)
		}
	}

	// 7. Region list and VarStore.
	if !iv.buildRegionList() || !iv.asItemVarStore(true, false) {
		return nil
	}

	// 8. Remap through the optimization.
	for i := 0; i < axisCount; i++ {
		v := newVarIdxMapping[i]
		if v == hbNoVariationsIndex {
			continue
		}
		if n, ok := iv.varIdxMap[v]; ok {
			newVarIdxMapping[i] = n
		}
	}

	// 9. avarV2Tail: the entries cover the retained axes only.
	outputMap, width, innerBitCount := avar2IndexMapPlan(newVarIdxMapping, p.axesIndexMap, axisCount)
	indexMap := serializeDeltaSetIndexMap(outputMap, width, innerBitCount)
	if indexMap == nil {
		return nil
	}
	store, ok := iv.serializeItemVarStore(p.axisTags)
	if !ok {
		return nil
	}
	// The serializer packs the VarIdxMap first, then the VarStore; the
	// last one packed comes first after the table.
	tail := make([]byte, 8, 8+len(store)+len(indexMap))
	storeOff := tailOff + 8
	binary.BigEndian.PutUint32(tail[4:], uint32(storeOff))
	tail = append(tail, store...)
	binary.BigEndian.PutUint32(tail[0:], uint32(storeOff+len(store)))
	tail = append(tail, indexMap...)
	return tail
}

// avarIdentitySegmentMap is the segment map {-1->-1, 0->0, 1->1} of an
// axis pinned in avar2 mode, which stays in fvar as hidden.
// HarfBuzz equivalent: hb-ot-var-avar-table.hh:831-853
func avarIdentitySegmentMap() []byte {
	out := binary.BigEndian.AppendUint16(nil, 3)
	for _, m := range []avarValueMap{{setF2Dot14(-1), setF2Dot14(-1)}, {0, 0}, {setF2Dot14(1), setF2Dot14(1)}} {
		out = binary.BigEndian.AppendUint16(out, uint16(m[0]))
		out = binary.BigEndian.AppendUint16(out, uint16(m[1]))
	}
	return out
}

// segmentMapAxisRange returns the axis range SegmentMaps::subset uses:
// under avar2 the intermediate-space ranges of all restricted axes.
func (p *Plan) segmentMapAxisRange(tag ot.Tag) (triple, bool) {
	if p.hasAvar2 {
		t, ok := p.oldIntermediates[tag]
		return t, ok
	}
	t, ok := p.axesLocation[tag]
	return t, ok
}
