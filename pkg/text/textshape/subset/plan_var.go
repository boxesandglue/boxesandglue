package subset

import "github.com/dihedron/galley/pkg/text/textshape/ot"

// triple is a range of a variation axis in normalized coordinates
// (minimum, default, maximum), or a tent of a variation region.
// HarfBuzz equivalent: Triple in hb-subset-instancer-solver.hh:45-84
type triple struct {
	minimum, middle, maximum float32
}

// isPoint returns true if minimum, middle and maximum are equal.
// HarfBuzz equivalent: Triple::is_point in hb-subset-instancer-solver.hh:62-63
func (t triple) isPoint() bool {
	return t.minimum == t.middle && t.middle == t.maximum
}

// tripleDistances are the distances from the default to the minimum and
// the maximum of an axis in design-space coordinates.
// HarfBuzz equivalent: TripleDistances in hb-subset-instancer-solver.hh:31-43
type tripleDistances struct {
	negative, positive float32
}

// normalizeAxesLocation sets the instancing members of the plan from the
// axis ranges of the input: user_axes_location (ranges that equal the
// axis are removed), axes_location (normalized, after avar),
// normalized_coords (the new default), all_axes_pinned,
// pinned_at_default and the maps of the retained axes. Without an axis
// range the plan is not instanced and normalizedCoords stays nil.
//
// The avar version 2 branch for partial instances (has_avar2) is in
// plan_avar2.go.
// HarfBuzz equivalent: normalize_axes_location in
// hb-subset-plan-var.cc:504-739
func (p *Plan) normalizeAxesLocation() error {
	p.pinnedAtDefault = true
	p.userAxesLocation = make(map[ot.Tag]AxisRange, len(p.input.axesLocation))
	if p.fvar == nil {
		// hb_hashmap_t lookups of a face without fvar find no axis; an
		// axis range there has no effect.
		return nil
	}
	for tag, r := range p.input.axesLocation {
		p.userAxesLocation[tag] = r
	}
	if len(p.userAxesLocation) == 0 {
		return nil
	}

	axes := p.fvar.AxisInfos()
	for _, axis := range axes {
		r, ok := p.userAxesLocation[axis.Tag]
		if ok && !r.IsPoint() && r.Min == axis.MinValue && r.Default == axis.DefaultValue && r.Max == axis.MaxValue {
			delete(p.userAxesLocation, axis.Tag)
		}
	}
	if len(p.userAxesLocation) == 0 {
		return nil
	}

	p.normalizedCoords = make([]int, len(axes))
	p.axesLocation = make(map[ot.Tag]triple)
	p.axesTripleDistances = make(map[ot.Tag]tripleDistances)
	p.axesIndexMap = make(map[int]int)
	p.axesOldIndexTagMap = make(map[int]ot.Tag)
	p.axisTags = nil

	hasAvar := p.avar != nil && p.avar.HasData()
	var normalizedMins, normalizedDefaults, normalizedMaxs []float32
	if hasAvar {
		p.axesLocationPreAvar = make(map[ot.Tag]triple)
		normalizedMins = make([]float32, len(axes))
		normalizedDefaults = make([]float32, len(axes))
		normalizedMaxs = make([]float32, len(axes))
	}

	axisNotPinned := false
	newAxisIdx := 0
	lastIdx := 0
	for i, axis := range axes {
		p.axesOldIndexTagMap[i] = axis.Tag

		r, has := p.userAxesLocation[axis.Tag]
		if !has || !r.IsPoint() {
			axisNotPinned = true
			p.axesIndexMap[i] = newAxisIdx
			p.axisTags = append(p.axisTags, axis.Tag)
			newAxisIdx++
		}
		if !has {
			continue
		}
		p.axesTripleDistances[axis.Tag] = tripleDistances{
			negative: axis.DefaultValue - axis.MinValue,
			positive: axis.MaxValue - axis.DefaultValue,
		}

		// Rounded to 2.14 like HarfBuzz, which keeps 2.14 here to match
		// fontTools (hb-subset-plan-var.cc:567-578).
		normalizedMin := roundf32(p.fvar.NormalizeAxisValue(i, r.Min)*16384) / 16384
		normalizedDefault := roundf32(p.fvar.NormalizeAxisValue(i, r.Default)*16384) / 16384
		normalizedMax := roundf32(p.fvar.NormalizeAxisValue(i, r.Max)*16384) / 16384

		if hasAvar {
			p.axesLocationPreAvar[axis.Tag] = triple{normalizedMin, normalizedDefault, normalizedMax}
			normalizedMins[i] = normalizedMin
			normalizedDefaults[i] = normalizedDefault
			normalizedMaxs[i] = normalizedMax
			lastIdx = i
		} else {
			p.axesLocation[axis.Tag] = triple{normalizedMin, normalizedDefault, normalizedMax}
			p.setNormalizedDefault(i, normalizedDefault)
		}
	}
	p.allAxesPinned = !axisNotPinned

	if hasAvar && p.avar.HasV2Data() && !p.allAxesPinned {
		// avar2 partial instancing.
		// HarfBuzz equivalent: hb-subset-plan-var.cc:614-706
		if !p.normalizeAxesLocationAvar2(axes, normalizedMins, normalizedDefaults, normalizedMaxs, lastIdx+1) {
			return errAvar2Instancing
		}
	} else if hasAvar {
		// Standard avar version 1, or version 2 with every axis pinned:
		// the full mapping including the avar2 deltas.
		// HarfBuzz equivalent: hb-subset-plan-var.cc:708-733
		coordsLen := lastIdx + 1
		p.avar.MapCoords2_14(normalizedMins[:coordsLen])
		p.avar.MapCoords2_14(normalizedDefaults[:coordsLen])
		p.avar.MapCoords2_14(normalizedMaxs[:coordsLen])
		for i, axis := range axes {
			if _, has := p.userAxesLocation[axis.Tag]; has {
				p.axesLocation[axis.Tag] = triple{normalizedMins[i], normalizedDefaults[i], normalizedMaxs[i]}
				p.setNormalizedDefault(i, normalizedDefaults[i])
			}
		}
	}
	return nil
}

// setNormalizedDefault stores the normalized default of axis i in
// normalized_coords and clears pinned_at_default if it is not zero.
// HarfBuzz equivalent: hb-subset-plan-var.cc:597-602, :726-732
func (p *Plan) setNormalizedDefault(i int, normalizedDefault float32) {
	if normalizedDefault == 0 { // also -0
		normalizedDefault = 0
	}
	if normalizedDefault != 0 {
		p.pinnedAtDefault = false
	}
	p.normalizedCoords[i] = int(roundf32(normalizedDefault * 16384))
}

// IsInstanced returns true if the plan instances the font: at least one
// variation axis is pinned or limited to a range (HarfBuzz'
// plan->normalized_coords is not empty). The result is a static font
// only if IsFullyInstanced is true as well.
func (p *Plan) IsInstanced() bool {
	return p.normalizedCoords != nil
}

// IsFullyInstanced returns true if every variation axis is pinned, so the
// result is a static font (HarfBuzz' plan->all_axes_pinned).
func (p *Plan) IsFullyInstanced() bool {
	return p.allAxesPinned
}
