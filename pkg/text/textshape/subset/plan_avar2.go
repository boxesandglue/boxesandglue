package subset

// Plan side of avar version 2 partial instancing (has_avar2): the
// intermediate-space ranges of the restricted axes, the final-coordinate
// ranges a partial instance can still reach (to cull variation data
// outside them), and pinned axes whose final coordinate is a constant
// (self-contained: removed from fvar and avar, baked into the other
// tables like an ordinary pin).
//
// HarfBuzz equivalent: hb-subset-plan-var.cc:66-380 and the avar2 branch
// of normalize_axes_location at :614-706.

import (
	"math"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// hbBudgetSubsetAvar2Ranges is HB_BUDGET_SUBSET_AVAR2_RANGES.
const hbBudgetSubsetAvar2Ranges = int64(1) << 26

// hbNoVariationsIndex is HB_OT_LAYOUT_NO_VARIATIONS_INDEX.
const hbNoVariationsIndex = 0xFFFFFFFF

// hbBudgetSpend is hb_budget_spend.
// HarfBuzz equivalent: hb-limits.hh:281-285
func hbBudgetSpend(budget *int64, cost, mult int64) bool {
	*budget -= cost * mult
	return *budget >= 0
}

// tentEval evaluates a variation-region tent at v, like
// VarRegionAxis::evaluate (invalid tents evaluate as constant 1).
// HarfBuzz equivalent: _tent_eval in hb-subset-plan-var.cc:66-78
func tentEval(t triple, v float64) float64 {
	start, peak, end := float64(t.minimum), float64(t.middle), float64(t.maximum)
	if start > peak || peak > end {
		return 1
	}
	if start < 0 && end > 0 && peak != 0 {
		return 1
	}
	if peak == 0 || v == peak {
		return 1
	}
	if v <= start || end <= v {
		return 0
	}
	if v < peak {
		return (v - start) / (peak - start)
	}
	return (end - v) / (end - peak)
}

// tentValueRange returns the range of a tent's scalar over [lo, hi]: the
// tent is unimodal, so the extremes are at the endpoints, plus the peak
// when it falls inside.
// HarfBuzz equivalent: _tent_value_range in hb-subset-plan-var.cc:83-94
func tentValueRange(t triple, lo, hi float64) (tmin, tmax float64) {
	a, b := tentEval(t, lo), tentEval(t, hi)
	tmin, tmax = math.Min(a, b), math.Max(a, b)
	if lo <= float64(t.middle) && float64(t.middle) <= hi {
		tmax = math.Max(tmax, 1)
	}
	return tmin, tmax
}

// varStoreDataOffset returns the offset of VarData i of a store.
func varStoreDataOffset(store []byte, i int) int {
	if 8+4*i+4 > len(store) {
		return 0
	}
	return int(uint32(store[8+4*i])<<24 | uint32(store[9+4*i])<<16 | uint32(store[10+4*i])<<8 | uint32(store[11+4*i]))
}

// computeAvar2ReachableRanges records the final-coordinate ranges of the
// axes a partial instance can still reach, final_i = intermediate_i +
// delta_i(intermediates), over the box of retained old-intermediate
// ranges (restricted axes their range, free public axes [-1, +1], hidden
// axes 0). Only constraining ranges are recorded. With
// detectSelfContained, a pinned axis whose delta is constant over the box
// is recorded in avar2SelfContained instead. ok is false on malformed
// data.
// HarfBuzz equivalent: _compute_avar2_reachable_ranges in
// hb-subset-plan-var.cc:113-380
func (p *Plan) computeAvar2ReachableRanges(axes []ot.AxisInfo, detectSelfContained bool) bool {
	_, varIdxMap, ok := p.avar.V2StoreAndMap()
	if !ok {
		return false
	}
	store := p.avar.V2StoreData()

	// Old-intermediate input box per axis.
	type interval struct{ lo, hi float64 }
	box := make(map[ot.Tag]interval, len(axes))
	for _, axis := range axes {
		lo, hi := -1.0, 1.0
		if _, ok := p.userAxesLocation[axis.Tag]; ok {
			oi, ok := p.oldIntermediates[axis.Tag]
			if !ok {
				return false
			}
			lo, hi = float64(oi.minimum), float64(oi.maximum)
		} else if axis.Flags&ot.AxisFlagHidden != 0 {
			lo, hi = 0, 0 // private axis: intermediate is always 0
		}
		box[axis.Tag] = interval{lo, hi}
	}

	var regions []axisTuples
	if store != nil {
		var ok bool
		if regions, ok = regionsOfStore(store, p.axesOldIndexTagMap); !ok {
			return false
		}
	}

	budget := hbBudgetSubsetAvar2Ranges
	for i, axis := range axes {
		tag := axis.Tag
		identity := box[tag]

		// The row's active regions (non-zero delta). A variation index that
		// does not resolve to a store row behaves as "no variation".
		type activeRegion struct{ delta, region int }
		var active []activeRegion
		nonnegative := identity.lo >= 0
		nonpositive := identity.hi <= 0
		varIdx := varIdxMap.Map(uint32(i))
		if varIdx != hbNoVariationsIndex && (store == nil || !varStoreHasDeltaSet(store, varIdx)) {
			varIdx = hbNoVariationsIndex
		}
		if varIdx != hbNoVariationsIndex {
			outer, inner := int(varIdx>>16), int(varIdx&0xFFFF)
			vd := parseVarData(store, varStoreDataOffset(store, outer))
			regionCount := len(vd.regionIndices)
			// Out of budget: record nothing for the remaining axes, still
			// correct, only less tight.
			if !hbBudgetSpend(&budget, 1, int64(regionCount)) {
				return true
			}
			for r := 0; r < regionCount; r++ {
				delta := int(vd.itemDelta(inner, r))
				if delta == 0 {
					continue
				}
				regionIdx := int(vd.regionIndices[r])
				if regionIdx >= len(regions) {
					return false
				}
				active = append(active, activeRegion{delta, regionIdx})
				nonnegative = nonnegative && delta >= 0
				nonpositive = nonpositive && delta <= 0
			}
		}

		// The delta is piecewise multilinear in the axis coordinates, so
		// over the box its exact extremes are at vertices of the grid of
		// per-axis tent breakpoints. Enumerate that grid when it is small;
		// otherwise per-region interval arithmetic, looser but still
		// conservative. Mirrors fontTools' VarStore.getExtremes.
		const maxGrid = 1 << 14
		exact := true
		var dmin, dmax, vmin, vmax float64

		gridPos := make(map[ot.Tag]int)
		var gridPoints [][]float64
		addGridAxis := func(t ot.Tag) int {
			if pos, ok := gridPos[t]; ok {
				return pos
			}
			pos := len(gridPoints)
			blo, bhi := -1.0, 1.0
			if in, ok := box[t]; ok {
				blo, bhi = in.lo, in.hi
			}
			gridPoints = append(gridPoints, []float64{blo, bhi})
			gridPos[t] = pos
			return pos
		}
		addGridAxis(tag)

		type posTent struct {
			pos  int
			tent triple
		}
		regionTents := make([][]posTent, 0, len(active))
		numTents := 0
		for _, ar := range active {
			if !hbBudgetSpend(&budget, 16, int64(1+len(regions[ar.region]))) {
				return true
			}
			var tents []posTent
			// hb_hashmap_t iteration order of the region does not change
			// the result: the grid points are sorted below.
			tags := make([]ot.Tag, 0, len(regions[ar.region]))
			for t := range regions[ar.region] {
				tags = append(tags, t)
			}
			sort.Slice(tags, func(a, b int) bool { return tags[a] < tags[b] })
			for _, t := range tags {
				tent := regions[ar.region][t]
				// Tents the runtime ignores (constant scalar 1) add no
				// breakpoints.
				if tent.middle == 0 || tent.minimum > tent.middle || tent.middle > tent.maximum ||
					(tent.minimum < 0 && tent.maximum > 0) {
					continue
				}
				pos := addGridAxis(t)
				blo, bhi := gridPoints[pos][0], gridPoints[pos][1]
				gridPoints[pos] = append(gridPoints[pos],
					hbClamp64(float64(tent.minimum), blo, bhi),
					hbClamp64(float64(tent.middle), blo, bhi),
					hbClamp64(float64(tent.maximum), blo, bhi))
				tents = append(tents, posTent{pos, tent})
			}
			numTents += len(tents)
			regionTents = append(regionTents, tents)
		}

		gridSize := 1
		for k, points := range gridPoints {
			sort.Float64s(points)
			n := 0
			for j := range points {
				if n == 0 || points[j] != points[n-1] {
					points[n] = points[j]
					n++
				}
			}
			points = points[:n]
			gridPoints[k] = points
			if gridSize > maxGrid/len(points) {
				exact = false
				break
			}
			gridSize *= len(points)
		}

		// Every vertex evaluates every tent of every active region. Fall
		// back to the interval bounds, without charging, when that does
		// not fit.
		if exact {
			cost := int64(gridSize) * int64(len(active)+numTents)
			if cost <= budget {
				budget -= cost
			} else {
				exact = false
			}
		}

		if exact {
			const targetPos = 0 // the target axis was added first
			odometer := make([]int, len(gridPos))
			first := true
			for {
				deltaSum := 0.0
				for r := range active {
					scalar := 1.0
					for _, pt := range regionTents[r] {
						v := gridPoints[pt.pos][odometer[pt.pos]]
						scalar *= tentEval(pt.tent, v)
						if scalar == 0 {
							break
						}
					}
					deltaSum += scalar * float64(active[r].delta)
				}
				coord := gridPoints[targetPos][odometer[targetPos]]
				value := coord + deltaSum/16384.0
				if first {
					dmin, dmax = deltaSum, deltaSum
					vmin, vmax = value, value
					first = false
				} else {
					dmin, dmax = math.Min(dmin, deltaSum), math.Max(dmax, deltaSum)
					vmin, vmax = math.Min(vmin, value), math.Max(vmax, value)
				}
				k := 0
				for ; k < len(odometer); k++ {
					odometer[k]++
					if odometer[k] < len(gridPoints[k]) {
						break
					}
					odometer[k] = 0
				}
				if k == len(odometer) {
					break
				}
			}
		} else {
			for _, ar := range active {
				smin, smax := 1.0, 1.0
				for t, tent := range regions[ar.region] {
					blo, bhi := -1.0, 1.0
					if in, ok := box[t]; ok {
						blo, bhi = in.lo, in.hi
					}
					tmin, tmax := tentValueRange(tent, blo, bhi)
					smin *= tmin
					smax *= tmax
					if smax == 0 {
						break
					}
				}
				if ar.delta > 0 {
					dmin += smin * float64(ar.delta)
					dmax += smax * float64(ar.delta)
				} else {
					dmin += smax * float64(ar.delta)
					dmax += smin * float64(ar.delta)
				}
			}
			vmin = identity.lo + dmin/16384.0
			vmax = identity.hi + dmax/16384.0
		}

		// A pinned axis whose delta is constant over the box is
		// self-contained: its final coordinate is a constant. Round the
		// delta alone and add it to the exact quantized intermediate,
		// matching the runtime (map_coords_2_14) and fontTools.
		if user, ok := p.userAxesLocation[tag]; detectSelfContained && dmin == dmax && ok && user.IsPoint() {
			vInt := int(roundf32(float32(identity.lo)*16384)) + int(roundf32(float32(dmin)))
			vInt = min(max(vInt, -(1<<14)), 1<<14)
			p.avar2SelfContained[tag] = float64(vInt) / 16384.0
			continue // axis is dropped; no region can reference it afterwards
		}

		// Pad by one F2Dot14 unit against rounding differences with the
		// runtime's fixed-point evaluation.
		lo := hbClamp64(vmin-1.0/16384.0, -1, 1)
		hi := hbClamp64(vmax+1.0/16384.0, -1, 1)
		lo = math.Floor(lo*16384.0) / 16384.0
		hi = math.Ceil(hi*16384.0) / 16384.0
		// A sum of nonnegative (or nonpositive) terms cannot cross zero,
		// even after runtime rounding.
		if nonnegative {
			lo = math.Max(lo, 0)
		}
		if nonpositive {
			hi = math.Min(hi, 0)
		}
		if lo <= -1 && hi >= 1 {
			continue // not constraining
		}
		p.avar2ReachableRanges[tag] = triple{float32(lo), float32(hbClamp64(0, lo, hi)), float32(hi)}
	}
	return true
}

// hbClamp64 is hb_clamp for doubles: hb_min (hb_max (v, lo), hi).
func hbClamp64(v, lo, hi float64) float64 {
	if v < lo {
		v = lo
	}
	if hi < v {
		v = hi
	}
	return v
}

// normalizeAxesLocationAvar2 is the avar2 partial instancing branch of
// normalize_axes_location: the segment maps alone give the intermediate
// coordinates, used for IVS rebasing and offset compensation; every axis
// stays in fvar (pinned ones hidden) except the self-contained pinned
// axes, and the other tables see only those, as an ordinary partial
// instance in old final-coordinate space. ok is false on malformed data.
// HarfBuzz equivalent: hb-subset-plan-var.cc:614-706
func (p *Plan) normalizeAxesLocationAvar2(axes []ot.AxisInfo, mins, defaults, maxs []float32, coordsLen int) bool {
	p.hasAvar2 = true
	p.avar.MapCoords2_14V1(mins[:coordsLen])
	p.avar.MapCoords2_14V1(defaults[:coordsLen])
	p.avar.MapCoords2_14V1(maxs[:coordsLen])

	p.oldIntermediates = make(map[ot.Tag]triple)
	for i, axis := range axes {
		if _, ok := p.userAxesLocation[axis.Tag]; ok {
			p.oldIntermediates[axis.Tag] = triple{mins[i], defaults[i], maxs[i]}
		}
	}

	// Reachable-range computation also detects self-contained pinned
	// axes, which are removed from fvar. CFF2 has no partial-pin
	// instancing path, so the detection is off for CFF2 fonts: such axes
	// stay in fvar as ordinary hidden pins.
	p.avar2ReachableRanges = make(map[ot.Tag]triple)
	p.avar2SelfContained = make(map[ot.Tag]float64)
	detectSelfContained := true
	if data, err := p.source.TableData(ot.TagCFF2); err == nil && len(data) > 0 {
		detectSelfContained = false
	}
	if !p.computeAvar2ReachableRanges(axes, detectSelfContained) {
		return false
	}
	// VARC overrides can reach coordinates outside the font-level ranges.
	if tagVARC := ot.MakeTag('V', 'A', 'R', 'C'); !p.input.ShouldDropTable(tagVARC) {
		if data, err := p.source.TableData(tagVARC); err == nil && len(data) > 0 {
			p.avar2ReachableRanges = make(map[ot.Tag]triple)
		}
	}

	// Keep all axes in fvar (pinned ones as hidden), except the
	// self-contained pinned axes.
	p.axesIndexMap = make(map[int]int)
	p.axisTags = nil
	retained := 0
	for i, axis := range axes {
		if _, ok := p.avar2SelfContained[axis.Tag]; ok {
			continue
		}
		p.axesIndexMap[i] = retained
		p.axisTags = append(p.axisTags, axis.Tag)
		retained++
	}
	// The other tables see only the self-contained pins; the remaining
	// restriction is carried entirely by avar.
	p.axesLocation = make(map[ot.Tag]triple)
	if len(p.avar2SelfContained) > 0 {
		scPinnedAtDefault := true
		for tag, v := range p.avar2SelfContained {
			p.axesLocation[tag] = triple{float32(v), float32(v), float32(v)}
			if v != 0 {
				scPinnedAtDefault = false
			}
		}
		for i, axis := range axes {
			p.normalizedCoords[i] = 0
			if v, ok := p.avar2SelfContained[axis.Tag]; ok {
				p.normalizedCoords[i] = int(roundf32(float32(v * 16384.0)))
			}
		}
		p.pinnedAtDefault = scPinnedAtDefault
	} else {
		p.normalizedCoords = nil
	}
	return true
}
