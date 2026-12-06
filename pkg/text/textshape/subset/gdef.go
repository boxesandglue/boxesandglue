package subset

import (
	"encoding/binary"
	"errors"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// subsetGDEF subsets the GDEF table. It returns nil when every part of
// the table is empty after subsetting; the table is then left out, like
// hb-subset does when GDEF::subset returns false.
// HarfBuzz equivalent: OT/Layout/GDEF/GDEF.hh:658-760 (GDEFVersion1_2::subset),
// hb-subset-table.hh:178-182 (table subsetted to empty)
//
// GDEF has to be subset before GPOS: it sets hasGDEFVarStore, which the
// GPOS value records read (hb-subset.cc:248-249, _dependencies_satisfied).
func (p *Plan) subsetGDEF() ([]byte, error) {
	g := p.gdef
	if g == nil {
		return nil, nil
	}
	major, minor := g.Version()

	// The variation store: a full instance takes HarfBuzz'
	// all_axes_pinned branch, the offset becomes null. A partial instance
	// instances the store and maps the layout variation indices on to
	// it, before the ligature carets and GPOS read them.
	var varStore []byte
	hasVarStore := false
	if minor >= 3 && g.VarStore() != nil {
		switch {
		case p.allAxesPinned:
		case p.IsInstanced():
			var iv itemVariations
			if !iv.instantiate(g.VarStore().Data(), p, true, true, p.gdefVarStoreInnerMaps) {
				return nil, errGDEFInstance
			}
			varStore, hasVarStore = iv.serializeItemVarStore(p.axisTags)
			p.remapVarIdxAfterInstantiation(iv.varIdxMap)
		default:
			store := g.VarStore().Data()
			varStore, hasVarStore = subsetItemVariationStore(store, p.gdefVarStoreInnerMaps, p.collectDeadRegions(store))
		}
	}

	markGlyphSets, hasMarkGlyphSets := (*otObj)(nil), false
	if minor >= 2 {
		markGlyphSets, hasMarkGlyphSets = p.subsetMarkGlyphSets()
	}
	outMinor := uint16(0)
	switch {
	case hasVarStore:
		outMinor = 3
		p.hasGDEFVarStore = true
	case hasMarkGlyphSets:
		outMinor = 2
	}

	glyphClassDef, hasGlyphClassDef := p.subsetClassDefKeepClasses(g.GlyphClassDef())
	attachList, hasAttachList := p.subsetAttachList()
	markAttachClassDef, hasMarkAttachClassDef := p.subsetClassDefKeepClasses(g.MarkAttachClassDef())
	ligCaretList, hasLigCaretList := p.subsetLigCaretList()

	if !hasGlyphClassDef && !hasAttachList && !hasLigCaretList &&
		!hasMarkAttachClassDef && !(outMinor >= 2 && hasMarkGlyphSets) && !hasVarStore {
		return nil, nil
	}

	o := &otObj{}
	o.u16(major)
	o.u16(outMinor)
	o.offset(glyphClassDef)
	o.offset(attachList)
	o.offset(ligCaretList)
	o.offset(markAttachClassDef)
	if outMinor >= 2 {
		o.offset(markGlyphSets)
	}
	varStorePos := len(o.data)
	if outMinor >= 3 {
		o.u16(0) // Offset32 to the variation store, set below
		o.u16(0)
	}
	data, ok := o.pack()
	if !ok {
		return nil, errLayoutOverflow
	}
	if hasVarStore {
		// The variation store goes last: some consumers assume it runs to
		// the end of the GDEF table (harfbuzz/harfbuzz#4636).
		binary.BigEndian.PutUint32(data[varStorePos:], uint32(len(data)))
		data = append(data, varStore...)
	}
	return data, nil
}

// subsetClassDefKeepClasses subsets a GDEF ClassDef against glyphSetGSUB
// without renumbering the classes. ok is false when no glyph keeps a
// class other than 0 (keep_empty_table is false for GDEF), the offset is
// then null.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1545-1594 (ClassDefFormat1_3::subset),
// :1806-1866 (ClassDefFormat2_4::subset), :1462-1466 (ClassDef_remap_and_serialize
// without klass_map), GDEF.hh:731/733 (serialize_subset (..., nullptr, false, true))
func (p *Plan) subsetClassDefKeepClasses(cd *ot.ClassDef) (o *otObj, ok bool) {
	if cd == nil {
		return nil, false
	}
	var pairs []glyphClass
	for _, g := range sortedGlyphs(p.glyphSetGSUB) {
		klass := uint16(cd.GetClass(g))
		if klass == 0 {
			continue
		}
		ng, ok := p.glyphMapGSUB[g]
		if !ok {
			continue
		}
		pairs = append(pairs, glyphClass{glyph: ng, class: klass})
	}
	if len(pairs) == 0 {
		return nil, false
	}
	return serializeClassDef(pairs), true
}

// subsetAttachList keeps the AttachPoint tables of the glyphs in
// glyphSetGSUB. A null AttachPoint offset drops its glyph, an AttachPoint
// without points stays. ok is false when no glyph is left.
// HarfBuzz equivalent: OT/Layout/GDEF/GDEF.hh:46-53 (AttachPoint::subset),
// :83-102 (AttachList::subset), hb-ot-layout-common.hh (subset_offset_array_t)
func (p *Plan) subsetAttachList() (o *otObj, ok bool) {
	cov, points := p.gdef.AttachList()
	if cov == nil {
		return nil, false
	}
	o = &otObj{}
	o.u16(0) // coverage offset, set below
	countPos := len(o.data)
	o.u16(0)
	var newCoverage []ot.GlyphID
	for i, g := range coverageGlyphs(cov) {
		if i >= len(points) {
			break
		}
		if !p.glyphSetGSUB[g] || points[i] == nil {
			continue
		}
		ap := &otObj{}
		ap.u16(uint16(len(points[i])))
		for _, pt := range points[i] {
			ap.u16(pt)
		}
		o.offset(ap)
		newCoverage = append(newCoverage, p.glyphMap[g])
	}
	o.setU16(countPos, uint16(len(newCoverage)))
	if len(newCoverage) == 0 {
		return nil, false
	}
	o.links = append(o.links, otLink{pos: 0, child: serializeCoverage(newCoverage)})
	return o, true
}

// subsetLigCaretList keeps the LigGlyph tables of the glyphs in
// glyphSetGSUB that still have a caret. ok is false when no glyph is left.
// HarfBuzz equivalent: OT/Layout/GDEF/GDEF.hh:336-347 (LigGlyph::subset),
// :391-410 (LigCaretList::subset)
func (p *Plan) subsetLigCaretList() (o *otObj, ok bool) {
	cov, ligGlyphs := p.gdef.LigCaretList()
	if cov == nil {
		return nil, false
	}
	o = &otObj{}
	o.u16(0) // coverage offset, set below
	countPos := len(o.data)
	o.u16(0)
	var newCoverage []ot.GlyphID
	for i, g := range coverageGlyphs(cov) {
		if i >= len(ligGlyphs) {
			break
		}
		if !p.glyphSetGSUB[g] || ligGlyphs[i] == nil {
			continue
		}
		lg := &otObj{}
		lg.u16(0)
		n := 0
		for j := range ligGlyphs[i] {
			cv := p.subsetCaretValue(&ligGlyphs[i][j])
			if cv == nil {
				continue
			}
			lg.offset(cv)
			n++
		}
		if n == 0 {
			continue
		}
		lg.setU16(0, uint16(n))
		o.offset(lg)
		newCoverage = append(newCoverage, p.glyphMap[g])
	}
	o.setU16(countPos, uint16(len(newCoverage)))
	if len(newCoverage) == 0 {
		return nil, false
	}
	o.links = append(o.links, otLink{pos: 0, child: serializeCoverage(newCoverage)})
	return o, true
}

// subsetCaretValue copies a CaretValue; nil drops it from its LigGlyph.
// Format 3 adds the variation delta to the coordinate and becomes format 1
// when the variation index has no variations left. A format 3 value whose
// Device offset is null, or whose VariationIndex is not retained, is
// dropped: serialize_copy returns false for it.
// HarfBuzz equivalent: OT/Layout/GDEF/GDEF.hh:128-134 (CaretValueFormat1::subset),
// :158-164 (CaretValueFormat2::subset), :199-226 (CaretValueFormat3::subset),
// hb-open-type.hh:487-503 (OffsetTo::serialize_copy)
func (p *Plan) subsetCaretValue(cv *ot.CaretValue) *otObj {
	if cv.IsNull() {
		return nil
	}
	o := &otObj{}
	switch cv.Format() {
	case 1:
		o.u16(1)
		o.u16(uint16(cv.Coordinate()))
	case 2:
		o.u16(2)
		o.u16(cv.PointIndex())
	case 3:
		coordinate := int(cv.Coordinate())
		d := cv.Device()
		if v, ok := p.layoutVariationIdxDeltaMap[deviceVariationIndex(d)]; ok {
			coordinate += v.delta
			if coordinate < -0x8000 || coordinate > 0x7FFF {
				return nil
			}
			if v.varIdx == noVariationsIndex {
				o.u16(1)
				o.u16(uint16(int16(coordinate)))
				return o
			}
		}
		o.u16(3)
		o.u16(uint16(int16(coordinate)))
		dev := p.copyDevice(d)
		if dev == nil {
			return nil
		}
		o.offset(dev)
	default:
		// HarfBuzz dispatches nothing for an unknown format and links an
		// empty object, which ends up as a null offset.
		return nil
	}
	return o
}

// subsetMarkGlyphSets subsets every mark glyph set coverage and drops the
// empty ones, so the remaining sets are numbered like usedMarkSetsMap.
// MarkGlyphSets uses Offset32 to its coverages, so the table is packed
// here and returned as a leaf. ok is false when no set is left.
// HarfBuzz equivalent: OT/Layout/GDEF/GDEF.hh:469-501 (MarkGlyphSetsFormat1::subset),
// :547-553 (MarkGlyphSets::subset)
func (p *Plan) subsetMarkGlyphSets() (o *otObj, ok bool) {
	g := p.gdef
	if !g.HasMarkGlyphSets() {
		return nil, false
	}
	var coverages [][]byte
	for i := 0; i < g.MarkGlyphSetCount(); i++ {
		cov := g.MarkGlyphSetCoverage(i)
		if cov == nil {
			continue
		}
		c, ok := p.subsetCoverage(cov)
		if !ok {
			continue
		}
		b, ok := c.pack()
		if !ok {
			return nil, false
		}
		coverages = append(coverages, b)
	}
	if len(coverages) == 0 {
		return nil, false
	}
	headerSize := 4 + 4*len(coverages)
	data := make([]byte, headerSize)
	binary.BigEndian.PutUint16(data[0:], 1)
	binary.BigEndian.PutUint16(data[2:], uint16(len(coverages)))
	seen := make(map[string]int)
	for i, b := range coverages {
		off, found := seen[string(b)]
		if !found {
			off = len(data)
			seen[string(b)] = off
			data = append(data, b...)
		}
		binary.BigEndian.PutUint32(data[4+4*i:], uint32(off))
	}
	return &otObj{data: data}, true
}

// errGDEFInstance is returned when the GDEF variation store cannot be
// instanced; HarfBuzz fails the subset then (check_success).
var errGDEFInstance = errors.New("subset: GDEF variation store cannot be instanced")

// remapVarIdxAfterInstantiation maps the new variation indices of the
// layout variation index map on to the instanced store: an index whose
// row is gone (all zeros, or no store left) becomes "no variations".
// The map of the plan stays as it is.
// HarfBuzz equivalent: OT/Layout/GDEF/GDEF.hh:1122-1140
// (GDEF::remap_varidx_after_instantiation)
func (p *Plan) remapVarIdxAfterInstantiation(varIdxMap map[uint32]uint32) {
	m := make(map[uint32]varIdxDelta, len(p.layoutVariationIdxDeltaMap))
	for old, v := range p.layoutVariationIdxDeltaMap {
		if n, ok := varIdxMap[v.varIdx]; ok {
			v.varIdx = n
		} else {
			v.varIdx = noVariationsIndex
		}
		m[old] = v
	}
	p.layoutVariationIdxDeltaMap = m
}
