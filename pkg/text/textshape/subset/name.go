package subset

import (
	"encoding/binary"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// nameIDInvalid is HB_OT_NAME_ID_INVALID.
const nameIDInvalid = 0xFFFF

// addNameID adds id to the plan's name IDs (plan->name_ids.add).
func (p *Plan) addNameID(id uint16) {
	if p.nameIDsInverted {
		delete(p.nameIDs, id)
	} else {
		p.nameIDs[id] = true
	}
}

// keepNameID is plan->name_ids.has (id).
func (p *Plan) keepNameID(id uint16) bool {
	return p.nameIDs[id] != p.nameIDsInverted
}

// nameIDClosure adds the name IDs referenced by the retained STAT, fvar
// and layout tables to the plan's name IDs.
// HarfBuzz equivalent: hb-subset-plan.cc:416-435 (_nameid_closure). The
// CPAL branch is not ported: CPAL is not part of the output (COLR/CPAL
// are not subset), which is HarfBuzz's behavior with CPAL dropped.
func (p *Plan) nameIDClosure() {
	p.nameIDs = make(map[uint16]bool, len(p.input.nameIDs))
	for id := range p.input.nameIDs {
		p.nameIDs[id] = true
	}
	p.nameIDsInverted = p.input.nameIDsInverted

	if !p.input.ShouldDropTable(ot.TagSTAT) {
		p.statCollectNameIDs()
	}
	// HarfBuzz equivalent: hb-subset-plan.cc:439-440
	if !p.allAxesPinned {
		p.fvarCollectNameIDs()
	}
	p.layoutNameIDClosure()
}

// layoutNameIDClosure adds the name IDs of the FeatureParams of the
// retained GSUB and GPOS features: of the alternate that replaces a
// feature (and of the original, when a catch-all record restores it), and
// of the alternates in the retained FeatureVariation records.
// HarfBuzz equivalent: hb-subset-plan-layout.cc:463-484 (layout_nameid_closure),
// hb-ot-layout-gsubgpos.hh:6994-7023 (GSUBGPOS::collect_name_ids),
// hb-ot-layout-common.hh:6221-6234 (FeatureVariations::collect_name_ids)
// and :822-826 (Feature::collect_name_ids)
func (p *Plan) layoutNameIDClosure() {
	for _, tl := range []struct {
		tag  ot.Tag
		t    *layoutTable
		plan *layoutPlan
	}{{ot.TagGPOS, p.gposTable, p.gposPlan}, {ot.TagGSUB, p.gsubTable, p.gsubPlan}} {
		if p.shouldDropTable(tl.tag) || tl.t == nil || tl.plan == nil {
			continue
		}
		vs := tl.plan.vars
		for i, tag := range tl.t.featureTags {
			if _, ok := tl.plan.features[i]; !ok {
				continue
			}
			if sub, ok := vs.substitutes[i]; ok && vs.catchAll[i] {
				p.featureParamsCollectNameIDs(tag, tl.t.featureParamsOf(tl.t.feature(i), tag))
				p.featureParamsCollectNameIDs(tag, tl.t.featureParamsOf(sub, tag))
				continue
			}
			p.featureParamsCollectNameIDs(tag, tl.t.featureParamsOf(vs.featureOf(tl.t, i), tag))
		}
		if !p.allAxesPinned && tl.t.fv != nil {
			for r, rec := range tl.t.fv.records {
				if vs.recordCondIdxMap != nil {
					if _, ok := vs.recordCondIdxMap[r]; !ok {
						continue
					}
				}
				for _, s := range rec.substitutions {
					if _, ok := tl.plan.features[s.featureIndex]; ok {
						tag := tl.t.featureTag(s.featureIndex)
						p.featureParamsCollectNameIDs(tag, tl.t.featureParamsOf(s.feature, tag))
					}
				}
			}
		}
	}
}

// featureParamsCollectNameIDs adds the name IDs of a FeatureParams table.
// HarfBuzz equivalent: hb-ot-layout-common.hh:718-729 (FeatureParams::collect_name_ids),
// :534 (FeatureParamsSize), :593 (FeatureParamsStylisticSet) and
// :643-654 (FeatureParamsCharacterVariants)
func (p *Plan) featureParamsCollectNameIDs(tag ot.Tag, b []byte) {
	if b == nil {
		return
	}
	u16 := func(off int) uint16 { return binary.BigEndian.Uint16(b[off:]) }
	switch {
	case tag == ot.MakeTag('s', 'i', 'z', 'e'):
		p.addNameID(u16(4)) // subfamilyNameID
	case uint32(tag)&0xFFFF0000 == uint32(ot.MakeTag('s', 's', 0, 0)):
		p.addNameID(u16(2)) // uiNameID
	case uint32(tag)&0xFFFF0000 == uint32(ot.MakeTag('c', 'v', 0, 0)):
		for _, off := range []int{2, 4, 6} { // featUILableNameID, featUITooltipTextNameID, sampleTextNameID
			if id := u16(off); id != 0 {
				p.addNameID(id)
			}
		}
		numNamedParameters := uint32(u16(8))
		firstParamUILabelNameID := uint32(u16(10))
		if firstParamUILabelNameID == 0 || numNamedParameters == 0 || numNamedParameters >= 0x7FFF {
			return
		}
		last := firstParamUILabelNameID + numNamedParameters - 1
		for id := firstParamUILabelNameID; id <= last && id <= 0xFFFF; id++ {
			p.addNameID(uint16(id))
		}
	}
}

// statCollectNameIDs adds the name IDs of the STAT design axes, of the
// axis values inside the pinned axis locations, and the elided fallback
// name.
// HarfBuzz equivalent: hb-ot-stat-table.hh:518-537 (STAT::collect_name_ids),
// :562-571 (STAT::sanitize) and :60-69 (axis_value_is_outside_axis_range)
func (p *Plan) statCollectNameIDs() {
	t := p.parseSTAT()
	if t == nil {
		return
	}
	for i := 0; i < t.designAxisCount; i++ {
		p.addNameID(t.u16(t.designAxesOffset + i*8 + 4))
	}
	for _, v := range p.statAxisValues(t) {
		if v.keep {
			p.addNameID(v.nameID)
		}
	}
	p.addNameID(t.u16(18)) // elidedFallbackNameID
}

// fvarCollectNameIDs adds the name IDs of the fvar axes that are not
// pinned and of the named instances inside the axis ranges.
// HarfBuzz equivalent: hb-ot-var-fvar-table.hh:385-414 (fvar::collect_name_ids)
func (p *Plan) fvarCollectNameIDs() {
	if p.fvar == nil || !p.fvar.HasData() {
		return
	}
	for _, axis := range p.fvar.AxisInfos() {
		if r, ok := p.userAxesLocation[axis.Tag]; ok && r.IsPoint() {
			continue
		}
		p.addNameID(axis.NameID)
	}
	hasPostScriptNameID := p.fvar.HasPostScriptNameIDs()
	for _, inst := range p.fvar.NamedInstances() {
		if !p.keepFvarInstance(inst) {
			continue
		}
		p.addNameID(inst.SubfamilyNameID)
		if hasPostScriptNameID && inst.PostScriptNameID != nameIDInvalid {
			p.addNameID(inst.PostScriptNameID)
		}
	}
}

// keepFvarInstance reports whether a named instance lies inside the axis
// ranges: on the location of a pinned axis, inside the range of the
// others.
// HarfBuzz equivalent: InstanceRecord::keep_instance in
// hb-ot-var-fvar-table.hh:68-87, axis_coord_pinned_or_within_axis_range
// in :40-56
func (p *Plan) keepFvarInstance(inst ot.NamedInstance) bool {
	if len(p.userAxesLocation) == 0 {
		return true
	}
	for i, coord := range inst.Coords {
		tag, ok := p.axesOldIndexTagMap[i]
		if !ok {
			return false
		}
		r, ok := p.userAxesLocation[tag]
		if !ok {
			continue
		}
		if r.IsPoint() {
			if r.Min != coord {
				return false
			}
		} else if coord < r.Min || coord > r.Max {
			return false
		}
	}
	return true
}

// nameRecord is a NameRecord of the name table.
type nameRecord struct {
	platformID, encodingID, languageID, nameID, length, offset uint16
}

// isUnicode reports whether the record uses a Unicode encoding.
// HarfBuzz equivalent: OT/name/name.hh:223-230 (NameRecord::isUnicode)
func (r nameRecord) isUnicode() bool {
	p, e := r.platformID, r.encodingID
	return p == 0 || (p == 3 && (e == 0 || e == 1 || e == 10))
}

// subsetName keeps the name records whose name ID and language are
// retained, in Unicode encodings unless FlagNameLegacy is set. It returns
// nil when the source table does not sanitize.
// HarfBuzz equivalent: OT/name/name.hh:393-457 (name::subset), :310-361
// (name::serialize), :232-251 (NameRecord::cmp), :142-221 (NameRecord::copy)
// and :475-485 (name::sanitize)
func (p *Plan) subsetName() []byte {
	data, err := p.source.TableData(ot.TagName)
	if err != nil || len(data) < 6 {
		return nil
	}
	count := int(binary.BigEndian.Uint16(data[2:]))
	stringOffset := int(binary.BigEndian.Uint16(data[4:]))
	if 6+count*12 > len(data) {
		return nil
	}

	var records []nameRecord
	for i := 0; i < count; i++ {
		b := data[6+i*12:]
		r := nameRecord{
			platformID: binary.BigEndian.Uint16(b[0:]),
			encodingID: binary.BigEndian.Uint16(b[2:]),
			languageID: binary.BigEndian.Uint16(b[4:]),
			nameID:     binary.BigEndian.Uint16(b[6:]),
			length:     binary.BigEndian.Uint16(b[8:]),
			offset:     binary.BigEndian.Uint16(b[10:]),
		}
		// sanitize: every string inside the table, else the table is empty.
		if stringOffset+int(r.offset)+int(r.length) > len(data) {
			return nil
		}
		if !p.keepNameID(r.nameID) || !p.input.ShouldKeepNameLanguage(r.languageID) {
			continue
		}
		if p.input.Flags&FlagNameLegacy == 0 && !r.isUnicode() {
			continue
		}
		records = append(records, r)
	}

	sort.SliceStable(records, func(i, j int) bool {
		a, b := records[i], records[j]
		if a.platformID != b.platformID {
			return a.platformID < b.platformID
		}
		if a.encodingID != b.encodingID {
			return a.encodingID < b.encodingID
		}
		if a.languageID != b.languageID {
			return a.languageID < b.languageID
		}
		if a.nameID != b.nameID {
			return a.nameID < b.nameID
		}
		return a.length < b.length
	})

	// Each string is packed as its own shared object at the serializer's
	// tail: identical strings are stored once, and the first string packed
	// ends up last in the storage area.
	var pool []string
	at := make(map[string]int) // string -> index into pool
	idx := make([]int, len(records))
	for i, r := range records {
		if r.length == 0 {
			idx[i] = -1 // empty object, no link: offset 0
			continue
		}
		start := stringOffset + int(r.offset)
		s := string(data[start : start+int(r.length)])
		j, ok := at[s]
		if !ok {
			j = len(pool)
			pool = append(pool, s)
			at[s] = j
		}
		idx[i] = j
	}
	storageLen := 0
	for _, s := range pool {
		storageLen += len(s)
	}
	// Position of pool[j]: after all later-packed strings.
	pos := make([]int, len(pool))
	cur := storageLen
	for j, s := range pool {
		cur -= len(s)
		pos[j] = cur
	}

	headerLen := 6 + len(records)*12
	if headerLen > 0xFFFF || storageLen > 0x10000 {
		return nil // offset overflow
	}
	out := make([]byte, headerLen, headerLen+storageLen)
	binary.BigEndian.PutUint16(out[0:], 0) // format
	binary.BigEndian.PutUint16(out[2:], uint16(len(records)))
	binary.BigEndian.PutUint16(out[4:], uint16(headerLen))
	for i, r := range records {
		b := out[6+i*12:]
		binary.BigEndian.PutUint16(b[0:], r.platformID)
		binary.BigEndian.PutUint16(b[2:], r.encodingID)
		binary.BigEndian.PutUint16(b[4:], r.languageID)
		binary.BigEndian.PutUint16(b[6:], r.nameID)
		binary.BigEndian.PutUint16(b[8:], r.length)
		off := 0
		if idx[i] >= 0 {
			off = pos[idx[i]]
		}
		binary.BigEndian.PutUint16(b[10:], uint16(off))
	}
	storage := make([]byte, storageLen)
	for j, s := range pool {
		copy(storage[pos[j]:], s)
	}
	return append(out, storage...)
}
