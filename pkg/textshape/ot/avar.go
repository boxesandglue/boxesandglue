package ot

import (
	"encoding/binary"
	"math"
)

// TagAvar is the table tag for the axis variations table.
var TagAvar = MakeTag('a', 'v', 'a', 'r')

// Avar represents a parsed avar (Axis Variations) table.
// It provides non-linear mapping for normalized axis values.
type Avar struct {
	data      []byte
	axisMaps  []axisValueMap
	axisCount int
	// majorVersion is 1 or 2. Version 2 adds varIdxMap and varStore,
	// either of them nil for a null offset (identity map, no deltas).
	majorVersion int
	varIdxMap    *DeltaSetIndexMap
	varStore     *ItemVariationStore
	varStoreData []byte // the raw varStore, nil for a null offset
}

// axisValueMap holds the segment map for one axis.
type axisValueMap struct {
	segments []avarSegment
}

// avarSegment is a single segment in the axis value map.
type avarSegment struct {
	fromCoord int16 // F2DOT14
	toCoord   int16 // F2DOT14
}

// ParseAvar parses an avar table.
func ParseAvar(data []byte) (*Avar, error) {
	if len(data) < 8 {
		return nil, ErrInvalidTable
	}

	// Check version: 1, or 2 with the avarV2Tail.
	// HarfBuzz equivalent: avar::sanitize in hb-ot-var-avar-table.hh:630-662
	major := binary.BigEndian.Uint16(data[0:])
	if major != 1 && major != 2 {
		return nil, ErrInvalidFormat
	}

	// reserved := binary.BigEndian.Uint16(data[4:])
	axisCount := int(binary.BigEndian.Uint16(data[6:]))

	a := &Avar{
		data:         data,
		axisCount:    axisCount,
		axisMaps:     make([]axisValueMap, axisCount),
		majorVersion: int(major),
	}

	// Parse axis segment maps
	offset := 8
	for i := 0; i < axisCount; i++ {
		if offset+2 > len(data) {
			return nil, ErrInvalidOffset
		}

		positionMapCount := int(binary.BigEndian.Uint16(data[offset:]))
		offset += 2

		if offset+positionMapCount*4 > len(data) {
			return nil, ErrInvalidOffset
		}

		a.axisMaps[i].segments = make([]avarSegment, positionMapCount)
		for j := 0; j < positionMapCount; j++ {
			a.axisMaps[i].segments[j] = avarSegment{
				fromCoord: int16(binary.BigEndian.Uint16(data[offset:])),
				toCoord:   int16(binary.BigEndian.Uint16(data[offset+2:])),
			}
			offset += 4
		}
	}

	if major == 2 {
		// avarV2Tail: Offset32 varIdxMap, Offset32 varStore, from the
		// beginning of the table.
		if offset+8 > len(data) {
			return nil, ErrInvalidOffset
		}
		if o := int(binary.BigEndian.Uint32(data[offset:])); o != 0 {
			if o >= len(data) {
				return nil, ErrInvalidOffset
			}
			m, err := parseDeltaSetIndexMap(data[o:])
			if err != nil {
				return nil, err
			}
			a.varIdxMap = m
		}
		if o := int(binary.BigEndian.Uint32(data[offset+4:])); o != 0 {
			if o >= len(data) {
				return nil, ErrInvalidOffset
			}
			vs, err := parseItemVariationStore(data[o:])
			if err != nil {
				return nil, err
			}
			a.varStore = vs
			a.varStoreData = data[o:]
		}
	}

	return a, nil
}

// HasV2Data reports whether the table is avar version 2. A version 2
// table takes the avar2 path even with a null varStore.
// HarfBuzz equivalent: avar::has_v2_data in hb-ot-var-avar-table.hh:722
func (a *Avar) HasV2Data() bool {
	return a != nil && a.majorVersion > 1
}

// V2StoreAndMap returns the avar2 ItemVariationStore and DeltaSetIndexMap
// (nil for null offsets); ok is false below version 2.
// HarfBuzz equivalent: avar::get_v2_store_and_map in
// hb-ot-var-avar-table.hh:726-740
func (a *Avar) V2StoreAndMap() (store *ItemVariationStore, varIdxMap *DeltaSetIndexMap, ok bool) {
	if !a.HasV2Data() {
		return nil, nil, false
	}
	return a.varStore, a.varIdxMap, true
}

// V2StoreData returns the raw bytes of the avar2 ItemVariationStore from
// its start, nil for a null offset or below version 2.
func (a *Avar) V2StoreData() []byte {
	if !a.HasV2Data() {
		return nil
	}
	return a.varStoreData
}

// v2Delta returns the avar2 delta of axis i at the 2.14 coordinates.
func (a *Avar) v2Delta(i int, coords2_14 []int) float32 {
	return a.varStore.GetDeltaFloat32(a.varIdxMap.Map(uint32(i)), coords2_14)
}

// HasData returns true if the avar table has valid data.
func (a *Avar) HasData() bool {
	return a != nil && a.axisCount > 0
}

// AxisCount returns the number of segment maps.
func (a *Avar) AxisCount() int {
	if a == nil {
		return 0
	}
	return a.axisCount
}

// SegmentMap returns the AxisValueMap records (fromCoord, toCoord in
// F2DOT14) of the segment map of an axis, nil if there is none.
func (a *Avar) SegmentMap(axisIndex int) [][2]int16 {
	if a == nil || axisIndex < 0 || axisIndex >= a.axisCount {
		return nil
	}
	segs := a.axisMaps[axisIndex].segments
	out := make([][2]int16, len(segs))
	for i, s := range segs {
		out[i] = [2]int16{s.fromCoord, s.toCoord}
	}
	return out
}

// MapValue maps a normalized coordinate through the avar segment map.
// Both input and output are in F2DOT14 format.
func (a *Avar) MapValue(axisIndex int, value int) int {
	if a == nil || axisIndex < 0 || axisIndex >= a.axisCount {
		return value
	}

	segments := a.axisMaps[axisIndex].segments
	if len(segments) == 0 {
		return value
	}

	// Find the segment containing this value
	v := int16(value)

	// Before first segment
	if v <= segments[0].fromCoord {
		return int(segments[0].toCoord)
	}

	// After last segment
	if v >= segments[len(segments)-1].fromCoord {
		return int(segments[len(segments)-1].toCoord)
	}

	// Find interpolation segment
	for i := 1; i < len(segments); i++ {
		if v < segments[i].fromCoord {
			// Interpolate between segments[i-1] and segments[i]
			from1 := int(segments[i-1].fromCoord)
			from2 := int(segments[i].fromCoord)
			to1 := int(segments[i-1].toCoord)
			to2 := int(segments[i].toCoord)

			// Linear interpolation
			// result = to1 + (v - from1) * (to2 - to1) / (from2 - from1)
			if from2 == from1 {
				return to1
			}

			result := to1 + (int(v)-from1)*(to2-to1)/(from2-from1)
			return result
		}
	}

	return value
}

// MapCoords maps an array of normalized coordinates through avar.
// Input and output are in F2DOT14 format.
func (a *Avar) MapCoords(coords []int) []int {
	if a == nil || len(coords) == 0 {
		return coords
	}

	result := make([]int, len(coords))
	for i, v := range coords {
		if i < a.axisCount {
			result[i] = a.MapValue(i, v)
		} else {
			result[i] = v
		}
	}
	return result
}

// MapFloat maps a normalized coordinate of an axis through its segment
// map, in float like HarfBuzz, with its error recovery for maps that do
// not map -1, 0 and +1.
// HarfBuzz equivalent: SegmentMaps::map_float in
// hb-ot-var-avar-table.hh:147-243
func (a *Avar) MapFloat(axisIndex int, value float32) float32 {
	if a == nil || axisIndex < 0 || axisIndex >= a.axisCount {
		return value
	}
	m := a.axisMaps[axisIndex].segments
	from := func(i int) float32 { return float32(m[i].fromCoord) / 16384 }
	to := func(i int) float32 { return float32(m[i].toCoord) / 16384 }

	if len(m) < 2 {
		if len(m) == 0 {
			return value
		}
		return value - from(0) + to(0)
	}

	start, end := 0, len(m)
	if from(start) == -1 && to(start) == -1 && from(start+1) == -1 {
		start++
	}
	if from(end-1) == 1 && to(end-1) == 1 && from(end-2) == 1 {
		end--
	}

	// Look for an exact match first.
	i := start
	for ; i < end; i++ {
		if value == from(i) {
			break
		}
	}
	if i < end {
		j := i
		for ; j+1 < end; j++ {
			if value != from(j+1) {
				break
			}
		}
		switch {
		case i == j:
			return to(i)
		case i+2 == j:
			return to(i + 1)
		case value < 0:
			return to(j)
		case value > 0:
			return to(i)
		}
		if abs32(to(i)) < abs32(to(j)) {
			return to(i)
		}
		return to(j)
	}

	// Find the segment the value is in and interpolate.
	for i = start; i < end; i++ {
		if value < from(i) {
			break
		}
	}
	if i == start {
		return value - from(start) + to(start)
	}
	if i == end {
		return value - from(end-1) + to(end-1)
	}
	denom := from(i) - from(i-1)
	return to(i-1) + ((to(i)-to(i-1))*(value-from(i-1)))/denom
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// MapCoords2_14 maps normalized coordinates in place through the segment
// maps, rounding each result to 2.14, and for avar version 2 adds the
// deltas of the avar2 ItemVariationStore at the mapped coordinates.
// HarfBuzz equivalent: avar::map_coords_2_14 in
// hb-ot-var-avar-table.hh:744-792 (v1_only false)
func (a *Avar) MapCoords2_14(coords []float32) {
	a.mapCoords2_14(coords, false)
}

// MapCoords2_14V1 is MapCoords2_14 with the segment maps only (v1_only),
// for avar2 partial instancing.
// HarfBuzz equivalent: avar::map_coords_2_14 in
// hb-ot-var-avar-table.hh:744-792 (v1_only true)
func (a *Avar) MapCoords2_14V1(coords []float32) {
	a.mapCoords2_14(coords, true)
}

func (a *Avar) mapCoords2_14(coords []float32, v1Only bool) {
	if a == nil {
		return
	}
	var coords2_14 []int
	if !v1Only {
		coords2_14 = make([]int, len(coords))
	}
	for i := 0; i < min(len(coords), a.axisCount); i++ {
		v := int(roundf32(a.MapFloat(i, coords[i]) * 16384))
		if !v1Only {
			coords2_14[i] = v
		}
		coords[i] = float32(v) / 16384
	}
	if v1Only || a.majorVersion < 2 {
		return
	}
	for i := range coords {
		v := coords2_14[i]
		delta := a.v2Delta(i, coords2_14)
		// Apply the delta unclamped (±2 covers every useful case) and
		// clamp the result to [-1, +1], matching fontTools.
		v += int(min(max(roundf32(delta), -(1<<15)), 1<<15))
		v = min(max(v, -(1<<14)), 1<<14)
		coords[i] = float32(v) / 16384
	}
}

// MapCoords16_16 maps 16.16 normalized coordinates in place through the
// segment maps and, for avar version 2, adds the deltas of the avar2
// ItemVariationStore at the mapped coordinates rounded to 2.14.
// HarfBuzz equivalent: avar::map_coords_16_16 in
// hb-ot-var-avar-table.hh:664-716
func (a *Avar) MapCoords16_16(coords []int) {
	if a == nil {
		return
	}
	for i := 0; i < min(len(coords), a.axisCount); i++ {
		coords[i] = int(roundf32(a.MapFloat(i, float32(coords[i])/65536) * 65536))
	}
	if a.majorVersion < 2 {
		return
	}
	coords2_14 := make([]int, len(coords))
	for i, c := range coords {
		coords2_14[i] = int(roundf32(float32(c) / 4)) // 16.16 -> 2.14
	}
	out := make([]int, len(coords))
	for i := range coords {
		v := coords[i]
		delta := a.v2Delta(i, coords2_14)
		// Apply the delta unclamped and clamp only the result to
		// [-1, +1], matching fontTools; deltas beyond ±2 are equivalent
		// to ±2, the clamp keeps the conversion safe.
		d := min(max(delta*4, -(1<<17)), 1<<17) // 2.14 -> 16.16
		v += int(roundf32(d))
		out[i] = min(max(v, -(1<<16)), 1<<16)
	}
	copy(coords, out)
}

// roundf32 rounds like HarfBuzz' roundf for float: floorf(v + .5f),
// towards +infinity at .5.
// HarfBuzz equivalent: _hb_roundf in hb-algs.hh:343-350
func roundf32(v float32) float32 {
	return float32(math.Floor(float64(v) + .5))
}

// NormalizeCoords returns the normalized coordinates in 2.14 of the
// design coordinates, one per fvar axis: normalized in 16.16, mapped
// through avar (version 1 and 2) and rounded to 2.14. This is how HarfBuzz
// sets the coordinates of a font, which its shaping and metrics use.
// avar may be nil.
// HarfBuzz equivalent: hb_ot_var_normalize_coords in hb-ot-var.cc:323-337
func NormalizeCoords(fvar *Fvar, avar *Avar, design []float32) []int {
	coords := make([]int, len(design))
	for i, v := range design {
		coords[i] = int(roundf32(fvar.NormalizeAxisValue(i, v) * 65536))
	}
	if avar.HasData() {
		avar.MapCoords16_16(coords)
	}
	for i := range coords {
		coords[i] = (coords[i] + 2) >> 2
	}
	return coords
}
