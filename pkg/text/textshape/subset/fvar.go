package subset

import (
	"encoding/binary"
	"math"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// setF16Dot16 converts a float to 16.16 like HBFixed::set_float.
// HarfBuzz equivalent: HBFixed::set_float in hb-open-type.hh:258
func setF16Dot16(f float32) uint32 {
	return uint32(int32(roundf32(f * 65536)))
}

// setF2Dot14 converts a float to 2.14 like HBFixed::set_float.
// HarfBuzz equivalent: HBFixed::set_float in hb-open-type.hh:258
func setF2Dot14(f float32) int16 {
	return int16(roundf32(f * 16384))
}

// f16Dot16ToFloat converts a 16.16 value to float like HBFixed::to_float.
// HarfBuzz equivalent: HBFixed::to_float in hb-open-type.hh:257
func f16Dot16ToFloat(v uint32) float32 {
	return float32(int32(v)) * (1.0 / 65536)
}

// axisCoordPinnedOrWithinAxisRange reports whether a named instance
// coordinate is the location of a pinned axis or inside an axis range.
// HarfBuzz equivalent: axis_coord_pinned_or_within_axis_range in
// hb-ot-var-fvar-table.hh:42-58
func axisCoordPinnedOrWithinAxisRange(coord float32, limit AxisRange) bool {
	if limit.IsPoint() {
		return limit.Min == coord
	}
	return !(coord < limit.Min || coord > limit.Max)
}

// subsetFvar writes the fvar table of an instance: the axes that stay
// variable with their new ranges, and the named instances inside the new
// ranges without the coordinates of the pinned axes. It returns nil if
// every axis is pinned or the table is malformed.
//
// Under avar2 partial instancing pinned axes stay in fvar as hidden
// axes, except the self-contained ones (not in axesIndexMap).
// HarfBuzz equivalent: fvar::subset in hb-ot-var-fvar-table.hh:419-463,
// AxisRecord::subset in :228-255, InstanceRecord::subset in :89-129
func (p *Plan) subsetFvar(src []byte) []byte {
	retainedAxisCount := len(p.axesIndexMap)
	if retainedAxisCount == 0 || len(src) < 16 {
		return nil
	}
	firstAxis := int(binary.BigEndian.Uint16(src[4:]))
	axisCount := int(binary.BigEndian.Uint16(src[8:]))
	instanceCount := int(binary.BigEndian.Uint16(src[12:]))
	instanceSize := int(binary.BigEndian.Uint16(src[14:]))
	instancesStart := firstAxis + axisCount*20
	if instanceSize < axisCount*4+4 || instancesStart+instanceCount*instanceSize > len(src) {
		return nil
	}
	hasPostScriptNameID := instanceSize >= axisCount*4+6
	newInstanceSize := retainedAxisCount * 4
	if hasPostScriptNameID {
		newInstanceSize += 6
	} else {
		newInstanceSize += 4
	}

	out := make([]byte, 16, 16+retainedAxisCount*20+instanceCount*newInstanceSize)
	copy(out, src[:16])
	binary.BigEndian.PutUint16(out[8:], uint16(retainedAxisCount))
	binary.BigEndian.PutUint16(out[14:], uint16(newInstanceSize))

	for i := 0; i < axisCount; i++ {
		if _, ok := p.axesIndexMap[i]; !ok {
			continue
		}
		rec := src[firstAxis+i*20 : firstAxis+i*20+20]
		start := len(out)
		out = append(out, rec...)
		tag := ot.Tag(binary.BigEndian.Uint32(rec))
		if r, ok := p.userAxesLocation[tag]; ok {
			if p.hasAvar2 && r.IsPoint() {
				// Pinned axis in avar2 mode: kept in fvar as hidden with
				// min=default=max=pinned value.
				v := setF16Dot16(r.Default)
				binary.BigEndian.PutUint32(out[start+4:], v)
				binary.BigEndian.PutUint32(out[start+8:], v)
				binary.BigEndian.PutUint32(out[start+12:], v)
				flags := binary.BigEndian.Uint16(out[start+16:]) | uint16(ot.AxisFlagHidden)
				binary.BigEndian.PutUint16(out[start+16:], flags)
			} else {
				binary.BigEndian.PutUint32(out[start+4:], setF16Dot16(r.Min))
				binary.BigEndian.PutUint32(out[start+8:], setF16Dot16(r.Default))
				binary.BigEndian.PutUint32(out[start+12:], setF16Dot16(r.Max))
			}
		}
	}
	// firstAxis = get_size (), the 16 bytes of the header.
	binary.BigEndian.PutUint16(out[4:], 16)

	retainedInstances := 0
	for n := 0; n < instanceCount; n++ {
		inst := src[instancesStart+n*instanceSize:]
		snap := len(out)
		out = append(out, inst[:4]...) // subfamilyNameID, flags
		keep := true
		for i := 0; i < axisCount; i++ {
			raw := inst[4+i*4 : 8+i*4]
			tag, ok := p.axesOldIndexTagMap[i]
			if !ok {
				keep = false
				break
			}
			if r, ok := p.userAxesLocation[tag]; ok {
				if !axisCoordPinnedOrWithinAxisRange(f16Dot16ToFloat(binary.BigEndian.Uint32(raw)), r) {
					keep = false
					break
				}
				if _, retained := p.axesIndexMap[i]; r.IsPoint() && !retained {
					continue
				}
			}
			out = append(out, raw...)
		}
		if !keep {
			out = out[:snap]
			continue
		}
		if hasPostScriptNameID {
			off := 4 + axisCount*4
			out = append(out, inst[off:off+2]...)
		}
		retainedInstances++
	}
	binary.BigEndian.PutUint16(out[12:], uint16(retainedInstances))
	return out
}

// avarValueMap is an AxisValueMap: fromCoord and toCoord in F2DOT14.
type avarValueMap [2]int16

// mustInclude reports whether the mapping is one of (-1, -1), (0, 0) and
// (1, 1), which SegmentMaps::subset adds itself.
// HarfBuzz equivalent: AxisValueMap::must_include in
// hb-ot-var-avar-table.hh:103-110
func (m avarValueMap) mustInclude() bool {
	from := float32(m[0]) * (1.0 / 16384)
	to := float32(m[1]) * (1.0 / 16384)
	return (from == -1 && to == -1) || (from == 0 && to == 0) || (from == 1 && to == 1)
}

// subsetAvarSegmentMap writes the segment map of an axis for the new axis
// range: the mappings inside the range, renormalized, plus -1, 0 and +1.
// An axis without a range is copied. ok is false if the plan misses the
// distances or the unmapped range of the axis.
// HarfBuzz equivalent: SegmentMaps::subset in
// hb-ot-var-avar-table.hh:312-386, AxisValueMap::instantiate in :112-128,
// AxisValueMap::cmp in :130-146
func (p *Plan) subsetAvarSegmentMap(tag ot.Tag, segs [][2]int16) (out []byte, mappings []avarValueMap, ok bool) {
	// Under avar2 axesLocation holds only the self-contained pins for the
	// other tables; avar itself uses the intermediate-space ranges of all
	// restricted axes.
	axisRange, has := p.segmentMapAxisRange(tag)
	if !has {
		out = binary.BigEndian.AppendUint16(nil, uint16(len(segs)))
		for _, s := range segs {
			out = binary.BigEndian.AppendUint16(out, uint16(s[0]))
			out = binary.BigEndian.AppendUint16(out, uint16(s[1]))
		}
		return out, nil, true
	}
	distances, has := p.axesTripleDistances[tag]
	if !has {
		return nil, nil, false
	}
	// The original quantized input limits: inverting the rounded avar
	// output would lose precision.
	unmappedRange, has := p.axesLocationPreAvar[tag]
	if !has {
		return nil, nil, false
	}

	for _, s := range segs {
		from := float32(s[0]) * (1.0 / 16384)
		to := float32(s[1]) * (1.0 / 16384)
		if !(unmappedRange.minimum <= from && from <= unmappedRange.maximum) {
			continue
		}
		from = renormalizeValue(from, unmappedRange, distances, true)
		to = renormalizeValue(to, axisRange, distances, true)
		// Malformed input can renormalize outside [-1,1].
		from = hbMin(hbMax(from, -1), 1)
		to = hbMin(hbMax(to, -1), 1)
		m := avarValueMap{setF2Dot14(from), setF2Dot14(to)}
		if m.mustInclude() {
			continue
		}
		mappings = append(mappings, m)
	}
	mappings = append(mappings,
		avarValueMap{setF2Dot14(-1), setF2Dot14(-1)},
		avarValueMap{0, 0},
		avarValueMap{setF2Dot14(1), setF2Dot14(1)})
	sort.SliceStable(mappings, func(i, j int) bool {
		if mappings[i][0] != mappings[j][0] {
			return mappings[i][0] < mappings[j][0]
		}
		return mappings[i][1] < mappings[j][1]
	})
	if len(mappings) > math.MaxUint16 {
		return nil, nil, false
	}
	out = binary.BigEndian.AppendUint16(nil, uint16(len(mappings)))
	for _, m := range mappings {
		out = binary.BigEndian.AppendUint16(out, uint16(m[0]))
		out = binary.BigEndian.AppendUint16(out, uint16(m[1]))
	}
	// The instantiated mappings go to the caller: avar2 offset
	// compensation needs them to locate the kinks of the new mapping.
	return out, mappings, true
}

// subsetAvar writes the avar table of an instance: the segment maps of the
// axes that stay variable, renormalized to their new ranges. Under avar2
// partial instancing (version 2) pinned axes kept hidden in fvar get an
// identity map, and the avar2 VarIdxMap and VarStore follow with offset
// compensation (subsetAvar2Tail). It returns nil if every axis is pinned
// or the table cannot be written.
// HarfBuzz equivalent: avar::subset in hb-ot-var-avar-table.hh:798-866
func (p *Plan) subsetAvar() []byte {
	retainedAxisCount := len(p.axesIndexMap)
	if retainedAxisCount == 0 || p.avar == nil {
		return nil
	}
	out := make([]byte, 8)
	major := uint16(1)
	if p.hasAvar2 {
		major = 2
	}
	binary.BigEndian.PutUint16(out[0:], major)
	binary.BigEndian.PutUint16(out[6:], uint16(retainedAxisCount))

	// For avar2, keep the instantiated mappings for offset compensation.
	var newMappings [][]avarValueMap
	if p.hasAvar2 {
		newMappings = make([][]avarValueMap, p.avar.AxisCount())
	}
	for i := 0; i < p.avar.AxisCount(); i++ {
		if _, ok := p.axesIndexMap[i]; !ok {
			continue
		}
		tag, ok := p.axesOldIndexTagMap[i]
		if !ok {
			return nil
		}
		if r, ok := p.userAxesLocation[tag]; p.hasAvar2 && ok && r.IsPoint() {
			out = append(out, avarIdentitySegmentMap()...)
			continue
		}
		m, mappings, ok := p.subsetAvarSegmentMap(tag, p.avar.SegmentMap(i))
		if !ok {
			return nil
		}
		if p.hasAvar2 {
			newMappings[i] = mappings
		}
		out = append(out, m...)
	}
	if p.hasAvar2 {
		tail := p.subsetAvar2Tail(newMappings, len(out))
		if tail == nil {
			return nil
		}
		out = append(out, tail...)
	}
	return out
}
