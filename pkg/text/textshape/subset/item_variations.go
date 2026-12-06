package subset

// Instancing of an ItemVariationStore (GDEF, HVAR/VVAR, MVAR): the store
// is decompiled into tuples, one per region and VarData with a delta for
// every row, the tuples are rebased to the new axis limits with the
// instancer solver, merged, and compiled back into a store whose
// regions are those still in use. Optimizing merges VarData encodings
// like fontTools' VarStore_optimize, starting from the encodings of the
// source store.
//
// The anti-DoS budget of HarfBuzz (hb_budget_spend, HB_BUDGET_*) is not
// ported; the size limits on the number of tuple axes, rows and deltas
// are.

import (
	"container/heap"
	"encoding/binary"
	"math"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Limits of hb-limits.hh used by the instancer.
const (
	hbVarstoreMaxTupleAxes      = 1 << 20 // HB_VARSTORE_MAX_TUPLE_AXES
	hbSubsetMaxVarstoreRows     = 1 << 21 // HB_SUBSET_MAX_VARSTORE_ROWS
	hbSubsetMaxVarstoreDeltas   = 1 << 26 // HB_SUBSET_MAX_VARSTORE_DELTAS
	hbSubsetMaxVarstoreSubtable = 0xFFFF
)

// axisTuples is the region of a tuple: the tent of each axis that takes
// part in it (hb_hashmap_t<hb_tag_t, Triple>). An empty region applies
// everywhere.
type axisTuples map[ot.Tag]triple

// key identifies the content of a region by the bits of its floats.
// HarfBuzz compares hashmaps of tuples by content (hb_deref in
// hb_hashmap_t) with Triple's float ==, but only after their hashes
// match, and Triple::hash hashes the bytes of the floats (fasthash32):
// regions that differ only in -0 and +0 have different hashes and are
// different keys, so tuples with them are not merged (barring a 30-bit
// hash collision, which is not modeled).
// HarfBuzz equivalent: Triple::hash in hb-subset-instancer-solver.hh:68-81,
// hb_hashmap_t::hash and set_with_hash in hb-map.hh
func (a axisTuples) key() string {
	tags := make([]ot.Tag, 0, len(a))
	for t := range a {
		tags = append(tags, t)
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i] < tags[j] })
	b := make([]byte, 0, 16*len(tags))
	for _, t := range tags {
		tr := a[t]
		b = binary.BigEndian.AppendUint32(b, uint32(t))
		for _, v := range []float32{tr.minimum, tr.middle, tr.maximum} {
			b = binary.BigEndian.AppendUint32(b, math.Float32bits(v))
		}
	}
	return string(b)
}

func (a axisTuples) clone() axisTuples {
	c := make(axisTuples, len(a))
	for t, v := range a {
		c[t] = v
	}
	return c
}

// tupleDelta is a tuple variation: a region and a delta per item (row of
// a VarData). deltasY is empty for item variations.
// HarfBuzz equivalent: tuple_delta_t in hb-ot-var-common.hh:279-300
type tupleDelta struct {
	axisTuples axisTuples
	indices    []bool
	deltasX    []float32
	deltasY    []float32

	// compiled data of gvar and cvar tuples (tuple_variations.go): the
	// header, the packed deltas and the coordinates (F2DOT14).
	compiledTupleHeader  []byte
	compiledDeltas       []byte
	compiledPeakCoords   []int16
	compiledIntermCoords []int16
}

// clone is copy_from.
// HarfBuzz equivalent: tuple_delta_t::copy_from in hb-ot-var-common.hh:326-337
func (t *tupleDelta) clone() tupleDelta {
	return tupleDelta{
		axisTuples: t.axisTuples.clone(),
		indices:    append([]bool(nil), t.indices...),
		deltasX:    append([]float32(nil), t.deltasX...),
		deltasY:    append([]float32(nil), t.deltasY...),
	}
}

// add is operator +=.
// HarfBuzz equivalent: tuple_delta_t::operator+= in hb-ot-var-common.hh:349-370
func (t *tupleDelta) add(o *tupleDelta) {
	hasY := len(t.deltasY) > 0 && len(o.deltasY) > 0
	for i := range t.indices {
		if t.indices[i] {
			if o.indices[i] {
				t.deltasX[i] += o.deltasX[i]
				if hasY {
					t.deltasY[i] += o.deltasY[i]
				}
			}
		} else {
			if !o.indices[i] {
				continue
			}
			t.indices[i] = true
			t.deltasX[i] = o.deltasX[i]
			if hasY {
				t.deltasY[i] = o.deltasY[i]
			}
		}
	}
}

// scale is operator *=.
// HarfBuzz equivalent: tuple_delta_t::operator*= in hb-ot-var-common.hh:372-393
func (t *tupleDelta) scale(scalar float32) {
	if scalar == 1 {
		return
	}
	for i := range t.indices {
		if !t.indices[i] {
			continue
		}
		t.deltasX[i] *= scalar
		if len(t.deltasY) > 0 {
			t.deltasY[i] *= scalar
		}
	}
}

// changeAxisLimit rebases the tuple to the new limit of one axis. The
// result is the tuple itself, the tuples of the solutions, or nothing
// when the tuple drops out.
// HarfBuzz equivalent: tuple_delta_t::change_tuple_var_axis_limit in
// hb-ot-var-common.hh:395-456
func (t tupleDelta) changeAxisLimit(tag ot.Tag, limit triple, distances tripleDistances) []tupleDelta {
	tent, ok := t.axisTuples[tag]
	if !ok {
		return []tupleDelta{t}
	}
	if (tent.minimum < 0 && tent.maximum > 0) ||
		!(tent.minimum <= tent.middle && tent.middle <= tent.maximum) {
		return nil
	}
	if tent.middle == 0 {
		return []tupleDelta{t}
	}
	if !limit.isPoint() &&
		!(-1 <= limit.minimum && limit.minimum <= limit.middle &&
			limit.middle <= limit.maximum && limit.maximum <= 1) {
		return nil
	}

	solutions := rebaseTent(tent, limit, distances)
	out := make([]tupleDelta, 0, len(solutions))
	for i, s := range solutions {
		var v tupleDelta
		if i < len(solutions)-1 {
			v = t.clone()
		} else {
			v = t
		}
		if s.tent == (triple{}) {
			delete(v.axisTuples, tag)
		} else {
			v.axisTuples[tag] = s.tent
		}
		v.scale(s.scalar)
		out = append(out, v)
	}
	return out
}

// tupleVariations are the tuples of one VarData (or of one glyph).
// HarfBuzz equivalent: TupleVariationData::tuple_variations_t in
// hb-ot-var-common.hh:974-1500
type tupleVariations struct {
	tupleVars []tupleDelta

	// gvar and cvar (tuple_variations.go): the compiled point sets by
	// content with their use count, the keys in first-use order and the
	// iteration order of HarfBuzz' point_data_map, the shared point set,
	// the compiled size and padding, and whether the glyph is a composite
	// (for the IUP optimization).
	pointData        map[string][]byte
	pointSetCount    map[string]int
	pointSetKeys     []string
	pointSetOrder    hbHashmapOrder
	sharedPointsKey  string
	hasSharedPoints  bool
	compiledByteSize int
	needsPadding     bool
	isComposite      bool
}

// changeAxisLimits rebases every tuple to the new limits, axis by axis
// in tag order.
// HarfBuzz equivalent: tuple_variations_t::change_tuple_variations_axis_limits
// in hb-ot-var-common.hh:1166-1219
func (tv *tupleVariations) changeAxisLimits(location map[ot.Tag]triple, distances map[ot.Tag]tripleDistances) {
	tags := make([]ot.Tag, 0, len(location))
	for t := range location {
		tags = append(tags, t)
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i] < tags[j] })
	for _, tag := range tags {
		limit := location[tag]
		d := tripleDistances{1, 1}
		if v, ok := distances[tag]; ok {
			d = v
		}
		var newVars []tupleDelta
		for _, v := range tv.tupleVars {
			newVars = append(newVars, v.changeAxisLimit(tag, limit, d)...)
		}
		tv.tupleVars = newVars
	}
}

// merge adds tuples with the same region and drops the tuples whose axes
// are all pinned. (The IUP branch with contour points belongs to gvar.)
// HarfBuzz equivalent: tuple_variations_t::merge_tuple_variations in
// hb-ot-var-common.hh:1221-1264
func (tv *tupleVariations) merge() {
	var newVars []tupleDelta
	m := make(map[string]int)
	for _, v := range tv.tupleVars {
		if len(v.axisTuples) == 0 {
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
}

// instantiate rebases and merges the tuples (without IUP optimization).
// HarfBuzz equivalent: tuple_variations_t::instantiate in
// hb-ot-var-common.hh:1358-1394
func (tv *tupleVariations) instantiate(location map[ot.Tag]triple, distances map[ot.Tag]tripleDistances) {
	if len(tv.tupleVars) == 0 {
		return
	}
	tv.changeAxisLimits(location, distances)
	tv.merge()
}

// itemVariations is item_variations_t: an ItemVariationStore decompiled
// for instancing and compiled back.
// HarfBuzz equivalent: item_variations_t in hb-ot-var-common.hh:1834-2597
type itemVariations struct {
	// vars has one entry per retained VarData, all tuples with
	// varDataNumRows rows.
	vars           []tupleVariations
	varDataNumRows []int
	// origRegionList are the regions of the source store.
	origRegionList []axisTuples
	// regionList are the regions of the instanced store: the source
	// regions still in use in their order, then the new ones.
	regionList []axisTuples
	regionMap  map[string]int
	// encodings are the VarData of the result, each with its rows.
	encodings []*deltaRowEncoding
	// varIdxMap maps the old to the new variation indices (empty when
	// not optimized).
	varIdxMap map[uint32]uint32
	hasLong   bool
}

// regionsOfStore reads the VarRegionList of a store as regions with the
// axis tags of axesOldIndexTagMap; ok is false when an axis has no tag.
// HarfBuzz equivalent: VarRegionList::get_var_region(s) in
// hb-ot-layout-common.hh:2924-2967
func regionsOfStore(store []byte, axesOldIndexTagMap map[int]ot.Tag) ([]axisTuples, bool) {
	if len(store) < 8 {
		return nil, false
	}
	off := int(binary.BigEndian.Uint32(store[2:]))
	if off == 0 || off+4 > len(store) {
		return nil, true // Null VarRegionList: no regions
	}
	axisCount := int(binary.BigEndian.Uint16(store[off:]))
	regionCount := int(binary.BigEndian.Uint16(store[off+2:]) & 0x7FFF)
	if off+4+6*axisCount*regionCount > len(store) {
		return nil, false
	}
	regions := make([]axisTuples, 0, regionCount)
	for r := 0; r < regionCount; r++ {
		region := make(axisTuples)
		for i := 0; i < axisCount; i++ {
			tag, ok := axesOldIndexTagMap[i]
			if !ok {
				return nil, false
			}
			p := store[off+4+6*(r*axisCount+i):]
			minV := float32(int16(binary.BigEndian.Uint16(p))) / 16384
			defV := float32(int16(binary.BigEndian.Uint16(p[2:]))) / 16384
			maxV := float32(int16(binary.BigEndian.Uint16(p[4:]))) / 16384
			if defV != 0 {
				region[tag] = triple{minV, defV, maxV}
			}
		}
		regions = append(regions, region)
	}
	return regions, true
}

// createFromItemVarStore decompiles store. With innerMaps only the
// listed rows of each VarData are kept, and VarData without rows are
// left out.
// HarfBuzz equivalent: item_variations_t::create_from_item_varstore in
// hb-ot-var-common.hh:2041-2073, tuple_variations_t::create_from_item_var_data
// at :1110-1163
func (iv *itemVariations) createFromItemVarStore(store []byte, axesOldIndexTagMap map[int]ot.Tag, innerMaps [][]uint16) bool {
	regions, ok := regionsOfStore(store, axesOldIndexTagMap)
	if !ok {
		return false
	}
	iv.origRegionList = regions
	numVarData := varStoreSubtableCount(store)
	if innerMaps != nil && len(innerMaps) != numVarData {
		return false
	}
	numTupleAxes := 0
	for i := 0; i < numVarData; i++ {
		var inner []uint16
		if innerMaps != nil {
			inner = innerMaps[i]
			if len(inner) == 0 {
				continue
			}
		}
		var tv tupleVariations
		itemCount := 0
		vd := parseVarData(store, int(binary.BigEndian.Uint32(store[8+4*i:])))
		if vd != nil {
			if innerMaps != nil {
				itemCount = len(inner)
			} else {
				itemCount = vd.itemCount
			}
		}
		if vd != nil && itemCount > 0 {
			regionTuple := make(map[int]int)
			for r, regionIndex := range vd.regionIndices {
				if int(regionIndex) >= len(regions) {
					return false
				}
				row := func(k int) int {
					if innerMaps != nil {
						return int(inner[k])
					}
					return k
				}
				// A region the VarData references again adds to its tuple.
				if ti, ok := regionTuple[int(regionIndex)]; ok {
					t := &tv.tupleVars[ti]
					for k := 0; k < itemCount; k++ {
						t.deltasX[k] += float32(vd.itemDelta(row(k), r))
					}
					continue
				}
				region := regions[regionIndex]
				numTupleAxes += len(region)
				if numTupleAxes > hbVarstoreMaxTupleAxes {
					return false
				}
				t := tupleDelta{
					indices: make([]bool, itemCount),
					deltasX: make([]float32, itemCount),
				}
				for k := 0; k < itemCount; k++ {
					t.indices[k] = true
					t.deltasX[k] = float32(vd.itemDelta(row(k), r))
				}
				t.axisTuples = region.clone()
				regionTuple[int(regionIndex)] = len(tv.tupleVars)
				tv.tupleVars = append(tv.tupleVars, t)
			}
		}
		iv.varDataNumRows = append(iv.varDataNumRows, itemCount)
		iv.vars = append(iv.vars, tv)
	}
	return true
}

// avar2RegionIsDead reports whether a partial avar2 instance can never
// reach a region: a valid tent on an axis with a reachable range whose
// support lies outside it. Invalid tents evaluate as constant 1 and never
// kill a region.
// HarfBuzz equivalent: _hb_avar2_region_is_dead in
// hb-ot-layout-common.hh:2985-3008
func avar2RegionIsDead(region axisTuples, reachable map[ot.Tag]triple) bool {
	for tag, tent := range region {
		r, ok := reachable[tag]
		if !ok {
			continue
		}
		start := int(roundf32(tent.minimum * 16384))
		peak := int(roundf32(tent.middle * 16384))
		end := int(roundf32(tent.maximum * 16384))
		if peak == 0 {
			continue
		}
		if start > peak || peak > end {
			continue
		}
		if start < 0 && end > 0 {
			continue
		}
		lo := int(roundf32(r.minimum * 16384))
		hi := int(roundf32(r.maximum * 16384))
		// Endpoints have zero support unless they are also the peak.
		// Preserve one-sided peaks exactly on a reachable boundary.
		if (hi <= start && hi < peak) || (lo >= end && lo > peak) {
			return true
		}
	}
	return false
}

// cullUnreachable drops the tuples whose region a partial avar2 instance
// can never reach.
// HarfBuzz equivalent: tuple_variations_t::cull_unreachable in
// hb-ot-var-common.hh:1343-1356
func (tv *tupleVariations) cullUnreachable(reachable map[ot.Tag]triple) {
	j := 0
	for i := range tv.tupleVars {
		if avar2RegionIsDead(tv.tupleVars[i].axisTuples, reachable) {
			continue
		}
		tv.tupleVars[j] = tv.tupleVars[i]
		j++
	}
	tv.tupleVars = tv.tupleVars[:j]
}

// instantiateTupleVars rebases and merges the tuples of every VarData and
// builds the region list.
// HarfBuzz equivalent: item_variations_t::instantiate_tuple_vars in
// hb-ot-var-common.hh:2075-2086
func (iv *itemVariations) instantiateTupleVars(location map[ot.Tag]triple, distances map[ot.Tag]tripleDistances) bool {
	iv.instantiateTupleVarsNoRegions(location, distances)
	return iv.buildRegionList()
}

// instantiateTupleVarsNoRegions is instantiate_tuple_vars with
// build_regions false: the region list is built later.
// HarfBuzz equivalent: item_variations_t::instantiate_tuple_vars in
// hb-ot-var-common.hh:2075-2086
func (iv *itemVariations) instantiateTupleVarsNoRegions(location map[ot.Tag]triple, distances map[ot.Tag]tripleDistances) {
	for i := range iv.vars {
		iv.vars[i].instantiate(location, distances)
	}
}

// addVarData adds a VarData without tuples and returns its outer index.
// HarfBuzz equivalent: item_variations_t::add_vardata in
// hb-ot-var-common.hh:2088-2093
func (iv *itemVariations) addVarData(itemCount int) int {
	iv.vars = append(iv.vars, tupleVariations{})
	iv.varDataNumRows = append(iv.varDataNumRows, itemCount)
	return len(iv.vars) - 1
}

// itemCount returns the number of rows of VarData outer.
// HarfBuzz equivalent: item_variations_t::get_item_count in
// hb-ot-var-common.hh:2096-2097
func (iv *itemVariations) itemCount(outer int) int {
	if outer < len(iv.varDataNumRows) {
		return iv.varDataNumRows[outer]
	}
	return 0
}

// duplicateRow appends a copy of row inner of VarData outer and returns
// its index, -1 on failure. It gives an axis a private copy of a row the
// avar2 VarIdxMap shares between axes before offset compensation is
// written into it.
// HarfBuzz equivalent: item_variations_t::duplicate_row in
// hb-ot-var-common.hh:2104-2125
func (iv *itemVariations) duplicateRow(outer, inner int) int {
	if outer >= len(iv.vars) || inner >= iv.varDataNumRows[outer] || iv.varDataNumRows[outer] >= 0xFFFF {
		return -1
	}
	for k := range iv.vars[outer].tupleVars {
		t := &iv.vars[outer].tupleVars[k]
		if inner >= len(t.deltasX) || inner >= len(t.indices) {
			return -1
		}
		t.indices = append(t.indices, t.indices[inner])
		t.deltasX = append(t.deltasX, t.deltasX[inner])
		if inner < len(t.deltasY) {
			t.deltasY = append(t.deltasY, t.deltasY[inner])
		}
	}
	n := iv.varDataNumRows[outer]
	iv.varDataNumRows[outer]++
	return n
}

// addTuple adds a tuple to VarData outer with the single delta at row
// inner; an empty region is a constant (bias) tuple.
// HarfBuzz equivalent: item_variations_t::add_tuple in
// hb-ot-var-common.hh:2129-2146
func (iv *itemVariations) addTuple(outer int, region axisTuples, inner, delta, itemCount int) {
	if outer >= len(iv.vars) {
		return
	}
	t := tupleDelta{
		axisTuples: region,
		indices:    make([]bool, itemCount),
		deltasX:    make([]float32, itemCount),
	}
	for i := range t.indices {
		t.indices[i] = true
	}
	t.deltasX[inner] = float32(delta)
	iv.vars[outer].tupleVars = append(iv.vars[outer].tupleVars, t)
}

// instantiate decompiles store, instances it to the axis limits of the
// plan and compiles it back. optimize merges the VarData encodings and
// fills varIdxMap; useNoVariationIdx drops rows that are all zeros.
// HarfBuzz equivalent: item_variations_t::instantiate in
// hb-ot-var-common.hh:1897-1917; the layout condition values (condition
// format 2, ConditionValue) are not ported.
func (iv *itemVariations) instantiate(store []byte, p *Plan, optimize, useNoVariationIdx bool, innerMaps [][]uint16) bool {
	if !iv.createFromItemVarStore(store, p.axesOldIndexTagMap, innerMaps) {
		return false
	}
	// avar2 partial instancing: cull unreachable regions.
	if p.hasAvar2 && len(p.avar2ReachableRanges) > 0 {
		for i := range iv.vars {
			iv.vars[i].cullUnreachable(p.avar2ReachableRanges)
		}
	}
	if !iv.instantiateTupleVars(p.axesLocation, p.axesTripleDistances) {
		return false
	}
	return iv.asItemVarStore(optimize, useNoVariationIdx)
}

// roundDelta is hb_clamp_to<int> (roundf ((double) d)); HarfBuzz' roundf
// is floor (x + .5), here the double overload.
func roundDelta(d float32) int {
	r := roundf64(float64(d))
	if r < math.MinInt32 {
		return math.MinInt32
	}
	if r > math.MaxInt32 {
		return math.MaxInt32
	}
	return int(r)
}

// buildRegionList collects the regions that have a delta after
// rounding: the source regions in their order, then the new ones in the
// order they appear.
// HarfBuzz equivalent: item_variations_t::build_region_list in
// hb-ot-var-common.hh:2147-2217
func (iv *itemVariations) buildRegionList() bool {
	allRegions := make(map[string]bool)
	usedRegions := make(map[string]bool)
	var allUniqueRegions []axisTuples
	for _, sub := range iv.vars {
		for _, t := range sub.tupleVars {
			k := t.axisTuples.key()
			if !usedRegions[k] {
				for _, d := range t.deltasX {
					if roundDelta(d) != 0 {
						usedRegions[k] = true
						break
					}
				}
			}
			if allRegions[k] {
				continue
			}
			allRegions[k] = true
			allUniqueRegions = append(allUniqueRegions, t.axisTuples)
		}
	}
	if len(allRegions) == 0 || len(allUniqueRegions) == 0 {
		return true
	}
	iv.regionMap = make(map[string]int)
	for _, r := range iv.origRegionList {
		k := r.key()
		if !allRegions[k] || !usedRegions[k] {
			continue
		}
		iv.regionMap[k] = len(iv.regionList)
		iv.regionList = append(iv.regionList, r)
		delete(allRegions, k)
	}
	for _, r := range allUniqueRegions {
		k := r.key()
		if !allRegions[k] || !usedRegions[k] {
			continue
		}
		iv.regionMap[k] = len(iv.regionList)
		iv.regionList = append(iv.regionList, r)
		delete(allRegions, k)
	}
	return true
}

// deltaRowEncoding is a VarData being built: the byte width needed per
// region (column) and its rows.
// HarfBuzz equivalent: delta_row_encoding_t in hb-ot-layout-common.hh:2425-2603
// (ported from fontTools' _Encoding)
type deltaRowEncoding struct {
	chars    []uint8
	width    int
	overhead int
	items    []*[]int
}

// newDeltaRowEncoding is the constructor of delta_row_encoding_t.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2473-2483
func newDeltaRowEncoding(rows []*[]int, numCols int) *deltaRowEncoding {
	e := &deltaRowEncoding{items: rows, chars: make([]uint8, numCols)}
	e.calculateChars()
	return e
}

// charsWidth is chars_t::get_width.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2436-2447
func charsWidth(chars []uint8) (width, columns int) {
	for _, v := range chars {
		width += int(v)
		if v != 0 {
			columns++
		}
	}
	return
}

// combineWidth is chars_t::combine_width.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2449-2461
func (e *deltaRowEncoding) combineWidth(o *deltaRowEncoding) (width, columns int) {
	for i, a := range e.chars {
		v := max(a, o.chars[i])
		width += int(v)
		if v != 0 {
			columns++
		}
	}
	return
}

// merge adds the rows of o and widens the columns.
// HarfBuzz equivalent: delta_row_encoding_t::merge in hb-ot-layout-common.hh:2485-2496
func (e *deltaRowEncoding) merge(o *deltaRowEncoding) {
	e.items = append(e.items, o.items...)
	for i := range e.chars {
		e.chars[i] = max(e.chars[i], o.chars[i])
	}
	e.charsChanged()
}

// charsChanged is chars_changed.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2498-2503
func (e *deltaRowEncoding) charsChanged() {
	w, c := charsWidth(e.chars)
	e.width = w
	e.overhead = charsOverhead(c)
}

// calculateChars is calculate_chars: 0/1/2/4 bytes per column.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2505-2539
func (e *deltaRowEncoding) calculateChars() {
	longWords := false
	for _, row := range e.items {
		for i, v := range *row {
			switch {
			case v == 0:
			case v > 32767 || v < -32768:
				longWords = true
				e.chars[i] = max(e.chars[i], 4)
			case v > 127 || v < -128:
				e.chars[i] = max(e.chars[i], 2)
			default:
				e.chars[i] = max(e.chars[i], 1)
			}
		}
	}
	if longWords {
		for i, v := range e.chars {
			if v == 1 {
				e.chars[i] = 2
			}
		}
	}
	e.charsChanged()
}

// charsOverhead is get_chars_overhead: the LOffset, the VarData header
// and the region indices.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2547-2551
func charsOverhead(numColumns int) int { return 4 + 6 + numColumns*2 }

// gain is get_gain.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2553-2557
func (e *deltaRowEncoding) gain(additionalBytesPerRows int) int {
	return max(0, e.overhead-len(e.items)*additionalBytesPerRows)
}

// gainFromMerging is gain_from_merging.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2559-2583
func (e *deltaRowEncoding) gainFromMerging(o *deltaRowEncoding) int {
	additional := o.width - e.width
	if additional > 0 {
		if e.gain(additional) == 0 {
			return 0
		}
	} else {
		if o.gain(-additional) == 0 {
			return 0
		}
	}
	combinedWidth, combinedColumns := e.combineWidth(o)
	g := e.overhead + o.overhead
	g -= (combinedWidth - e.width) * len(e.items)
	g -= (combinedWidth - o.width) * len(o.items)
	g -= charsOverhead(combinedColumns)
	return g
}

// cmpChars is hb_array_t::cmp: the longer array first, then memcmp with
// the arguments swapped.
// HarfBuzz equivalent: hb-array.hh:165-170
func cmpChars(a, b []uint8) int {
	if len(a) != len(b) {
		return len(b) - len(a)
	}
	for i := range a {
		if b[i] != a[i] {
			return int(b[i]) - int(a[i])
		}
	}
	return 0
}

// cmpEncoding is delta_row_encoding_t::cmp: narrower first, then by
// chars in reverse.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2588-2598
func cmpEncoding(a, b *deltaRowEncoding) int {
	if a.width != b.width {
		return a.width - b.width
	}
	return cmpChars(b.chars, a.chars)
}

// cmpRowContents compares rows lexicographically.
// HarfBuzz equivalent: item_variations_t::_cmp_row_contents in
// hb-ot-var-common.hh:2559-2567
func cmpRowContents(a, b []int) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		if a[i] != b[i] {
			if a[i] < b[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(a) < len(b):
		return -1
	case len(a) > len(b):
		return 1
	}
	return 0
}

// rowSort is row_sort_t: a row with an index.
type rowSort struct {
	row   *[]int
	index uint32
}

// combinedGain is combined_gain_idx_tuple_t: higher gains first, then by
// the indices of the two encodings.
// HarfBuzz equivalent: hb-ot-var-common.hh:2223-2247
func combinedGain(gain, i, j int) uint64 {
	return uint64(0xFFFFFF-gain)<<40 | uint64(i)<<20 | uint64(j)
}

// gainQueue is hb_priority_queue_t<combined_gain_idx_tuple_t>; the keys
// are unique, so the pop order is that of HarfBuzz' heap.
type gainQueue []uint64

func (q gainQueue) Len() int           { return len(q) }
func (q gainQueue) Less(i, j int) bool { return q[i] < q[j] }
func (q gainQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *gainQueue) Push(x any)        { *q = append(*q, x.(uint64)) }
func (q *gainQueue) Pop() any {
	old := *q
	v := old[len(old)-1]
	*q = old[:len(old)-1]
	return v
}

// asItemVarStore compiles the tuples into delta rows and VarData
// encodings.
// HarfBuzz equivalent: item_variations_t::as_item_varstore in
// hb-ot-var-common.hh:2249-2487
func (iv *itemVariations) asItemVarStore(optimize, useNoVariationIdx bool) bool {
	if len(iv.regionList) == 0 {
		return true
	}
	numCols := len(iv.regionList)
	totalRows := 0
	for _, n := range iv.varDataNumRows {
		totalRows += n
	}
	if totalRows > hbSubsetMaxVarstoreRows || uint64(totalRows)*uint64(numCols) > hbSubsetMaxVarstoreDeltas {
		return false
	}
	deltaRows := make([][]int, totalRows)
	for i := range deltaRows {
		deltaRows[i] = make([]int, numCols)
	}

	frontMapping := make(map[uint32]*[]int)
	var frontKeys []uint32
	var allRows []*[]int
	var allRowsMajor []int
	startRow := 0
	for major, tuples := range iv.vars {
		numRows := iv.varDataNumRows[major]
		if numRows == 0 {
			continue
		}
		for _, t := range tuples.tupleVars {
			if len(t.deltasX) != numRows {
				return false
			}
			col, ok := iv.regionMap[t.axisTuples.key()]
			if !ok {
				continue
			}
			for i := 0; i < numRows; i++ {
				sum := int64(deltaRows[startRow+i][col]) + int64(roundDelta(t.deltasX[i]))
				if sum < math.MinInt32 || sum > math.MaxInt32 {
					return false
				}
				deltaRows[startRow+i][col] = int(sum)
				if sum < -32768 || sum > 32767 {
					iv.hasLong = true
				}
			}
		}
		for minor := 0; minor < numRows; minor++ {
			row := &deltaRows[startRow+minor]
			if useNoVariationIdx {
				allZeros := true
				for _, d := range *row {
					if d != 0 {
						allZeros = false
						break
					}
				}
				if allZeros {
					continue
				}
			}
			k := uint32(major)<<16 + uint32(minor)
			frontMapping[k] = row
			frontKeys = append(frontKeys, k)
			allRows = append(allRows, row)
			allRowsMajor = append(allRowsMajor, major)
		}
		startRow += numRows
	}

	// Drop duplicate rows, keeping the first in major/minor order; only
	// when optimizing, otherwise the old indices have to stay valid.
	var dropped []bool
	if optimize {
		order := make([]rowSort, len(allRows))
		dropped = make([]bool, len(allRows))
		for i, r := range allRows {
			order[i] = rowSort{r, uint32(i)}
		}
		sort.Slice(order, func(i, j int) bool {
			if c := cmpRowContents(*order[i].row, *order[j].row); c != 0 {
				return c < 0
			}
			return order[i].index < order[j].index
		})
		for k := 1; k < len(order); k++ {
			if cmpRowContents(*order[k-1].row, *order[k].row) == 0 {
				dropped[order[k].index] = true
			}
		}
	}

	// One encoding per major from the kept rows, in the original order.
	var encodingObjs []*deltaRowEncoding
	ridx := 0
	for major := range iv.vars {
		var majorRows []*[]int
		for ridx < len(allRows) && allRowsMajor[ridx] == major {
			if !optimize || !dropped[ridx] {
				majorRows = append(majorRows, allRows[ridx])
			}
			ridx++
		}
		if len(majorRows) > 0 {
			encodingObjs = append(encodingObjs, newDeltaRowEncoding(majorRows, numCols))
		}
	}

	if !optimize {
		iv.encodings = encodingObjs
		return true
	}

	// HarfBuzz keeps the encodings of the source store and combines them
	// where it gains bytes, instead of optimizing from scratch like
	// fontTools.
	hbQsortInline(encodingObjs, cmpEncoding)

	var queue gainQueue
	numTodos := len(encodingObjs)
	for i := 0; i < numTodos; i++ {
		for j := i + 1; j < numTodos; j++ {
			if g := encodingObjs[i].gainFromMerging(encodingObjs[j]); g > 0 {
				queue = append(queue, combinedGain(g, i, j))
			}
		}
	}
	heap.Init(&queue)

	removed := make(map[int]bool)
	for queue.Len() > 0 {
		t := heap.Pop(&queue).(uint64)
		i := int((t >> 20) & 0xFFFFF)
		j := int(t & 0xFFFFF)
		if removed[i] || removed[j] {
			continue
		}
		encoding := encodingObjs[i]
		other := encodingObjs[j]
		removed[i] = true
		removed[j] = true
		encoding.merge(other)

		for idx := range encodingObjs {
			if removed[idx] {
				continue
			}
			obj := encodingObjs[idx]
			// The same encoding exists already: combine it.
			if obj.width == encoding.width && cmpChars(obj.chars, encoding.chars) == 0 {
				encoding.items = append(encoding.items, obj.items...)
				removed[idx] = true
				continue
			}
			if g := encoding.gainFromMerging(obj); g > 0 {
				heap.Push(&queue, combinedGain(g, idx, len(encodingObjs)))
			}
		}
		// The merged encoding moves to the end; its old slot is removed.
		encodingObjs = append(encodingObjs, encoding)
		encodingObjs[i] = &deltaRowEncoding{}
	}

	numFinal := len(encodingObjs) - len(removed)
	if numFinal <= 0 {
		return false
	}
	iv.encodings = make([]*deltaRowEncoding, 0, numFinal)
	for i, e := range encodingObjs {
		if removed[i] {
			continue
		}
		iv.encodings = append(iv.encodings, e)
	}
	return iv.compileVarIdxMap(frontMapping, frontKeys)
}

// compileVarIdxMap sorts the rows of every encoding, splits encodings
// with more than 0xFFFF rows and maps each old variation index to the
// new one of its row content.
// HarfBuzz equivalent: item_variations_t::compile_varidx_map in
// hb-ot-var-common.hh:2489-2550
func (iv *itemVariations) compileVarIdxMap(frontMapping map[uint32]*[]int, frontKeys []uint32) bool {
	var backMapping []rowSort
	var split []*deltaRowEncoding
	for _, e := range iv.encodings {
		if len(e.items) == 0 {
			return false
		}
		sort.Slice(e.items, func(a, b int) bool { return cmpRowContents(*e.items[a], *e.items[b]) < 0 })
		numRows := len(e.items)
		for start := 0; start < numRows; start += 0xFFFF {
			chunk := min(numRows-start, 0xFFFF)
			rows := make([]*[]int, 0, chunk)
			major := uint32(len(split))
			for minor := 0; minor < chunk; minor++ {
				row := e.items[start+minor]
				rows = append(rows, row)
				backMapping = append(backMapping, rowSort{row, major<<16 + uint32(minor)})
			}
			split = append(split, &deltaRowEncoding{chars: e.chars, width: e.width, overhead: e.overhead, items: rows})
		}
	}
	iv.encodings = split

	sort.Slice(backMapping, func(a, b int) bool {
		if c := cmpRowContents(*backMapping[a].row, *backMapping[b].row); c != 0 {
			return c < 0
		}
		return backMapping[a].index < backMapping[b].index
	})
	iv.varIdxMap = make(map[uint32]uint32, len(frontKeys))
	for _, old := range frontKeys {
		row := *frontMapping[old]
		k := sort.Search(len(backMapping), func(i int) bool { return cmpRowContents(*backMapping[i].row, row) >= 0 })
		if k < len(backMapping) && cmpRowContents(*backMapping[k].row, row) == 0 {
			iv.varIdxMap[old] = backMapping[k].index
		} else {
			iv.varIdxMap[old] = noVariationsIndex
		}
	}
	return true
}

// f2dot14 is F2DOT14::set_float: roundf (f * 16384), HarfBuzz' roundf
// being floorf (x + .5f).
// HarfBuzz equivalent: hb-open-type.hh:258 (set_float), hb-algs.hh:343-350
func f2dot14(f float32) uint16 {
	return uint16(int16(roundf32(f * 16384)))
}

// serializeItemVarStore writes the instanced store; ok is false when it
// has no regions or no VarData, HarfBuzz then fails the serialization
// and the caller drops the store.
// HarfBuzz equivalent: ItemVariationStore::serialize from encodings in
// hb-ot-layout-common.hh:3724-3752, VarRegionList::serialize at
// :2840-2891, VarData::serialize from rows at :3227-3307
func (iv *itemVariations) serializeItemVarStore(axisTags []ot.Tag) (out []byte, ok bool) {
	axisCount := len(axisTags)
	regionCount := len(iv.regionList)
	if axisCount == 0 || regionCount == 0 || len(iv.encodings) == 0 {
		return nil, false
	}
	if regionCount > 0x7FFF || axisCount > 0xFFFF || len(iv.encodings) > hbSubsetMaxVarstoreSubtable {
		return nil, false
	}

	regionList := binary.BigEndian.AppendUint16(nil, uint16(axisCount))
	regionList = binary.BigEndian.AppendUint16(regionList, uint16(regionCount))
	for _, region := range iv.regionList {
		for _, tag := range axisTags {
			if c, ok := region[tag]; ok {
				regionList = binary.BigEndian.AppendUint16(regionList, f2dot14(c.minimum))
				regionList = binary.BigEndian.AppendUint16(regionList, f2dot14(c.middle))
				regionList = binary.BigEndian.AppendUint16(regionList, f2dot14(c.maximum))
			} else {
				regionList = append(regionList, 0, 0, 0, 0, 0, 0)
			}
		}
	}

	headerSize := 8 + 4*len(iv.encodings)
	out = make([]byte, headerSize)
	binary.BigEndian.PutUint16(out[0:], 1)
	binary.BigEndian.PutUint32(out[2:], uint32(len(out)))
	out = append(out, regionList...)
	binary.BigEndian.PutUint16(out[6:], uint16(len(iv.encodings)))
	for i, e := range iv.encodings {
		vd, ok := serializeVarDataRows(iv.hasLong, e.items)
		if !ok {
			return nil, false
		}
		binary.BigEndian.PutUint32(out[8+4*i:], uint32(len(out)))
		out = append(out, vd...)
	}
	return out, true
}

// serializeVarDataRows writes a VarData with the given rows, a delta per
// region of the region list: the columns with deltas, words first.
// HarfBuzz equivalent: VarData::serialize in hb-ot-layout-common.hh:3227-3307,
// set_item_delta_fast
func serializeVarDataRows(hasLong bool, rows []*[]int) ([]byte, bool) {
	rowCount := len(rows)
	if rowCount == 0 || rowCount > 0xFFFF {
		return nil, false
	}
	const (
		kZero = iota
		kNonWord
		kWord
	)
	minThreshold, maxThreshold := -128, 127
	if hasLong {
		minThreshold, maxThreshold = -32768, 32767
	}
	numRegions := len(*rows[0])
	deltaSz := make([]int, numRegions)
	wordCount := 0
	for r := 0; r < numRegions; r++ {
		for _, row := range rows {
			d := (*row)[r]
			if d < minThreshold || d > maxThreshold {
				deltaSz[r] = kWord
				wordCount++
				break
			} else if d != 0 {
				deltaSz[r] = kNonWord
			}
		}
	}

	// Reorder the regions: words, then non-words.
	riMap := make(map[int]int)
	wordIndex, nonWordIndex := 0, wordCount
	for r := 0; r < numRegions; r++ {
		if deltaSz[r] == kZero {
			continue
		}
		newR := nonWordIndex
		if deltaSz[r] == kWord {
			newR = wordIndex
			wordIndex++
		} else {
			nonWordIndex++
		}
		riMap[newR] = r
	}
	wordSizeCount := uint16(wordCount)
	if hasLong {
		wordSizeCount |= 0x8000
	}
	riCount := len(riMap)
	out := binary.BigEndian.AppendUint16(nil, uint16(rowCount))
	out = binary.BigEndian.AppendUint16(out, wordSizeCount)
	out = binary.BigEndian.AppendUint16(out, uint16(riCount))
	for r := 0; r < riCount; r++ {
		out = binary.BigEndian.AppendUint16(out, uint16(riMap[r]))
	}
	for _, row := range rows {
		for r := 0; r < riCount; r++ {
			d := (*row)[riMap[r]]
			switch {
			case hasLong && r < wordCount:
				out = binary.BigEndian.AppendUint32(out, uint32(int32(d)))
			case hasLong || r < wordCount:
				out = binary.BigEndian.AppendUint16(out, uint16(int16(d)))
			default:
				out = append(out, byte(int8(d)))
			}
		}
	}
	return out, true
}
