package subset

// Serialization of a subset GSUB or GPOS table from the layout plan.
//
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:5474 (GSUBGPOSVersion1_2::subset),
// hb-ot-layout-common.hh:1333 (Lookup::subset), :805/:946 (Feature,
// RecordListOfFeature), :1042/:1148/:1212 (LangSys, Script,
// RecordListOfScript), :1432 (LookupOffsetList).
//
// The bytes are laid out by this package, not by HarfBuzz's object packer,
// so shared subtables are not deduplicated. Only the structure has to match.

import (
	"encoding/binary"
	"errors"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// errLayoutOverflow reports a layout table whose 16-bit offsets overflow
// even with all lookups promoted to Extension lookups.
var errLayoutOverflow = errors.New("subset: layout table offset overflow")

// layoutLookupOut is a subset lookup ready for serialization.
type layoutLookupOut struct {
	lookupType       uint16 // the lookup type of the subtables (never Extension)
	extension        bool   // write as Extension lookup
	flag             uint16
	markFilteringSet uint16 // written when flag has UseMarkFilteringSet
	subtables        [][]byte
}

// newLayoutLookupOut copies the header of lookup old and remaps its mark
// filtering set.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1333-1377 (Lookup::subset, header part)
func (p *Plan) newLayoutLookupOut(t *layoutTable, old int) layoutLookupOut {
	var raw layoutLookup
	if old >= 0 && old < len(t.lookups) {
		raw = t.lookups[old]
	}
	out := layoutLookupOut{lookupType: raw.lookupType, flag: raw.flag}
	if raw.lookupType == t.extensionTyp {
		out.lookupType = raw.extensionType
		out.extension = true
	}
	if raw.flag&ot.LookupFlagUseMarkFilteringSet != 0 {
		if idx, ok := p.usedMarkSetsMap[int(raw.markFilteringSet)]; ok {
			out.markFilteringSet = uint16(idx)
		} else {
			// The set is gone: drop the flag and ignore marks instead, so
			// that the lookup still skips marks.
			// https://github.com/harfbuzz/harfbuzz/issues/5499
			out.flag = raw.flag&^ot.LookupFlagUseMarkFilteringSet | ot.LookupFlagIgnoreMarks
		}
	}
	return out
}

// sortedLookupIndices returns the old lookup indices of the plan in
// ascending order (the order of the output LookupList).
func sortedLookupIndices(lookups map[int]int) []int {
	out := make([]int, 0, len(lookups))
	for i := range lookups {
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

// subsetLayoutContext holds the visit counters of hb_subset_layout_context_t.
// HarfBuzz equivalent: hb-ot-layout-common.hh:111-168
type subsetLayoutContext struct {
	p                 *Plan
	t                 *layoutTable
	lp                *layoutPlan
	vs                *layoutVarState
	keepScript        func(ot.Tag) bool
	scriptCount       int
	langsysCount      int
	featureIndexCount int
	lookupIndexCount  int
}

func (c *subsetLayoutContext) visitScript() bool {
	c.scriptCount++
	return c.scriptCount-1 < hbMaxScripts
}

func (c *subsetLayoutContext) visitLangSys() bool {
	c.langsysCount++
	return c.langsysCount-1 < hbMaxLangsys
}

func (c *subsetLayoutContext) visitFeatureIndex(count int) bool {
	c.featureIndexCount += count
	return c.featureIndexCount < hbMaxFeatureIndices
}

func (c *subsetLayoutContext) visitLookupIndex() bool {
	c.lookupIndexCount++
	return c.lookupIndexCount < hbMaxLookupVisitCount
}

// serializeIndexArray writes the indices until the lookup index limit is
// reached.
// HarfBuzz equivalent: hb-ot-layout-common.hh:420-437 (IndexArray::serialize)
func (c *subsetLayoutContext) serializeIndexArray(indices []uint16) []byte {
	var kept []uint16
	for _, i := range indices {
		if !c.visitLookupIndex() {
			break
		}
		kept = append(kept, i)
	}
	b := binary.BigEndian.AppendUint16(nil, uint16(len(kept)))
	for _, i := range kept {
		b = binary.BigEndian.AppendUint16(b, i)
	}
	return b
}

// featureParamsOf returns the FeatureParams table of a feature for the
// tag of the feature index it serves, or nil when HarfBuzz does not keep
// it (no FeatureParams, or a tag without a known parameter format).
// HarfBuzz equivalent: hb-ot-layout-common.hh:731-742 (FeatureParams::subset)
func (t *layoutTable) featureParamsOf(f *layoutFeature, tag ot.Tag) []byte {
	if f.featureParams == 0 {
		return nil
	}
	off := f.offset + int(f.featureParams)
	size := 0
	switch {
	case tag == ot.MakeTag('s', 'i', 'z', 'e'):
		size = 10 // FeatureParamsSize
	case uint32(tag)&0xFFFF0000 == uint32(ot.MakeTag('s', 's', 0, 0)):
		size = 4 // FeatureParamsStylisticSet
	case uint32(tag)&0xFFFF0000 == uint32(ot.MakeTag('c', 'v', 0, 0)):
		// FeatureParamsCharacterVariants: 14 bytes + uint24 characters
		if off+14 <= len(t.data) {
			size = 14 + 3*int(binary.BigEndian.Uint16(t.data[off+12:]))
		}
	}
	if size == 0 || off+size > len(t.data) {
		return nil
	}
	return append([]byte(nil), t.data[off:off+size]...)
}

// subsetFeatureList writes the FeatureList: the features of the plan in
// their original order, lookup indices remapped; a feature with an
// alternate at the new default location is replaced by it.
// HarfBuzz equivalent: hb-ot-layout-common.hh:980-1006 (RecordListOfFeature::subset),
// :885-908 (Record::subset) and :828-858 (Feature::subset)
func (c *subsetLayoutContext) subsetFeatureList() []byte {
	var tags []ot.Tag
	var tables [][]byte
	for i := range c.t.features {
		if _, ok := c.lp.features[i]; !ok {
			continue
		}
		tag := c.t.featureTag(i)
		tags = append(tags, tag)
		tables = append(tables, c.subsetFeatureTable(c.vs.featureOf(c.t, i), tag))
	}
	return buildRecordList(tags, tables)
}

// subsetLangSys writes a LangSys table. ok is false when no feature index
// is left.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1042-1065 (LangSys::subset)
func (c *subsetLayoutContext) subsetLangSys(l *layoutLangSys) (table []byte, ok bool) {
	req := uint16(0xFFFF)
	if v, found := c.lp.featuresWithDuplicates[int(l.reqFeatureIndex)]; found {
		req = uint16(v)
	}
	table = binary.BigEndian.AppendUint16(nil, 0) // lookupOrder
	table = binary.BigEndian.AppendUint16(table, req)
	if !c.visitFeatureIndex(len(l.featureIndices)) {
		return binary.BigEndian.AppendUint16(table, 0), false
	}
	var features []uint16
	for _, fi := range l.featureIndices {
		if v, found := c.lp.featuresWithDuplicates[int(fi)]; found {
			features = append(features, uint16(v))
		}
	}
	return append(table, c.serializeIndexArray(features)...), len(features) > 0
}

// subsetScript writes a Script table. ok is false when the script is
// dropped.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1148-1198 (Script::subset)
func (c *subsetLayoutContext) subsetScript(scriptIndex int, tag ot.Tag) (table []byte, ok bool) {
	if !c.visitScript() {
		return nil, false
	}
	if !c.keepScript(tag) {
		return nil, false
	}
	s := c.t.scripts[scriptIndex]

	var defaultLangSys []byte
	if s.defaultLangSys != nil {
		ls, ok := c.subsetLangSys(s.defaultLangSys)
		if ok || tag == ot.MakeTag('D', 'F', 'L', 'T') {
			defaultLangSys = ls
		}
	}

	var tags []ot.Tag
	var tables [][]byte
	if active := c.lp.langsys[scriptIndex]; active != nil {
		for i, l := range s.langSys {
			if !active[i] || !c.visitLangSys() {
				continue
			}
			ls, ok := c.subsetLangSys(l)
			if !ok {
				continue
			}
			tags = append(tags, s.langSysTags[i])
			tables = append(tables, ls)
		}
	}

	if len(tables) == 0 && defaultLangSys == nil && c.t.tag != ot.TagGSUB {
		return nil, false
	}

	// Script: defaultLangSys offset, LangSysRecords, then the tables.
	head := 4 + 6*len(tables)
	table = make([]byte, head)
	body := make([]byte, 0)
	if defaultLangSys != nil {
		binary.BigEndian.PutUint16(table, uint16(head))
		body = append(body, defaultLangSys...)
	}
	binary.BigEndian.PutUint16(table[2:], uint16(len(tables)))
	for i, ls := range tables {
		rec := 4 + 6*i
		binary.BigEndian.PutUint32(table[rec:], uint32(tags[i]))
		binary.BigEndian.PutUint16(table[rec+4:], uint16(head+len(body)))
		body = append(body, ls...)
	}
	return append(table, body...), true
}

// subsetScriptList writes the ScriptList.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1212-1228 (RecordListOfScript::subset)
func (c *subsetLayoutContext) subsetScriptList() []byte {
	var tags []ot.Tag
	var tables [][]byte
	for i, tag := range c.t.scriptTags {
		if table, ok := c.subsetScript(i, tag); ok {
			tags = append(tags, tag)
			tables = append(tables, table)
		}
	}
	return buildRecordList(tags, tables)
}

// buildRecordList writes a RecordList (count, tag/offset records, tables).
func buildRecordList(tags []ot.Tag, tables [][]byte) []byte {
	head := 2 + 6*len(tables)
	out := make([]byte, head)
	binary.BigEndian.PutUint16(out, uint16(len(tables)))
	off := head
	for i, t := range tables {
		rec := 2 + 6*i
		binary.BigEndian.PutUint32(out[rec:], uint32(tags[i]))
		binary.BigEndian.PutUint16(out[rec+4:], uint16(off))
		off += len(t)
	}
	for _, t := range tables {
		out = append(out, t...)
	}
	return out
}

// buildLookupList writes the LookupList. Extension lookups get
// ExtensionFormat1 subtables; their subtables follow all lookups. ok is
// false when a 16-bit offset overflows.
func buildLookupList(lookups []layoutLookupOut, extensionType uint16) ([]byte, bool) {
	head := 2 + 2*len(lookups)
	tables := make([][]byte, len(lookups))
	type extFixup struct {
		at      int // position of the ExtensionFormat1 subtable in the list
		subData []byte
	}
	var fixups []extFixup
	pos := head
	for i, l := range lookups {
		n := len(l.subtables)
		lh := 6 + 2*n
		if l.flag&ot.LookupFlagUseMarkFilteringSet != 0 {
			lh += 2
		}
		t := make([]byte, lh)
		typ := l.lookupType
		if l.extension {
			typ = extensionType
		}
		binary.BigEndian.PutUint16(t, typ)
		binary.BigEndian.PutUint16(t[2:], l.flag)
		binary.BigEndian.PutUint16(t[4:], uint16(n))
		if l.flag&ot.LookupFlagUseMarkFilteringSet != 0 {
			binary.BigEndian.PutUint16(t[6+2*n:], l.markFilteringSet)
		}
		for j, st := range l.subtables {
			if len(t) > 0xFFFF {
				return nil, false
			}
			binary.BigEndian.PutUint16(t[6+2*j:], uint16(len(t)))
			if l.extension {
				ext := make([]byte, 8)
				binary.BigEndian.PutUint16(ext, 1)
				binary.BigEndian.PutUint16(ext[2:], l.lookupType)
				fixups = append(fixups, extFixup{at: pos + len(t), subData: st})
				t = append(t, ext...)
			} else {
				t = append(t, st...)
			}
		}
		if pos > 0xFFFF {
			return nil, false
		}
		tables[i] = t
		pos += len(t)
	}
	out := make([]byte, head, pos)
	binary.BigEndian.PutUint16(out, uint16(len(lookups)))
	off := head
	for i, t := range tables {
		binary.BigEndian.PutUint16(out[2+2*i:], uint16(off))
		off += len(t)
	}
	for _, t := range tables {
		out = append(out, t...)
	}
	for _, f := range fixups {
		binary.BigEndian.PutUint32(out[f.at+4:], uint32(len(out)-f.at))
		out = append(out, f.subData...)
	}
	return out, true
}

// serializeLayout writes a GSUB or GPOS table: version 1.1 with the
// FeatureVariations when the source has them and some are left, else
// version 1.0.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:5474-5520 (GSUBGPOSVersion1_2::subset)
func (p *Plan) serializeLayout(t *layoutTable, lp *layoutPlan, lookups []layoutLookupOut) ([]byte, error) {
	lookupList, ok := buildLookupList(lookups, t.extensionTyp)
	if !ok {
		// Promote all lookups to Extension lookups, which moves the
		// subtables behind 32-bit offsets. HarfBuzz's repacker promotes
		// only as many lookups as needed.
		promoted := make([]layoutLookupOut, len(lookups))
		for i, l := range lookups {
			l.extension = true
			promoted[i] = l
		}
		if lookupList, ok = buildLookupList(promoted, t.extensionTyp); !ok {
			return nil, errLayoutOverflow
		}
	}

	c := &subsetLayoutContext{p: p, t: t, lp: lp, vs: lp.vars, keepScript: p.input.ShouldKeepScript}
	featureList := c.subsetFeatureList()
	scriptList := c.subsetScriptList()

	// If all axes are pinned all feature variations are dropped.
	var featureVars []byte
	if t.version >= 0x00010001 && !p.allAxesPinned {
		featureVars = c.subsetFeatureVariations()
	}
	headerSize := 10
	if featureVars != nil {
		headerSize = 14
	}

	scriptOff := headerSize
	featureOff := scriptOff + len(scriptList)
	lookupOff := featureOff + len(featureList)
	if lookupOff > 0xFFFF {
		return nil, errLayoutOverflow
	}
	out := make([]byte, headerSize, lookupOff+len(lookupList)+len(featureVars))
	binary.BigEndian.PutUint16(out, 1)
	binary.BigEndian.PutUint16(out[4:], uint16(scriptOff))
	binary.BigEndian.PutUint16(out[6:], uint16(featureOff))
	binary.BigEndian.PutUint16(out[8:], uint16(lookupOff))
	out = append(out, scriptList...)
	out = append(out, featureList...)
	out = append(out, lookupList...)
	if featureVars != nil {
		binary.BigEndian.PutUint16(out[2:], 1)
		binary.BigEndian.PutUint32(out[10:], uint32(len(out)))
		out = append(out, featureVars...)
	}
	return out, nil
}
