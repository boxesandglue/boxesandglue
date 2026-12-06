package subset

import (
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// subsetGPOS creates the subset GPOS table from the layout plan.
// HarfBuzz equivalent: OT/Layout/GPOS/GPOS.hh:40-44 (GPOS::subset) and
// hb-ot-layout-common.hh:1333-1377 (Lookup::subset).
func (p *Plan) subsetGPOS() ([]byte, error) {
	if p.gpos == nil || p.gposTable == nil || p.gposPlan == nil {
		return nil, nil
	}
	var lookups []layoutLookupOut
	for _, old := range sortedLookupIndices(p.gposPlan.lookups) {
		out := p.newLayoutLookupOut(p.gposTable, old)
		if lookup := p.gpos.GetLookup(old); lookup != nil {
			for _, st := range lookup.Subtables() {
				if !gposSubtableIntersects(st, p.glyphSetGSUB) {
					continue
				}
				o := p.subsetGPOSSubtable(st)
				if o == nil {
					continue
				}
				data, ok := o.pack()
				if !ok {
					return nil, errLayoutOverflow
				}
				out.subtables = append(out.subtables, data)
			}
		}
		lookups = append(lookups, out)
	}
	return p.serializeLayout(p.gposTable, p.gposPlan, lookups)
}

// subsetGPOSSubtable subsets one subtable; nil means it is dropped.
// HarfBuzz equivalent: OT/Layout/GPOS/PosLookupSubTable.hh (dispatch to subset)
func (p *Plan) subsetGPOSSubtable(subtable ot.GPOSSubtable) *otObj {
	switch st := subtable.(type) {
	case *ot.SinglePos:
		return p.subsetSinglePos(st)
	case *ot.PairPos:
		switch st.Format() {
		case 1:
			return p.subsetPairPosFormat1(st)
		case 2:
			return p.subsetPairPosFormat2(st)
		}
	case *ot.CursivePos:
		return p.subsetCursivePos(st)
	case *ot.MarkBasePos:
		return p.subsetMarkBasePos(st)
	case *ot.MarkLigPos:
		return p.subsetMarkLigPos(st)
	case *ot.MarkMarkPos:
		return p.subsetMarkMarkPos(st)
	case *ot.ContextPos:
		return p.subsetContextSubtable(st.ContextSubtable(), false, p.gposPlan.lookups)
	case *ot.ChainContextPos:
		return p.subsetContextSubtable(st.ContextSubtable(), true, p.gposPlan.lookups)
	}
	return nil
}

// glyphValue is a (new glyph, value record) pair of a SinglePos subset.
type glyphValue struct {
	glyph ot.GlyphID
	vr    *ot.ValueRecord
}

// subsetSinglePos subsets a SinglePos subtable of either format.
// HarfBuzz equivalent: OT/Layout/GPOS/SinglePosFormat1.hh:141-182 and
// SinglePosFormat2.hh:148-205 (subset, compute_effective_format)
func (p *Plan) subsetSinglePos(sp *ot.SinglePos) *otObj {
	valueFormat := sp.ValueFormat()
	var it []glyphValue
	newFormat := valueFormat
	switch sp.Format() {
	case 1:
		vr := sp.ValueRecord()
		for _, g := range coverageGlyphs(sp.Coverage()) {
			if p.glyphSetGSUB[g] {
				it = append(it, glyphValue{glyph: p.glyphMap[g], vr: &vr})
			}
		}
		if p.IsInstanced() {
			newFormat = effectiveValueFormat(valueFormat, &vr, false, false, p.instancingVarIdxMap())
		} else if p.input.Flags&FlagNoHinting != 0 {
			newFormat = effectiveValueFormat(valueFormat, &vr, p.stripHintsForValues(), true, nil)
		}
	case 2:
		values := sp.ValueRecords()
		for i, g := range coverageGlyphs(sp.Coverage()) {
			if i >= len(values) {
				break
			}
			if p.glyphSetGSUB[g] {
				it = append(it, glyphValue{glyph: p.glyphMap[g], vr: &values[i]})
			}
		}
		if p.IsInstanced() || p.input.Flags&FlagNoHinting != 0 {
			newFormat = 0
			for _, e := range it {
				if p.IsInstanced() {
					newFormat |= effectiveValueFormat(valueFormat, e.vr, false, false, p.instancingVarIdxMap())
				} else {
					newFormat |= effectiveValueFormat(valueFormat, e.vr, p.stripHintsForValues(), true, nil)
				}
			}
		}
	default:
		return nil
	}
	if len(it) == 0 {
		return nil
	}
	sort.Slice(it, func(i, j int) bool { return it[i].glyph < it[j].glyph })
	return p.serializeSinglePos(valueFormat, newFormat, it)
}

// serializeSinglePos writes format 1 when all values are equal, else
// format 2.
// HarfBuzz equivalent: OT/Layout/GPOS/SinglePos.hh:21-64 (get_format, serialize),
// SinglePosFormat1.hh:110-139 and SinglePosFormat2.hh:118-145 (serialize)
func (p *Plan) serializeSinglePos(valueFormat, newFormat uint16, it []glyphValue) *otObj {
	format := uint16(1)
	for _, e := range it {
		if !sameValues(e.vr, it[0].vr) {
			format = 2
			break
		}
	}
	glyphs := make([]ot.GlyphID, len(it))
	for i, e := range it {
		glyphs[i] = e.glyph
	}
	o := &otObj{}
	o.u16(format)
	o.offset(serializeCoverage(glyphs))
	o.u16(newFormat)
	if format == 1 {
		p.copyValues(o, valueFormat, newFormat, it[0].vr)
		return o
	}
	o.u16(uint16(len(it)))
	for _, e := range it {
		p.copyValues(o, valueFormat, newFormat, e.vr)
	}
	return o
}

// pairPosFormat1EffectiveFormats is compute_effective_value_formats.
// HarfBuzz equivalent: OT/Layout/GPOS/PairPosFormat1.hh:212-245
func (p *Plan) pairPosFormat1EffectiveFormats(pp *ot.PairPos, stripHints, stripEmpty bool, varIdxMap map[uint32]varIdxDelta) (uint16, uint16) {
	vf1, vf2 := pp.ValueFormat1(), pp.ValueFormat2()
	sets := pp.PairSets()
	var f1, f2 uint16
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
			f1 |= effectiveValueFormat(vf1, &rec.Value1, stripHints, stripEmpty, varIdxMap)
			f2 |= effectiveValueFormat(vf2, &rec.Value2, stripHints, stripEmpty, varIdxMap)
		}
		if varIdxMap == nil && f1 == vf1 && f2 == vf2 {
			break
		}
	}
	return f1, f2
}

// subsetPairPosFormat1 subsets a PairPos format 1 subtable.
// HarfBuzz equivalent: OT/Layout/GPOS/PairPosFormat1.hh:150-209 (subset),
// PairSet.hh:166-205 (PairSet::subset), PairValueRecord.hh:66-87
func (p *Plan) subsetPairPosFormat1(pp *ot.PairPos) *otObj {
	vf1, vf2 := pp.ValueFormat1(), pp.ValueFormat2()
	nf1, nf2 := vf1, vf2
	if p.IsInstanced() {
		nf1, nf2 = p.pairPosFormat1EffectiveFormats(pp, false, false, p.instancingVarIdxMap())
	} else if p.input.Flags&FlagNoHinting != 0 {
		nf1, nf2 = p.pairPosFormat1EffectiveFormats(pp, p.stripHintsForValues(), true, nil)
	}

	type entry struct {
		glyph ot.GlyphID
		set   *otObj
	}
	var entries []entry
	sets := pp.PairSets()
	for i, g := range coverageGlyphs(pp.Coverage()) {
		if i >= len(sets) {
			break
		}
		if !p.glyphSetGSUB[g] {
			continue
		}
		set := &otObj{}
		set.u16(0)
		num := 0
		for j := range sets[i] {
			rec := &sets[i][j]
			if !p.glyphSetGSUB[rec.SecondGlyph] {
				continue
			}
			set.u16(uint16(p.glyphMap[rec.SecondGlyph]))
			p.copyValues(set, vf1, nf1, &rec.Value1)
			p.copyValues(set, vf2, nf2, &rec.Value2)
			num++
		}
		if num == 0 {
			continue
		}
		set.setU16(0, uint16(num))
		entries = append(entries, entry{glyph: p.glyphMap[g], set: set})
	}
	if len(entries) == 0 {
		return nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].glyph < entries[j].glyph })
	glyphs := make([]ot.GlyphID, len(entries))
	for i, e := range entries {
		glyphs[i] = e.glyph
	}
	o := &otObj{}
	o.u16(1)
	o.offset(serializeCoverage(glyphs))
	o.u16(nf1)
	o.u16(nf2)
	o.u16(uint16(len(entries)))
	for _, e := range entries {
		o.offset(e.set)
	}
	return o
}

// sortedClasses returns the old classes below count that m keeps, in
// ascending order (hb_range (count) | hb_filter (klass_map)).
func sortedClasses(m classMap, count uint16) []uint16 {
	var out []uint16
	for c := uint16(0); c < count; c++ {
		if _, ok := m[c]; ok {
			out = append(out, c)
		}
	}
	return out
}

// subsetPairPosFormat2 subsets a PairPos format 2 subtable: ClassDef1 is
// restricted to the coverage and both class definitions are renumbered.
// HarfBuzz equivalent: OT/Layout/GPOS/PairPosFormat2.hh:291-376 (subset,
// compute_effective_value_formats)
func (p *Plan) subsetPairPosFormat2(pp *ot.PairPos) *otObj {
	classDef1, klass1Map := p.subsetClassDef(pp.ClassDef1(), true, pp.Coverage())
	classDef2, klass2Map := p.subsetClassDef(pp.ClassDef2(), false, nil)
	class1s := sortedClasses(klass1Map, pp.Class1Count())
	class2s := sortedClasses(klass2Map, pp.Class2Count())
	matrix := pp.ClassMatrix()
	record := func(c1, c2 uint16) *ot.PairClassRecord {
		if int(c1) < len(matrix) && int(c2) < len(matrix[c1]) {
			return &matrix[c1][c2]
		}
		return &ot.PairClassRecord{}
	}

	vf1, vf2 := pp.ValueFormat1(), pp.ValueFormat2()
	nf1, nf2 := vf1, vf2
	if p.IsInstanced() || p.input.Flags&FlagNoHinting != 0 {
		stripHints, stripEmpty, varIdxMap := false, false, p.instancingVarIdxMap()
		if !p.IsInstanced() {
			stripHints, stripEmpty, varIdxMap = p.stripHintsForValues(), true, nil
		}
		nf1, nf2 = 0, 0
		for _, c1 := range class1s {
			for _, c2 := range class2s {
				r := record(c1, c2)
				nf1 |= effectiveValueFormat(vf1, &r.Value1, stripHints, stripEmpty, varIdxMap)
				nf2 |= effectiveValueFormat(vf2, &r.Value2, stripHints, stripEmpty, varIdxMap)
			}
			if varIdxMap == nil && nf1 == vf1 && nf2 == vf2 {
				break
			}
		}
	}

	coverage, ok := p.subsetCoverage(pp.Coverage())
	class1Count, class2Count := len(klass1Map), len(klass2Map)

	o := &otObj{}
	o.u16(2)
	o.offset(coverage)
	o.u16(nf1)
	o.u16(nf2)
	o.offset(classDef1)
	o.offset(classDef2)
	o.u16(uint16(class1Count))
	o.u16(uint16(class2Count))
	for _, c1 := range class1s {
		for _, c2 := range class2s {
			r := record(c1, c2)
			p.copyValues(o, vf1, nf1, &r.Value1)
			p.copyValues(o, vf2, nf2, &r.Value2)
		}
	}
	if class1Count == 0 || class2Count == 0 || !ok {
		return nil
	}
	return o
}

// subsetCursivePos subsets a CursivePos subtable.
// HarfBuzz equivalent: OT/Layout/GPOS/CursivePosFormat1.hh:28-39
// (EntryExitRecord::subset), :288-326 (serialize, subset)
func (p *Plan) subsetCursivePos(cp *ot.CursivePos) *otObj {
	type entry struct {
		glyph ot.GlyphID
		rec   ot.EntryExitRecord
	}
	var it []entry
	records := cp.EntryExitRecords()
	for i, g := range coverageGlyphs(cp.Coverage()) {
		if i >= len(records) {
			break
		}
		if p.glyphSetGSUB[g] {
			it = append(it, entry{glyph: p.glyphMap[g], rec: records[i]})
		}
	}
	if len(it) == 0 {
		return nil
	}
	sort.Slice(it, func(i, j int) bool { return it[i].glyph < it[j].glyph })
	glyphs := make([]ot.GlyphID, len(it))
	o := &otObj{}
	o.u16(1)
	covPos := len(o.data)
	o.u16(0)
	o.u16(uint16(len(it)))
	for i, e := range it {
		glyphs[i] = e.glyph
		o.offset(p.subsetAnchor(e.rec.EntryAnchor))
		o.offset(p.subsetAnchor(e.rec.ExitAnchor))
	}
	o.links = append(o.links, otLink{pos: covPos, child: serializeCoverage(glyphs)})
	return o
}

// markClassClosureAndRemapIndexes numbers the classes of the retained
// marks 0, 1, ... in ascending order.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkArray.hh:137-158
// (Markclass_closure_and_remap_indexes)
func (p *Plan) markClassClosureAndRemapIndexes(cov *ot.Coverage, ma *ot.MarkArray) classMap {
	orig := make(map[uint16]bool)
	for i, g := range coverageGlyphs(cov) {
		if ma == nil || i >= len(ma.Records) {
			break
		}
		if p.glyphSetGSUB[g] {
			orig[ma.Records[i].Class] = true
		}
	}
	classes := make([]int, 0, len(orig))
	for k := range orig {
		classes = append(classes, int(k))
	}
	sort.Ints(classes)
	m := make(classMap, len(classes))
	for i, k := range classes {
		m[uint16(k)] = uint16(i)
	}
	return m
}

// subsetMarkCoverageAndArray writes the mark coverage and MarkArray of a
// mark attachment subtable. ok is false when the MarkArray subset fails
// (no mark anchor is left).
// HarfBuzz equivalent: OT/Layout/GPOS/MarkArray.hh:88-118 (MarkArray::subset),
// MarkRecord.hh:30-39 (MarkRecord::subset)
func (p *Plan) subsetMarkCoverageAndArray(cov *ot.Coverage, ma *ot.MarkArray, klassMap classMap) (coverage, markArray *otObj, ok bool) {
	type entry struct {
		glyph ot.GlyphID
		rec   ot.MarkRecord
	}
	var it []entry
	for i, g := range coverageGlyphs(cov) {
		if ma == nil || i >= len(ma.Records) {
			break
		}
		if p.glyphSetGSUB[g] {
			it = append(it, entry{glyph: p.glyphMap[g], rec: ma.Records[i]})
		}
	}
	sort.Slice(it, func(i, j int) bool { return it[i].glyph < it[j].glyph })
	glyphs := make([]ot.GlyphID, len(it))
	markArray = &otObj{}
	markArray.u16(uint16(len(it)))
	for i, e := range it {
		glyphs[i] = e.glyph
		markArray.u16(klassMap[e.rec.Class])
		anchor := p.subsetAnchor(e.rec.Anchor)
		ok = ok || anchor != nil
		markArray.offset(anchor)
	}
	return serializeCoverage(glyphs), markArray, ok
}

// anchorRow is one row of an AnchorMatrix.
type anchorRow = []*ot.Anchor

// subsetAnchorMatrix writes the rows of an AnchorMatrix with the anchors
// of the kept classes.
// HarfBuzz equivalent: OT/Layout/GPOS/AnchorMatrix.hh:52-73 (AnchorMatrix::subset)
func (p *Plan) subsetAnchorMatrix(rows []anchorRow, classes []uint16) *otObj {
	o := &otObj{}
	o.u16(uint16(len(rows)))
	for _, row := range rows {
		for _, c := range classes {
			var a *ot.Anchor
			if int(c) < len(row) {
				a = row[c]
			}
			o.offset(p.subsetAnchor(a))
		}
	}
	return o
}

// rowNonEmpty reports whether a row has an anchor for a kept class.
func rowNonEmpty(row anchorRow, classes []uint16) bool {
	for _, c := range classes {
		if int(c) < len(row) && row[c] != nil {
			return true
		}
	}
	return false
}

// subsetMarkBaseLike subsets MarkBasePos and MarkMarkPos, which share
// their layout: mark coverage, base (mark2) coverage, class count, mark
// array, base (mark2) array.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkBasePosFormat1.hh:180-245 and
// MarkMarkPosFormat1.hh:169-235 (subset)
func (p *Plan) subsetMarkBaseLike(markCov *ot.Coverage, ma *ot.MarkArray, baseCov *ot.Coverage, ba *ot.BaseArray, classCount uint16) *otObj {
	klassMap := p.markClassClosureAndRemapIndexes(markCov, ma)
	if len(klassMap) == 0 {
		return nil
	}
	markCoverage, markArray, ok := p.subsetMarkCoverageAndArray(markCov, ma, klassMap)
	if !ok {
		return nil
	}
	classes := sortedClasses(klassMap, classCount)

	type entry struct {
		glyph ot.GlyphID
		row   anchorRow
	}
	var bases []entry
	for i, g := range coverageGlyphs(baseCov) {
		if ba == nil || i >= ba.Rows {
			break
		}
		if !p.glyphSetGSUB[g] || !rowNonEmpty(ba.Anchors[i], classes) {
			continue
		}
		bases = append(bases, entry{glyph: p.glyphMap[g], row: ba.Anchors[i]})
	}
	if len(bases) == 0 {
		return nil
	}
	sort.Slice(bases, func(i, j int) bool { return bases[i].glyph < bases[j].glyph })
	glyphs := make([]ot.GlyphID, len(bases))
	rows := make([]anchorRow, len(bases))
	for i, b := range bases {
		glyphs[i] = b.glyph
		rows[i] = b.row
	}
	// MarkMarkPosFormat1::subset passes mark2_iter.len () as the row
	// count, which also counts the skipped empty rows and leaves the
	// matrix short. The row count here is the number of written rows, as
	// in MarkBasePosFormat1::subset.

	o := &otObj{}
	o.u16(1)
	o.offset(markCoverage)
	o.offset(serializeCoverage(glyphs))
	o.u16(uint16(len(klassMap)))
	o.offset(markArray)
	o.offset(p.subsetAnchorMatrix(rows, classes))
	return o
}

// subsetMarkBasePos subsets a MarkBasePos subtable.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkBasePosFormat1.hh:180-245 (subset)
func (p *Plan) subsetMarkBasePos(mb *ot.MarkBasePos) *otObj {
	return p.subsetMarkBaseLike(mb.MarkCoverage(), mb.MarkArray(), mb.BaseCoverage(), mb.BaseArray(), mb.ClassCount())
}

// subsetMarkMarkPos subsets a MarkMarkPos subtable.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkMarkPosFormat1.hh:169-235 (subset)
func (p *Plan) subsetMarkMarkPos(mm *ot.MarkMarkPos) *otObj {
	return p.subsetMarkBaseLike(mm.Mark1Coverage(), mm.Mark1Array(), mm.Mark2Coverage(), mm.Mark2Array(), mm.ClassCount())
}

// subsetMarkLigPos subsets a MarkLigPos subtable.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkLigPosFormat1.hh:159-198 (subset),
// LigatureArray.hh:20-56 (LigatureArray::subset)
func (p *Plan) subsetMarkLigPos(ml *ot.MarkLigPos) *otObj {
	klassMap := p.markClassClosureAndRemapIndexes(ml.MarkCoverage(), ml.MarkArray())
	if len(klassMap) == 0 {
		return nil
	}
	markCoverage, markArray, ok := p.subsetMarkCoverageAndArray(ml.MarkCoverage(), ml.MarkArray(), klassMap)
	if !ok {
		return nil
	}
	classes := sortedClasses(klassMap, ml.ClassCount())

	type entry struct {
		glyph  ot.GlyphID
		attach *ot.LigatureAttach
	}
	var ligs []entry
	la := ml.LigatureArray()
	for i, g := range coverageGlyphs(ml.LigatureCoverage()) {
		if la == nil || i >= len(la.Attachments) {
			break
		}
		if _, ok := p.glyphMapGSUB[g]; !ok {
			continue
		}
		attach := la.Attachments[i]
		if attach == nil {
			continue
		}
		nonEmpty := false
		for _, row := range attach.Anchors {
			if rowNonEmpty(row, classes) {
				nonEmpty = true
				break
			}
		}
		if !nonEmpty {
			continue
		}
		ligs = append(ligs, entry{glyph: p.glyphMapGSUB[g], attach: attach})
	}
	if len(ligs) == 0 {
		return nil
	}
	sort.Slice(ligs, func(i, j int) bool { return ligs[i].glyph < ligs[j].glyph })
	glyphs := make([]ot.GlyphID, len(ligs))
	ligArray := &otObj{}
	ligArray.u16(uint16(len(ligs)))
	for i, l := range ligs {
		glyphs[i] = l.glyph
		ligArray.offset(p.subsetAnchorMatrix(l.attach.Anchors, classes))
	}

	o := &otObj{}
	o.u16(1)
	o.offset(markCoverage)
	o.offset(serializeCoverage(glyphs))
	o.u16(uint16(len(klassMap)))
	o.offset(markArray)
	o.offset(ligArray)
	return o
}
