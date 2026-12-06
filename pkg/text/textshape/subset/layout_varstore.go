package subset

// Variation indices of the layout tables and the subset of the GDEF
// ItemVariationStore.
//
// The plan collects the VariationIndex tables that GDEF (ligature carets)
// and the retained GPOS lookups still reach, numbers them densely per
// VarData and keeps only those rows in the GDEF ItemVariationStore. When
// instancing, every index maps to "no variations" and the delta at the
// pinned location is added to the default value instead.

import (
	"encoding/binary"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// collectLayoutVariationIndices fills layoutVariationIdxDeltaMap and
// gdefVarStoreInnerMaps.
// HarfBuzz equivalent: hb-subset-plan-layout.cc:384-417 (collect_layout_variation_indices)
func (p *Plan) collectLayoutVariationIndices() {
	if p.gdef == nil || p.gdef.VarStore() == nil {
		return
	}
	varIdxSet := make(map[uint32]bool)
	p.collectGDEFVariationIndices(varIdxSet)
	if p.gpos != nil && p.gposPlan != nil {
		p.collectGPOSVariationIndices(varIdxSet)
	}

	vs := p.gdef.VarStore()
	// HarfBuzz equivalent: hb-subset-plan-layout.cc:561-565
	p.layoutVariationIdxDeltaMap = remapVariationIndices(vs, varIdxSet, p.normalizedCoords, !p.pinnedAtDefault, p.allAxesPinned)
	p.gdefVarStoreInnerMaps = generateVarStoreInnerMaps(vs, varIdxSet)
	p.layoutVariationIdxDeltaMapPlan = p.layoutVariationIdxDeltaMap
}

// collectDeviceVariationIndex adds the index of a VariationIndex table.
// HarfBuzz equivalent: hb-ot-layout-common.hh:5004-5005 (VariationDevice::collect_variation_index),
// :5125-5140 (Device::collect_variation_indices)
func collectDeviceVariationIndex(d *ot.Device, set map[uint32]bool) {
	if d != nil && d.IsVariationDevice() {
		set[d.VarIdx] = true
	}
}

// collectGDEFVariationIndices collects the CaretValue format 3 devices of
// the retained ligatures.
// HarfBuzz equivalent: OT/Layout/GDEF/GDEF.hh:1039-1040 (GDEF::collect_variation_indices),
// :412-420 (LigCaretList), :349-353 (LigGlyph), :276-287 (CaretValue), :228-229 (CaretValueFormat3)
func (p *Plan) collectGDEFVariationIndices(set map[uint32]bool) {
	cov, ligGlyphs := p.gdef.LigCaretList()
	for i, g := range coverageGlyphs(cov) {
		if i >= len(ligGlyphs) {
			break
		}
		if !p.glyphSetGSUB[g] {
			continue
		}
		for j := range ligGlyphs[i] {
			cv := &ligGlyphs[i][j]
			if !cv.IsNull() && cv.Format() == 3 {
				collectDeviceVariationIndex(cv.Device(), set)
			}
		}
	}
}

// collectGPOSVariationIndices collects the devices of the retained GPOS
// lookups. Context lookups have no devices of their own.
// HarfBuzz equivalent: OT/Layout/GPOS/GPOS.hh (GPOS::collect_variation_indices),
// hb-ot-layout-gsubgpos.hh (empty collect_variation_indices of the context formats)
func (p *Plan) collectGPOSVariationIndices(set map[uint32]bool) {
	for _, old := range sortedLookupIndices(p.gposPlan.lookups) {
		lookup := p.gpos.GetLookup(old)
		if lookup == nil {
			continue
		}
		for _, st := range lookup.Subtables() {
			switch st := st.(type) {
			case *ot.SinglePos:
				p.collectSinglePosVariationIndices(st, set)
			case *ot.PairPos:
				switch st.Format() {
				case 1:
					p.collectPairPosFormat1VariationIndices(st, set)
				case 2:
					p.collectPairPosFormat2VariationIndices(st, set)
				}
			case *ot.CursivePos:
				records := st.EntryExitRecords()
				for i, g := range coverageGlyphs(st.Coverage()) {
					if i >= len(records) {
						break
					}
					if p.glyphSetGSUB[g] {
						collectAnchorVariationIndices(records[i].EntryAnchor, set)
						collectAnchorVariationIndices(records[i].ExitAnchor, set)
					}
				}
			case *ot.MarkBasePos:
				p.collectMarkBaseLikeVariationIndices(st.MarkCoverage(), st.MarkArray(), st.BaseCoverage(), st.BaseArray(), st.ClassCount(), set)
			case *ot.MarkMarkPos:
				p.collectMarkBaseLikeVariationIndices(st.Mark1Coverage(), st.Mark1Array(), st.Mark2Coverage(), st.Mark2Array(), st.ClassCount(), set)
			case *ot.MarkLigPos:
				p.collectMarkLigPosVariationIndices(st, set)
			}
		}
	}
}

// collectValueVariationIndices collects the devices of a value record.
// HarfBuzz equivalent: OT/Layout/GPOS/ValueFormat.hh (ValueFormat::collect_variation_indices)
func collectValueVariationIndices(format uint16, vr *ot.ValueRecord, set map[uint32]bool) {
	for _, flag := range []uint16{ot.ValueFormatXPlaDevice, ot.ValueFormatYPlaDevice, ot.ValueFormatXAdvDevice, ot.ValueFormatYAdvDevice} {
		if format&flag != 0 {
			collectDeviceVariationIndex(deviceOf(vr, flag), set)
		}
	}
}

// valueFormatHasDevice is ValueFormat::has_device.
func valueFormatHasDevice(format uint16) bool { return format&0x00F0 != 0 }

// collectAnchorVariationIndices collects the devices of a format 3 anchor.
// HarfBuzz equivalent: OT/Layout/GPOS/Anchor.hh (Anchor::collect_variation_indices),
// AnchorFormat3.hh (collect_variation_indices)
func collectAnchorVariationIndices(a *ot.Anchor, set map[uint32]bool) {
	if a == nil || a.Format != 3 {
		return
	}
	collectDeviceVariationIndex(a.XDevice, set)
	collectDeviceVariationIndex(a.YDevice, set)
}

// collectSinglePosVariationIndices handles both SinglePos formats.
// HarfBuzz equivalent: OT/Layout/GPOS/SinglePosFormat1.hh and
// SinglePosFormat2.hh (collect_variation_indices)
func (p *Plan) collectSinglePosVariationIndices(sp *ot.SinglePos, set map[uint32]bool) {
	format := sp.ValueFormat()
	if !valueFormatHasDevice(format) {
		return
	}
	switch sp.Format() {
	case 1:
		for _, g := range coverageGlyphs(sp.Coverage()) {
			if p.glyphSetGSUB[g] {
				vr := sp.ValueRecord()
				collectValueVariationIndices(format, &vr, set)
				return
			}
		}
	case 2:
		values := sp.ValueRecords()
		for i, g := range coverageGlyphs(sp.Coverage()) {
			if i >= len(values) {
				break
			}
			if p.glyphSetGSUB[g] {
				collectValueVariationIndices(format, &values[i], set)
			}
		}
	}
}

// collectPairPosFormat1VariationIndices collects the pairs whose first
// and second glyph are retained.
// HarfBuzz equivalent: OT/Layout/GPOS/PairPosFormat1.hh (collect_variation_indices),
// PairSet.hh and PairValueRecord.hh (collect_variation_indices)
func (p *Plan) collectPairPosFormat1VariationIndices(pp *ot.PairPos, set map[uint32]bool) {
	vf1, vf2 := pp.ValueFormat1(), pp.ValueFormat2()
	if !valueFormatHasDevice(vf1) && !valueFormatHasDevice(vf2) {
		return
	}
	sets := pp.PairSets()
	for i, g := range coverageGlyphs(pp.Coverage()) {
		if i >= len(sets) {
			break
		}
		if !p.glyphSetGSUB[g] {
			continue
		}
		for j := range sets[i] {
			rec := &sets[i][j]
			if !p.glyphSetGSUB[rec.SecondGlyph] {
				continue
			}
			if valueFormatHasDevice(vf1) {
				collectValueVariationIndices(vf1, &rec.Value1, set)
			}
			if valueFormatHasDevice(vf2) {
				collectValueVariationIndices(vf2, &rec.Value2, set)
			}
		}
	}
}

// collectPairPosFormat2VariationIndices collects the class pairs of the
// retained glyphs; class 0 of ClassDef2 is always included.
// HarfBuzz equivalent: OT/Layout/GPOS/PairPosFormat2.hh (collect_variation_indices)
func (p *Plan) collectPairPosFormat2VariationIndices(pp *ot.PairPos, set map[uint32]bool) {
	if !coverageIntersects(pp.Coverage(), p.glyphSetGSUB) {
		return
	}
	vf1, vf2 := pp.ValueFormat1(), pp.ValueFormat2()
	if !valueFormatHasDevice(vf1) && !valueFormatHasDevice(vf2) {
		return
	}
	class1Set := make(map[uint16]bool)
	class2Set := map[uint16]bool{0: true}
	for _, g := range sortedGlyphs(p.glyphSetGSUB) {
		if coverageHas(pp.Coverage(), g) {
			class1Set[classOf(pp.ClassDef1(), g)] = true
		}
		if k := classOf(pp.ClassDef2(), g); k != 0 {
			class2Set[k] = true
		}
	}
	if len(class1Set) == 0 || len(class2Set) == 1 {
		return
	}
	matrix := pp.ClassMatrix()
	for c1 := range class1Set {
		for c2 := range class2Set {
			if int(c1) >= len(matrix) || int(c2) >= len(matrix[c1]) {
				continue
			}
			r := &matrix[c1][c2]
			if valueFormatHasDevice(vf1) {
				collectValueVariationIndices(vf1, &r.Value1, set)
			}
			if valueFormatHasDevice(vf2) {
				collectValueVariationIndices(vf2, &r.Value2, set)
			}
		}
	}
}

// classOf returns the class of g, 0 for a nil ClassDef.
func classOf(cd *ot.ClassDef, g ot.GlyphID) uint16 {
	if cd == nil {
		return 0
	}
	return uint16(cd.GetClass(g))
}

// collectMarkRecordsVariationIndices collects the anchors of the retained
// marks.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkRecord.hh (collect_variation_indices)
func (p *Plan) collectMarkRecordsVariationIndices(cov *ot.Coverage, ma *ot.MarkArray, set map[uint32]bool) {
	for i, g := range coverageGlyphs(cov) {
		if ma == nil || i >= len(ma.Records) {
			break
		}
		if p.glyphSetGSUB[g] {
			collectAnchorVariationIndices(ma.Records[i].Anchor, set)
		}
	}
}

// collectAnchorRowsVariationIndices collects the anchors of the kept
// classes in the given rows.
// HarfBuzz equivalent: OT/Layout/GPOS/AnchorMatrix.hh (collect_variation_indices)
func collectAnchorRowsVariationIndices(rows []anchorRow, klassMap classMap, classCount uint16, set map[uint32]bool) {
	classes := sortedClasses(klassMap, classCount)
	for _, row := range rows {
		for _, c := range classes {
			if int(c) < len(row) {
				collectAnchorVariationIndices(row[c], set)
			}
		}
	}
}

// collectMarkBaseLikeVariationIndices handles MarkBasePos and MarkMarkPos.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkBasePosFormat1.hh and
// MarkMarkPosFormat1.hh (collect_variation_indices)
func (p *Plan) collectMarkBaseLikeVariationIndices(markCov *ot.Coverage, ma *ot.MarkArray, baseCov *ot.Coverage, ba *ot.BaseArray, classCount uint16, set map[uint32]bool) {
	p.collectMarkRecordsVariationIndices(markCov, ma, set)
	klassMap := p.markClassClosureAndRemapIndexes(markCov, ma)
	var rows []anchorRow
	for i, g := range coverageGlyphs(baseCov) {
		if ba == nil || i >= ba.Rows {
			break
		}
		if p.glyphSetGSUB[g] && i < len(ba.Anchors) {
			rows = append(rows, ba.Anchors[i])
		}
	}
	collectAnchorRowsVariationIndices(rows, klassMap, classCount, set)
}

// collectMarkLigPosVariationIndices handles MarkLigPos.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkLigPosFormat1.hh (collect_variation_indices)
func (p *Plan) collectMarkLigPosVariationIndices(ml *ot.MarkLigPos, set map[uint32]bool) {
	p.collectMarkRecordsVariationIndices(ml.MarkCoverage(), ml.MarkArray(), set)
	klassMap := p.markClassClosureAndRemapIndexes(ml.MarkCoverage(), ml.MarkArray())
	la := ml.LigatureArray()
	for i, g := range coverageGlyphs(ml.LigatureCoverage()) {
		if la == nil || i >= len(la.Attachments) {
			break
		}
		if !p.glyphSetGSUB[g] || la.Attachments[i] == nil {
			continue
		}
		collectAnchorRowsVariationIndices(la.Attachments[i].Anchors, klassMap, ml.ClassCount(), set)
	}
}

// sortedVarIdx returns the indices of set in ascending order.
func sortedVarIdx(set map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(set))
	for v := range set {
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// remapVariationIndices numbers the collected indices densely: the
// VarData that are still referenced get consecutive outer indices and
// their rows consecutive inner indices. With noVariations every index
// maps to noVariationsIndex; with calculateDelta the delta at the
// instance location is stored next to it.
// HarfBuzz equivalent: hb-subset-plan-var.cc:418-466 (remap_variation_indices)
func remapVariationIndices(vs *ot.ItemVariationStore, varIdxSet map[uint32]bool, coords []int, calculateDelta, noVariations bool) map[uint32]varIdxDelta {
	m := make(map[uint32]varIdxDelta)
	if vs == nil || len(varIdxSet) == 0 {
		return m
	}
	subtableCount := varStoreSubtableCount(vs.Data())
	indices := sortedVarIdx(varIdxSet)
	newMajor, newMinor := uint32(0), uint32(0)
	lastMajor := uint32(0xFFFFFFFF)
	for _, idx := range indices {
		delta := 0
		if calculateDelta {
			// roundf of the float delta, HarfBuzz' roundf being
			// floorf (x + .5f).
			delta = int(roundf32(float32(vs.GetDelta(idx, coords))))
		}
		if noVariations {
			m[idx] = varIdxDelta{varIdx: noVariationsIndex, delta: delta}
			continue
		}
		major := idx >> 16
		if int(major) >= subtableCount {
			break
		}
		// Rows the store does not have keep their runtime meaning (no
		// delta) instead of taking a new row, like in
		// generateVarStoreInnerMaps.
		if !varStoreHasDeltaSet(vs.Data(), idx) {
			m[idx] = varIdxDelta{varIdx: noVariationsIndex, delta: delta}
			continue
		}
		if lastMajor != 0xFFFFFFFF && major != lastMajor {
			newMinor = 0
			newMajor++
		}
		m[idx] = varIdxDelta{varIdx: newMajor<<16 + newMinor, delta: delta}
		newMinor++
		lastMajor = major
	}
	return m
}

// generateVarStoreInnerMaps lists the retained inner indices per VarData:
// those of rows the store has (the runtime treats the others as no
// delta).
// HarfBuzz equivalent: hb-subset-plan-var.cc:39-58 (generate_varstore_inner_maps)
func generateVarStoreInnerMaps(vs *ot.ItemVariationStore, varIdxSet map[uint32]bool) [][]uint16 {
	subtableCount := varStoreSubtableCount(vs.Data())
	if len(varIdxSet) == 0 || subtableCount == 0 {
		return nil
	}
	maps := make([][]uint16, subtableCount)
	for _, idx := range sortedVarIdx(varIdxSet) {
		if !varStoreHasDeltaSet(vs.Data(), idx) {
			continue
		}
		major, minor := int(idx>>16), uint16(idx)
		maps[major] = append(maps[major], minor)
	}
	return maps
}

// varStoreHasDeltaSet reports whether the store has the row idx.
// HarfBuzz equivalent: ItemVariationStore::has_delta_set in
// hb-ot-layout-common.hh:3679-3689
func varStoreHasDeltaSet(store []byte, idx uint32) bool {
	outer, inner := int(idx>>16), int(idx&0xFFFF)
	if outer >= varStoreSubtableCount(store) || len(store) < 8+4*(outer+1) {
		return false
	}
	off := int(binary.BigEndian.Uint32(store[8+4*outer:]))
	if off == 0 || off+2 > len(store) {
		return false // Null VarData has no items
	}
	return inner < int(binary.BigEndian.Uint16(store[off:]))
}

// varStoreSubtableCount returns the VarData count of an ItemVariationStore.
// HarfBuzz equivalent: hb-ot-layout-common.hh (ItemVariationStore::get_sub_table_count)
func varStoreSubtableCount(data []byte) int {
	if len(data) < 8 {
		return 0
	}
	return int(binary.BigEndian.Uint16(data[6:]))
}

// varData is a VarData table read from the source store.
type varData struct {
	itemCount     int
	wordSizeCount uint16
	regionIndices []uint16
	deltas        []byte
}

// parseVarData reads the VarData at offset; nil when it is truncated,
// which HarfBuzz treats like a null offset (Null VarData has no items).
// HarfBuzz equivalent: hb-ot-layout-common.hh:2898-2930, 3260-3290 (VarData layout, sanitize)
func parseVarData(data []byte, offset int) *varData {
	if offset <= 0 || offset+6 > len(data) {
		return nil
	}
	v := &varData{
		itemCount:     int(binary.BigEndian.Uint16(data[offset:])),
		wordSizeCount: binary.BigEndian.Uint16(data[offset+2:]),
	}
	n := int(binary.BigEndian.Uint16(data[offset+4:]))
	pos := offset + 6
	if pos+2*n > len(data) {
		return nil
	}
	v.regionIndices = make([]uint16, n)
	for i := range v.regionIndices {
		v.regionIndices[i] = binary.BigEndian.Uint16(data[pos+2*i:])
	}
	pos += 2 * n
	size := v.itemCount * v.rowSize()
	if pos+size > len(data) {
		return nil
	}
	v.deltas = data[pos : pos+size]
	return v
}

func (v *varData) longWords() bool { return v.wordSizeCount&0x8000 != 0 }
func (v *varData) wordCount() int  { return int(v.wordSizeCount & 0x7FFF) }

// rowSize is VarData::get_row_size.
func (v *varData) rowSize() int {
	n := v.wordCount() + len(v.regionIndices)
	if v.longWords() {
		return 2 * n
	}
	return n
}

// itemDelta is VarData::get_item_delta_fast.
func (v *varData) itemDelta(item, region int) int32 {
	if item >= v.itemCount || region >= len(v.regionIndices) {
		return 0
	}
	row := v.deltas[item*v.rowSize():]
	wc := v.wordCount()
	if v.longWords() {
		if region < wc {
			return int32(binary.BigEndian.Uint32(row[4*region:]))
		}
		return int32(int16(binary.BigEndian.Uint16(row[4*wc+2*(region-wc):])))
	}
	if region < wc {
		return int32(int16(binary.BigEndian.Uint16(row[2*region:])))
	}
	return int32(int8(row[2*wc+(region-wc)]))
}

// collectRegionRefs adds the regions with a non-zero delta in a kept row.
// HarfBuzz equivalent: hb-ot-layout-common.hh:3172-3187 (VarData::collect_region_refs)
func (v *varData) collectRegionRefs(regions map[uint16]bool, inner []uint16) {
	for r, region := range v.regionIndices {
		if regions[region] {
			continue
		}
		for _, old := range inner {
			if v.itemDelta(int(old), r) != 0 {
				regions[region] = true
				break
			}
		}
	}
}

// serialize writes the kept rows of v with the columns that still have a
// non-zero delta, choosing the narrowest word sizes (signed 16-bit bounds
// since HarfBuzz main 6aa5c301d). The columns of culled regions are
// dropped.
// HarfBuzz equivalent: hb-ot-layout-common.hh:3309-3406 (VarData::serialize
// from a source VarData), set_item_delta_fast
func (v *varData) serialize(inner []uint16, regionMap map[uint16]int, culled map[uint16]bool) []byte {
	const (
		kZero = iota
		kNonWord
		kWord
	)
	riCount := len(v.regionIndices)
	deltaSz := make([]int, riCount)
	riMap := make([]int, riCount)
	newWordCount := 0
	srcWordCount := v.wordCount()
	srcLongWords := v.longWords()

	hasLong := false
	if srcLongWords {
		for r := 0; r < srcWordCount; r++ {
			for _, old := range inner {
				d := v.itemDelta(int(old), r)
				if d < -32768 || 32767 < d {
					hasLong = true
					break
				}
			}
		}
	}

	minThreshold, maxThreshold := int32(-128), int32(127)
	if hasLong {
		minThreshold, maxThreshold = -32768, 32767
	}
	for r := 0; r < riCount; r++ {
		shortCircuit := srcLongWords == hasLong && srcWordCount <= r
		deltaSz[r] = kZero
		if culled[v.regionIndices[r]] {
			continue // unreachable region: drop its column
		}
		for _, old := range inner {
			d := v.itemDelta(int(old), r)
			if d < minThreshold || maxThreshold < d {
				deltaSz[r] = kWord
				newWordCount++
				break
			} else if d != 0 {
				deltaSz[r] = kNonWord
				if shortCircuit {
					break
				}
			}
		}
	}

	wordIndex, nonWordIndex, newRICount := 0, newWordCount, 0
	for r := 0; r < riCount; r++ {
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
		newRICount++
	}

	wordSizeCount := uint16(newWordCount)
	if hasLong {
		wordSizeCount |= 0x8000
	}
	out := binary.BigEndian.AppendUint16(nil, uint16(len(inner)))
	out = binary.BigEndian.AppendUint16(out, wordSizeCount)
	out = binary.BigEndian.AppendUint16(out, uint16(newRICount))
	for r := 0; r < newRICount; r++ {
		newRegion, ok := regionMap[v.regionIndices[riMap[r]]]
		if !ok {
			newRegion = 0xFFFF // HB_MAP_VALUE_INVALID truncated to HBUINT16
		}
		out = binary.BigEndian.AppendUint16(out, uint16(newRegion))
	}
	for _, old := range inner {
		for r := 0; r < newRICount; r++ {
			d := v.itemDelta(int(old), riMap[r])
			switch {
			case hasLong && r < newWordCount:
				out = binary.BigEndian.AppendUint32(out, uint32(d))
			case hasLong || r < newWordCount:
				out = binary.BigEndian.AppendUint16(out, uint16(int16(d)))
			default:
				out = append(out, byte(int8(d)))
			}
		}
	}
	return out
}

// subsetItemVariationStore keeps the rows listed in innerMaps and the
// regions they use, without the culled regions (nil: none). ok is false
// when no VarData is left.
// HarfBuzz equivalent: hb-ot-layout-common.hh:3754-3812 (ItemVariationStore::serialize
// from a source store), :3865-3888 (ItemVariationStore::subset),
// VarRegionList::serialize with a region map
func subsetItemVariationStore(data []byte, innerMaps [][]uint16, culled map[uint16]bool) (out []byte, ok bool) {
	if len(data) < 8 {
		return nil, false
	}
	regionsOff := int(binary.BigEndian.Uint32(data[2:]))
	dataSetCount := int(binary.BigEndian.Uint16(data[6:]))
	if len(data) < 8+4*dataSetCount {
		return nil, false
	}

	// Source VarRegionList; a broken one has no regions.
	axisCount, srcRegionCount := 0, 0
	var axes []byte
	if regionsOff != 0 && regionsOff+4 <= len(data) {
		axisCount = int(binary.BigEndian.Uint16(data[regionsOff:]))
		srcRegionCount = int(binary.BigEndian.Uint16(data[regionsOff+2:]))
		end := regionsOff + 4 + 6*axisCount*srcRegionCount
		if end <= len(data) {
			axes = data[regionsOff+4 : end]
		} else {
			axisCount, srcRegionCount = 0, 0
		}
	}

	sets := make([]*varData, len(innerMaps))
	regionSet := make(map[uint16]bool)
	for i, inner := range innerMaps {
		if i >= dataSetCount {
			break
		}
		sets[i] = parseVarData(data, int(binary.BigEndian.Uint32(data[8+4*i:])))
		if sets[i] != nil {
			sets[i].collectRegionRefs(regionSet, inner)
		}
	}
	var regions []int
	for r := range regionSet {
		if int(r) < srcRegionCount && !culled[r] {
			regions = append(regions, int(r))
		}
	}
	sort.Ints(regions)
	regionMap := make(map[uint16]int, len(regions))
	for i, r := range regions {
		regionMap[uint16(r)] = i
	}

	var varDatas [][]byte
	for i, inner := range innerMaps {
		if len(inner) == 0 {
			continue
		}
		v := sets[i]
		if v == nil {
			v = &varData{}
		}
		varDatas = append(varDatas, v.serialize(inner, regionMap, culled))
	}
	if len(varDatas) == 0 {
		return nil, false
	}

	regionList := binary.BigEndian.AppendUint16(nil, uint16(axisCount))
	regionList = binary.BigEndian.AppendUint16(regionList, uint16(len(regions)))
	for _, r := range regions {
		regionList = append(regionList, axes[6*axisCount*r:6*axisCount*(r+1)]...)
	}

	headerSize := 8 + 4*len(varDatas)
	out = make([]byte, headerSize)
	binary.BigEndian.PutUint16(out[0:], 1)
	binary.BigEndian.PutUint32(out[2:], uint32(len(out)))
	out = append(out, regionList...)
	binary.BigEndian.PutUint16(out[6:], uint16(len(varDatas)))
	for i, vd := range varDatas {
		binary.BigEndian.PutUint32(out[8+4*i:], uint32(len(out)))
		out = append(out, vd...)
	}
	return out, true
}

// collectDeadRegions returns the regions of a store that a partial avar2
// instance can never reach, nil without avar2 reachable ranges.
// HarfBuzz equivalent: ItemVariationStore::collect_dead_regions in
// hb-ot-layout-common.hh:3841-3863
func (p *Plan) collectDeadRegions(store []byte) map[uint16]bool {
	if !p.hasAvar2 || len(p.avar2ReachableRanges) == 0 {
		return nil
	}
	regions, ok := regionsOfStore(store, p.axesOldIndexTagMap)
	if !ok {
		return nil
	}
	var dead map[uint16]bool
	for i, region := range regions {
		if avar2RegionIsDead(region, p.avar2ReachableRanges) {
			if dead == nil {
				dead = make(map[uint16]bool)
			}
			dead[uint16(i)] = true
		}
	}
	return dead
}
