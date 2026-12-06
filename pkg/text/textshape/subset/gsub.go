package subset

import (
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// subsetGSUB creates the subset GSUB table from the layout plan.
// HarfBuzz equivalent: OT/Layout/GSUB/GSUB.hh:28-32 (GSUB::subset) and
// hb-ot-layout-common.hh:1333-1377 (Lookup::subset): every planned lookup
// is kept, even when no subtable is left.
func (p *Plan) subsetGSUB() ([]byte, error) {
	if p.gsub == nil || p.gsubTable == nil || p.gsubPlan == nil {
		return nil, nil
	}
	var lookups []layoutLookupOut
	for _, old := range sortedLookupIndices(p.gsubPlan.lookups) {
		out := p.newLayoutLookupOut(p.gsubTable, old)
		if lookup := p.gsub.GetLookup(old); lookup != nil {
			for _, st := range lookup.Subtables() {
				if !gsubSubtableIntersects(st, p.glyphSetGSUB) {
					continue
				}
				o := p.subsetGSUBSubtable(st)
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
	return p.serializeLayout(p.gsubTable, p.gsubPlan, lookups)
}

// subsetGSUBSubtable subsets one subtable; nil means it is dropped.
// HarfBuzz equivalent: OT/Layout/GSUB/SubstLookupSubTable.hh (dispatch to subset)
func (p *Plan) subsetGSUBSubtable(subtable ot.GSUBSubtable) *otObj {
	switch st := subtable.(type) {
	case *ot.SingleSubst:
		return p.subsetSingleSubst(st)
	case *ot.MultipleSubst:
		return p.subsetMultipleSubst(st)
	case *ot.AlternateSubst:
		return p.subsetAlternateSubst(st)
	case *ot.LigatureSubst:
		return p.subsetLigatureSubst(st)
	case *ot.ReverseChainSingleSubst:
		return p.subsetReverseChainSingleSubst(st)
	case *ot.ContextSubst:
		return p.subsetContextSubtable(st.ContextSubtable(), false, p.gsubPlan.lookups)
	case *ot.ChainContextSubst:
		return p.subsetContextSubtable(st.ContextSubtable(), true, p.gsubPlan.lookups)
	}
	return nil
}

// glyphPair is a (new input glyph, new output glyph) pair.
type glyphPair struct {
	in, out ot.GlyphID
}

// subsetSingleSubst subsets a SingleSubst subtable of either format.
// HarfBuzz equivalent: OT/Layout/GSUB/SingleSubstFormat1.hh:201-226 and
// SingleSubstFormat2.hh:173-190 (subset)
func (p *Plan) subsetSingleSubst(st *ot.SingleSubst) *otObj {
	var it []glyphPair
	for in, out := range st.Mapping() {
		if p.glyphSetGSUB[in] && p.glyphSetGSUB[out] {
			it = append(it, glyphPair{in: p.glyphMap[in], out: p.glyphMap[out]})
		}
	}
	if len(it) == 0 {
		return nil
	}
	sort.Slice(it, func(i, j int) bool { return it[i].in < it[j].in })
	return serializeSingleSubst(it)
}

// serializeSingleSubst writes format 1 when all pairs share one delta,
// else format 2.
// HarfBuzz equivalent: OT/Layout/GSUB/SingleSubst.hh:51-96 (SingleSubst::serialize),
// SingleSubstFormat1.hh and SingleSubstFormat2.hh (serialize)
func serializeSingleSubst(it []glyphPair) *otObj {
	delta := func(e glyphPair) uint16 { return uint16(e.out) - uint16(e.in) }
	format := uint16(1)
	d := delta(it[0])
	for _, e := range it[1:] {
		if delta(e) != d {
			format = 2
			break
		}
	}
	glyphs := make([]ot.GlyphID, len(it))
	for i, e := range it {
		glyphs[i] = e.in
	}
	o := &otObj{}
	o.u16(format)
	o.offset(serializeCoverage(glyphs))
	if format == 1 {
		o.u16(d)
		return o
	}
	o.u16(uint16(len(it)))
	for _, e := range it {
		o.u16(uint16(e.out))
	}
	return o
}

// glyphArray writes a uint16 count followed by the glyphs.
func glyphArray(glyphs []ot.GlyphID) *otObj {
	o := &otObj{}
	o.u16(uint16(len(glyphs)))
	for _, g := range glyphs {
		o.u16(uint16(g))
	}
	return o
}

// glyphTable is a (new glyph, child table) pair of a subtable with one
// child per covered glyph.
type glyphTable struct {
	glyph ot.GlyphID
	table *otObj
}

// serializeCoverageAndOffsets writes format 1, the coverage of the entries
// and the offsets to their tables.
func serializeCoverageAndOffsets(entries []glyphTable) *otObj {
	sort.Slice(entries, func(i, j int) bool { return entries[i].glyph < entries[j].glyph })
	glyphs := make([]ot.GlyphID, len(entries))
	for i, e := range entries {
		glyphs[i] = e.glyph
	}
	o := &otObj{}
	o.u16(1)
	o.offset(serializeCoverage(glyphs))
	o.u16(uint16(len(entries)))
	for _, e := range entries {
		o.offset(e.table)
	}
	return o
}

// subsetMultipleSubst subsets a MultipleSubst subtable. A sequence is
// kept only when all its glyphs are retained.
// HarfBuzz equivalent: OT/Layout/GSUB/MultipleSubstFormat1.hh:118-137 (subset),
// Sequence.hh:25-26 (intersects), :145-160 (Sequence::subset)
func (p *Plan) subsetMultipleSubst(st *ot.MultipleSubst) *otObj {
	seqs := st.Sequences()
	var entries []glyphTable
	for i, g := range coverageGlyphs(st.Coverage()) {
		if i >= len(seqs) {
			break
		}
		if !p.glyphSetGSUB[g] || !allGlyphsIn(seqs[i], p.glyphSetGSUB) {
			continue
		}
		mapped := make([]ot.GlyphID, len(seqs[i]))
		for j, s := range seqs[i] {
			mapped[j] = p.glyphMap[s]
		}
		entries = append(entries, glyphTable{glyph: p.glyphMap[g], table: glyphArray(mapped)})
	}
	if len(entries) == 0 {
		return nil
	}
	return serializeCoverageAndOffsets(entries)
}

// subsetAlternateSubst subsets an AlternateSubst subtable. Alternates
// that are not retained are removed; an empty set is dropped.
// HarfBuzz equivalent: OT/Layout/GSUB/AlternateSubstFormat1.hh:129-148 (subset),
// AlternateSet.hh:125-139 (AlternateSet::subset)
func (p *Plan) subsetAlternateSubst(st *ot.AlternateSubst) *otObj {
	sets := st.AlternateSets()
	var entries []glyphTable
	for i, g := range coverageGlyphs(st.Coverage()) {
		if i >= len(sets) {
			break
		}
		if !p.glyphSetGSUB[g] {
			continue
		}
		var alts []ot.GlyphID
		for _, a := range sets[i] {
			if p.glyphSetGSUB[a] {
				alts = append(alts, p.glyphMap[a])
			}
		}
		if len(alts) == 0 {
			continue
		}
		entries = append(entries, glyphTable{glyph: p.glyphMap[g], table: glyphArray(alts)})
	}
	if len(entries) == 0 {
		return nil
	}
	return serializeCoverageAndOffsets(entries)
}

// subsetLigatureSubst subsets a LigatureSubst subtable. A ligature is
// kept when its glyph and all its components are retained; the ligatures
// keep their order.
// HarfBuzz equivalent: OT/Layout/GSUB/LigatureSubstFormat1.hh:160-201 (subset),
// LigatureSet.hh:37-47 (intersects_lig_glyph), :160-176 (LigatureSet::subset),
// Ligature.hh:29-33 (intersects), :208-226 (Ligature::subset)
func (p *Plan) subsetLigatureSubst(st *ot.LigatureSubst) *otObj {
	sets := st.LigatureSets()
	var entries []glyphTable
	for i, g := range coverageGlyphs(st.Coverage()) {
		if i >= len(sets) {
			break
		}
		if !p.glyphSetGSUB[g] {
			continue
		}
		set := &otObj{}
		set.u16(0)
		n := 0
		for _, lig := range sets[i] {
			if !p.glyphSetGSUB[lig.LigGlyph] || !allGlyphsIn(lig.Components, p.glyphSetGSUB) {
				continue
			}
			l := &otObj{}
			l.u16(uint16(p.glyphMap[lig.LigGlyph]))
			l.u16(uint16(len(lig.Components) + 1))
			for _, c := range lig.Components {
				l.u16(uint16(p.glyphMap[c]))
			}
			set.offset(l)
			n++
		}
		if n == 0 {
			continue
		}
		set.setU16(0, uint16(n))
		entries = append(entries, glyphTable{glyph: p.glyphMap[g], table: set})
	}
	if len(entries) == 0 {
		return nil
	}
	return serializeCoverageAndOffsets(entries)
}

// subsetReverseChainSingleSubst subsets a ReverseChainSingleSubst
// subtable. The subtable is dropped when a backtrack or lookahead
// coverage loses all its glyphs.
// HarfBuzz equivalent: OT/Layout/GSUB/ReverseChainSingleSubstFormat1.hh:234-306
// (serialize_coverage_offset_array, serialize, subset)
func (p *Plan) subsetReverseChainSingleSubst(st *ot.ReverseChainSingleSubst) *otObj {
	subst := st.Substitutes()
	var it []glyphPair
	for i, g := range coverageGlyphs(st.Coverage()) {
		if i >= len(subst) {
			break
		}
		if p.glyphSetGSUB[g] && p.glyphSetGSUB[subst[i]] {
			it = append(it, glyphPair{in: p.glyphMap[g], out: p.glyphMap[subst[i]]})
		}
	}
	if len(it) == 0 {
		return nil
	}
	sort.Slice(it, func(i, j int) bool { return it[i].in < it[j].in })

	o := &otObj{}
	o.u16(1)
	covPos := len(o.data)
	o.u16(0)
	for _, covs := range [][]*ot.Coverage{st.BacktrackCoverages(), st.LookaheadCoverages()} {
		o.u16(uint16(len(covs)))
		for _, cov := range covs {
			c, ok := p.subsetCoverage(cov)
			if !ok {
				return nil
			}
			o.offset(c)
		}
	}
	glyphs := make([]ot.GlyphID, len(it))
	o.u16(uint16(len(it)))
	for i, e := range it {
		glyphs[i] = e.in
		o.u16(uint16(e.out))
	}
	o.links = append(o.links, otLink{pos: covPos, child: serializeCoverage(glyphs)})
	return o
}
