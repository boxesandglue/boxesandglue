package subset

import (
	"encoding/binary"
	"math/bits"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// HVAR/VVAR subsetting without instancing, ported from HarfBuzz'
// hb-ot-var-hvar-table.hh (index_map_subset_plan_t, hvarvvar_subset_plan_t,
// HVARVVAR::_subset).

// incBimap is hb_inc_bimap_t: old values get consecutive new values in
// the order they are added; sort renumbers them in the order of the old
// values.
type incBimap struct {
	fwd  map[uint32]uint32
	back []uint32
}

func newIncBimap() *incBimap { return &incBimap{fwd: make(map[uint32]uint32)} }

func (m *incBimap) add(v uint32) {
	if _, ok := m.fwd[v]; ok {
		return
	}
	m.fwd[v] = uint32(len(m.back))
	m.back = append(m.back, v)
}

// addSorted is hb_inc_bimap_t::add_set: an hb_set_t iterates in order.
func (m *incBimap) addSorted(set map[uint32]bool) {
	for _, v := range sortedUint32(set) {
		m.add(v)
	}
}

// get returns the new value, HB_MAP_VALUE_INVALID if v was not added.
func (m *incBimap) get(v uint32) uint32 {
	if n, ok := m.fwd[v]; ok {
		return n
	}
	return 0xFFFFFFFF
}

func (m *incBimap) sort() {
	sort.Slice(m.back, func(i, j int) bool { return m.back[i] < m.back[j] })
	for i, v := range m.back {
		m.fwd[v] = uint32(i)
	}
}

func sortedUint32(set map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// bitStorage is hb_bit_storage: the number of bits needed for v.
func bitStorage(v uint32) int { return bits.Len32(v) }

// indexMapSubsetPlan is index_map_subset_plan_t.
type indexMapSubsetPlan struct {
	mapCount, fullMapCount       int
	canDropToImplicit            bool
	maxInners                    []uint32
	outerBitCount, innerBitCount int
	outputMap                    []uint32
	newToOld                     []subsetGlyph
}

// mapIndex is DeltaSetIndexMap::map, or the glyph ID without a map.
func mapIndex(m *ot.DeltaSetIndexMap, gid ot.GlyphID) uint32 {
	if m == nil {
		return uint32(gid)
	}
	return m.Map(uint32(gid))
}

// init collects the outer and inner indices the retained glyphs use.
// HarfBuzz equivalent: hb-ot-var-hvar-table.hh:45-114 (index_map_subset_plan_t::init)
func (ip *indexMapSubsetPlan) init(indexMap *ot.DeltaSetIndexMap, outerMap *incBimap,
	innerSets []map[uint32]bool, glyphs []subsetGlyph, bypassEmpty bool) {
	ip.newToOld = glyphs
	ip.mapCount = 0
	if len(glyphs) > 0 {
		ip.fullMapCount = int(glyphs[len(glyphs)-1].newGID) + 1
	}
	// Only the advance mapping may be dropped in favor of implicit
	// glyph-id indexing, and only when the source had no map either.
	ip.canDropToImplicit = !bypassEmpty && indexMap == nil

	if bypassEmpty && (indexMap == nil || indexMap.MapCount() == 0) {
		return
	}
	ip.maxInners = make([]uint32, len(innerSets))

	if indexMap == nil {
		if len(glyphs) == 0 {
			return
		}
		ip.mapCount = int(glyphs[len(glyphs)-1].newGID) + 1
	} else {
		// Search backwards for a map value different from the last one.
		var lastVal uint32
		lastGID := -1
		for j := len(glyphs); j > 0; j-- {
			gid := int(glyphs[j-1].newGID)
			v := mapIndex(indexMap, glyphs[j-1].oldGID)
			if lastGID == -1 {
				lastVal, lastGID = v, gid
				continue
			}
			if v != lastVal {
				break
			}
			lastGID = gid
		}
		if lastGID == -1 {
			return
		}
		ip.mapCount = lastGID + 1
	}

	for _, g := range glyphs {
		if int(g.newGID) >= ip.mapCount {
			break
		}
		v := mapIndex(indexMap, g.oldGID)
		outer, inner := v>>16, v&0xFFFF
		outerMap.add(outer)
		if int(outer) < len(ip.maxInners) && inner > ip.maxInners[outer] {
			ip.maxInners[outer] = inner
		}
		if int(outer) >= len(innerSets) {
			return
		}
		innerSets[outer][inner] = true
	}
}

// remap computes the output map with the new outer and inner indices and
// the bit counts of its entries.
// HarfBuzz equivalent: hb-ot-var-hvar-table.hh:122-147 (index_map_subset_plan_t::remap)
func (ip *indexMapSubsetPlan) remap(inputMap *ot.DeltaSetIndexMap, outerMap *incBimap, innerMaps []*incBimap) {
	ip.outerBitCount, ip.innerBitCount = 1, 1
	for i, maxInner := range ip.maxInners {
		if len(innerMaps[i].back) == 0 {
			continue
		}
		bc := 1
		if maxInner != 0 {
			bc = bitStorage(innerMaps[i].get(maxInner))
		}
		ip.innerBitCount = max(ip.innerBitCount, bc)
	}

	ip.outputMap = make([]uint32, ip.mapCount)
	for _, g := range ip.newToOld {
		if int(g.newGID) >= ip.mapCount {
			break
		}
		v := mapIndex(inputMap, g.oldGID)
		outer := v >> 16
		newOuter := outerMap.get(outer)
		bc := 1
		if newOuter != 0 {
			bc = bitStorage(newOuter)
		}
		ip.outerBitCount = max(ip.outerBitCount, bc)
		var newInner uint32 = 0xFFFFFFFF
		if int(outer) < len(innerMaps) {
			newInner = innerMaps[outer].get(v & 0xFFFF)
		}
		ip.outputMap[g.newGID] = newOuter<<16 | newInner
	}
}

// remapAfterInstantiation maps the entries of the output map through the
// variation index map of the instanced store and recomputes the bit
// counts. ok is false when an entry has no new index.
// HarfBuzz equivalent: hb-ot-var-hvar-table.hh:156-184
// (index_map_subset_plan_t::remap_after_instantiation)
func (ip *indexMapSubsetPlan) remapAfterInstantiation(varIdxMap map[uint32]uint32) bool {
	ip.outerBitCount, ip.innerBitCount = 1, 1
	for _, g := range ip.newToOld {
		if int(g.newGID) >= ip.mapCount {
			break
		}
		v := ip.outputMap[g.newGID]
		newVarIdx, ok := varIdxMap[v]
		if !ok {
			return false
		}
		ip.outputMap[g.newGID] = newVarIdx
		outer := newVarIdx >> 16
		bc := 1
		if outer != 0 {
			bc = bitStorage(outer)
		}
		ip.outerBitCount = max(bc, ip.outerBitCount)
		inner := newVarIdx & 0xFFFF
		bc = 1
		if inner != 0 {
			bc = bitStorage(inner)
		}
		ip.innerBitCount = max(bc, ip.innerBitCount)
	}
	return true
}

func (ip *indexMapSubsetPlan) width() int { return (ip.outerBitCount + ip.innerBitCount + 7) / 8 }

// isIdentity reports whether the map can be left out: it is empty, or it
// is an advance map that maps every output glyph to itself.
// HarfBuzz equivalent: hb-ot-var-hvar-table.hh:186-197 (is_identity)
func (ip *indexMapSubsetPlan) isIdentity() bool {
	if len(ip.outputMap) == 0 {
		return true
	}
	if !ip.canDropToImplicit || ip.mapCount != ip.fullMapCount {
		return false
	}
	for i, v := range ip.outputMap {
		if v != uint32(i) {
			return false
		}
	}
	return true
}

// serialize writes the DeltaSetIndexMap: format 0 for up to 0xFFFF
// entries, format 1 above.
// HarfBuzz equivalent: hb-ot-layout-common.hh:3741-3772
// (DeltaSetIndexMapFormat01::serialize), :3839-3848 (DeltaSetIndexMap::serialize)
func (ip *indexMapSubsetPlan) serialize() []byte {
	return serializeDeltaSetIndexMap(ip.outputMap, ip.width(), ip.innerBitCount)
}

// serializeDeltaSetIndexMap writes a DeltaSetIndexMap of the 16.16
// variation indices in outputMap; nil when width or inner bit count are
// out of range.
// HarfBuzz equivalent: DeltaSetIndexMapFormat01::serialize in
// hb-ot-layout-common.hh:4125-4157, DeltaSetIndexMap::serialize at
// :4224-4234
func serializeDeltaSetIndexMap(outputMap []uint32, width, innerBits int) []byte {
	if len(outputMap) > 0 && ((innerBits-1)&^0xF != 0 || (width-1)&^0x3 != 0) {
		return nil
	}
	var out []byte
	if len(outputMap) <= 0xFFFF {
		out = []byte{0, byte((width-1)<<4 | (innerBits - 1)), 0, 0}
		binary.BigEndian.PutUint16(out[2:], uint16(len(outputMap)))
	} else {
		out = []byte{1, byte((width-1)<<4 | (innerBits - 1)), 0, 0, 0, 0}
		binary.BigEndian.PutUint32(out[2:], uint32(len(outputMap)))
	}
	for _, v := range outputMap {
		entry := make([]byte, width)
		if v != 0 {
			u := (v>>16)<<innerBits | v&0xFFFF
			for w := width; w > 0; {
				w--
				entry[w] = byte(u)
				u >>= 8
			}
		}
		out = append(out, entry...)
	}
	return out
}

// subsetHVARVVAR subsets HVAR (vertical false) or VVAR (vertical true):
// the item variation store keeps the rows the retained glyphs use, the
// index maps are remapped, and an advance map that becomes the identity
// is left out. A partial instance instances the store to the new axis
// limits (full instances drop the table before). nil if the table is not
// usable or the instanced store has no variations left.
// HarfBuzz equivalent: hb-ot-var-hvar-table.hh:225-287 (hvarvvar_subset_plan_t::init),
// :376-442 (HVARVVAR::_subset without the avar2 branch),
// :351-370, :483-494 (serialize_index_maps)
func (p *Plan) subsetHVARVVAR(src []byte, vertical bool) []byte {
	headerSize := 20
	if vertical {
		headerSize = 24
	}
	if len(src) < headerSize || binary.BigEndian.Uint16(src) != 1 {
		return nil
	}
	storeOff := binary.BigEndian.Uint32(src[4:])
	if storeOff == 0 || int(storeOff) >= len(src) {
		return nil
	}
	store := src[storeOff:]
	subtableCount := varStoreSubtableCount(store)
	if subtableCount == 0 {
		return nil
	}

	// listup_index_maps: advance, lsb/tsb, rsb/bsb and for VVAR vorg.
	numMaps := 3
	if vertical {
		numMaps = 4
	}
	maps := make([]*ot.DeltaSetIndexMap, numMaps)
	for i := range maps {
		off := binary.BigEndian.Uint32(src[8+4*i:])
		if off == 0 || int(off) >= len(src) {
			continue
		}
		m, err := ot.ParseDeltaSetIndexMap(src[off:])
		if err != nil {
			return nil
		}
		maps[i] = m
	}

	glyphs := p.newToOldGIDs()
	outerMap := newIncBimap()
	innerSets := make([]map[uint32]bool, subtableCount)
	innerMaps := make([]*incBimap, subtableCount)
	for i := range innerSets {
		innerSets[i] = make(map[uint32]bool)
		innerMaps[i] = newIncBimap()
	}
	advSet := make(map[uint32]bool)
	plans := make([]indexMapSubsetPlan, numMaps)

	retainAdvMap := false
	plans[0].init(maps[0], outerMap, innerSets, glyphs, false)
	if maps[0] == nil {
		retainAdvMap = p.input.Flags&FlagRetainGIDs != 0
		outerMap.add(0)
		for oldGID := range p.glyphMap {
			innerSets[0][uint32(oldGID)] = true
		}
		for v := range innerSets[0] {
			advSet[v] = true
		}
	}
	for i := 1; i < numMaps; i++ {
		plans[i].init(maps[i], outerMap, innerSets, glyphs, true)
	}
	outerMap.sort()

	if retainAdvMap {
		for _, g := range glyphs {
			innerMaps[0].add(uint32(g.oldGID))
		}
	} else {
		innerMaps[0].addSorted(advSet)
		for v := range advSet {
			delete(innerSets[0], v)
		}
		innerMaps[0].addSorted(innerSets[0])
	}
	for i := 1; i < subtableCount; i++ {
		innerMaps[i].addSorted(innerSets[i])
	}
	for i := range plans {
		plans[i].remap(maps[i], outerMap, innerMaps)
	}

	rows := make([][]uint16, subtableCount)
	for i, m := range innerMaps {
		for _, v := range m.back {
			rows[i] = append(rows[i], uint16(v))
		}
	}
	var varStore []byte
	if p.IsInstanced() {
		// The rows keep their indices (use_no_variation_idx false); the
		// store is optimized only with an advance map, which is then
		// remapped to the new indices.
		var iv itemVariations
		if !iv.instantiate(store, p, maps[0] != nil, false, rows) {
			return nil
		}
		var ok bool
		if varStore, ok = iv.serializeItemVarStore(p.axisTags); !ok {
			return nil
		}
		if maps[0] != nil {
			for i := range plans {
				if !plans[i].remapAfterInstantiation(iv.varIdxMap) {
					return nil
				}
			}
		}
	} else {
		var ok bool
		// avar2 partial instancing: cull unreachable regions.
		if varStore, ok = subsetItemVariationStore(store, rows, p.collectDeadRegions(store)); !ok {
			return nil
		}
	}

	// The serializer packs the objects to the end of the table, the last
	// one packed comes first: the header, the index maps in reverse order,
	// then the variation store. Identical maps are not shared as
	// HarfBuzz' serializer does.
	type mapObj struct {
		slot int
		data []byte
	}
	var objs []mapObj
	for i := range plans {
		var b []byte
		if i == 3 {
			// vorgMap: left out when it has no entries.
			if plans[i].mapCount != 0 {
				b = plans[i].serialize()
			}
		} else if !plans[i].isIdentity() {
			b = plans[i].serialize()
		}
		if b != nil {
			objs = append(objs, mapObj{slot: i, data: b})
		}
	}
	out := make([]byte, headerSize)
	binary.BigEndian.PutUint16(out[0:], 1) // version 1.0
	for k := len(objs) - 1; k >= 0; k-- {
		binary.BigEndian.PutUint32(out[8+4*objs[k].slot:], uint32(len(out)))
		out = append(out, objs[k].data...)
	}
	binary.BigEndian.PutUint32(out[4:], uint32(len(out)))
	out = append(out, varStore...)
	return out
}
