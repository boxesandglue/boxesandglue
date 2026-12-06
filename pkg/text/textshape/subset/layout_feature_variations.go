package subset

// FeatureVariations of GSUB and GPOS: reading, the plan-time closure for
// instancing (which records survive the new axis ranges, which alternate
// features replace the default ones) and serialization.
//
// HarfBuzz equivalent: FeatureVariations, FeatureVariationRecord,
// ConditionSet, ConditionAxisRange, FeatureTableSubstitution(Record) in
// hb-ot-layout-common.hh and _collect_layout_indices in
// hb-subset-plan-layout.cc.
//
// Not ported: FeatureVariations version 1.1 (LookupVariationRecord) and
// condition formats 2 to 5 (ConditionValue, And, Or, Negate), HarfBuzz
// extensions beyond OpenType 1.9 that textshape does not shape either.
// Their conditions are dropped like an unknown format.

import (
	"encoding/binary"
	"fmt"
	"sort"
	"strings"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Cond_with_Var_flag_t in hb-ot-layout-common.hh:4416-4422.
type condWithVarFlag int

const (
	keepCondWithVar condWithVarFlag = iota
	keepRecordWithVar
	dropCondWithVar
	dropRecordWithVar
)

// fvCondition is a Condition table. Format 0 is the Null condition of a
// null offset, which is true.
type fvCondition struct {
	format           uint16
	axisIndex        uint16
	filterMin        int16 // F2DOT14
	filterMax        int16 // F2DOT14
	filterRangeValid bool  // the format 1 record was readable
}

// fvSubstitution is a FeatureTableSubstitutionRecord with its alternate
// feature table.
type fvSubstitution struct {
	featureIndex int
	feature      *layoutFeature
}

// fvRecord is a FeatureVariationRecord.
type fvRecord struct {
	hasConditionSet bool
	conditions      []fvCondition
	// substitutions is nil without a FeatureTableSubstitution table.
	substitutions []fvSubstitution
	hasFTS        bool
	ftsVersion    [4]byte
}

// layoutFeatureVariations is the FeatureVariations table of a GSUB or GPOS
// table.
type layoutFeatureVariations struct {
	records []fvRecord
}

// recordCount returns the number of FeatureVariationRecords.
func (fv *layoutFeatureVariations) recordCount() int {
	if fv == nil {
		return 0
	}
	return len(fv.records)
}

// parseFeatureVariations reads the FeatureVariations table at fvOff of a
// GSUB or GPOS table. It returns nil when the table is missing or
// malformed (HarfBuzz' sanitizer replaces it with Null then).
func parseFeatureVariations(data []byte, fvOff int) *layoutFeatureVariations {
	u16 := func(off int) (int, bool) {
		if off < 0 || off+2 > len(data) {
			return 0, false
		}
		return int(binary.BigEndian.Uint16(data[off:])), true
	}
	u32 := func(off int) (int, bool) {
		if off < 0 || off+4 > len(data) {
			return 0, false
		}
		return int(binary.BigEndian.Uint32(data[off:])), true
	}
	if fvOff == 0 || fvOff+8 > len(data) || binary.BigEndian.Uint16(data[fvOff:]) != 1 {
		return nil
	}
	recordCount, _ := u32(fvOff + 4)
	if fvOff+8+8*recordCount > len(data) {
		return nil
	}
	fv := &layoutFeatureVariations{records: make([]fvRecord, recordCount)}
	for i := range fv.records {
		rec := &fv.records[i]
		if csRel, _ := u32(fvOff + 8 + 8*i); csRel != 0 {
			rec.hasConditionSet = true
			cs := fvOff + csRel
			n, ok := u16(cs)
			if !ok {
				return nil
			}
			for k := 0; k < n; k++ {
				co, ok := u32(cs + 2 + 4*k)
				if !ok {
					return nil
				}
				var c fvCondition
				if co != 0 {
					if f, ok := u16(cs + co); ok {
						c.format = uint16(f)
					}
					if c.format == 1 && cs+co+8 <= len(data) {
						c.axisIndex = binary.BigEndian.Uint16(data[cs+co+2:])
						c.filterMin = int16(binary.BigEndian.Uint16(data[cs+co+4:]))
						c.filterMax = int16(binary.BigEndian.Uint16(data[cs+co+6:]))
						c.filterRangeValid = true
					}
				}
				rec.conditions = append(rec.conditions, c)
			}
		}
		ftsRel, _ := u32(fvOff + 8 + 8*i + 4)
		if ftsRel == 0 {
			continue
		}
		fts := fvOff + ftsRel
		if fts+6 > len(data) || binary.BigEndian.Uint16(data[fts:]) != 1 {
			continue
		}
		rec.hasFTS = true
		copy(rec.ftsVersion[:], data[fts:fts+4])
		n, _ := u16(fts + 4)
		for k := 0; k < n; k++ {
			fi, ok1 := u16(fts + 6 + 6*k)
			fo, ok2 := u32(fts + 6 + 6*k + 2)
			if !ok1 || !ok2 {
				return nil
			}
			f := parseLayoutFeatureAt(data, fts+fo)
			if f == nil {
				return nil
			}
			rec.substitutions = append(rec.substitutions, fvSubstitution{featureIndex: fi, feature: f})
		}
	}
	return fv
}

// parseLayoutFeatureAt reads the Feature table at off.
func parseLayoutFeatureAt(data []byte, off int) *layoutFeature {
	if off < 0 || off+4 > len(data) {
		return nil
	}
	n := int(binary.BigEndian.Uint16(data[off+2:]))
	if off+4+2*n > len(data) {
		return nil
	}
	f := &layoutFeature{
		offset:        off,
		featureParams: binary.BigEndian.Uint16(data[off:]),
		lookups:       make([]uint16, n),
	}
	for j := range f.lookups {
		f.lookups[j] = binary.BigEndian.Uint16(data[off+4+2*j:])
	}
	return f
}

// layoutVarState holds the FeatureVariations members of the plan for one
// table (hb-subset-plan-member-list.hh: *_feature_record_cond_idx_map,
// *_feature_substitutes_map, *_old_features, *_old_feature_idx_tag_map).
type layoutVarState struct {
	// recordCondIdxMap maps the index of each retained FeatureVariation
	// record to the indices of its retained conditions. nil without axis
	// ranges (HarfBuzz passes nullptr then).
	recordCondIdxMap map[int]indexSet
	// substitutes are the alternate features that replace the default
	// ones at the new default location.
	substitutes map[int]*layoutFeature
	// catchAll are the features that a catch-all record has to restore.
	catchAll indexSet
	// oldFeatures maps feature indices to their original feature table
	// (with the tag of the feature index): first the catch-all features,
	// after deduplication every retained feature when the table has
	// FeatureVariations.
	oldFeatures map[int]*layoutFeature
}

// substitute returns the feature that replaces feature i, or feature i.
func (vs *layoutVarState) featureOf(t *layoutTable, i int) *layoutFeature {
	if vs != nil {
		if f, ok := vs.substitutes[i]; ok {
			return f
		}
	}
	return t.feature(i)
}

// collectFeatureSubstitutesContext is
// hb_collect_feature_substitutes_with_var_context_t.
// HarfBuzz equivalent: hb-ot-layout-common.hh:70-87
type collectFeatureSubstitutesContext struct {
	p                *Plan
	vs               *layoutVarState
	featureIndices   indexSet
	apply            bool
	variationApplied bool
	universal        bool
	curRecordIdx     int
	conditionsetMap  map[string]bool
}

// keepWithVariations classifies a condition for the new axis ranges and
// adds the filter range of a condition that stays variable to
// conditionMap.
// HarfBuzz equivalent: ConditionAxisRange::keep_with_variations in
// hb-ot-layout-common.hh:4484-4536 and Condition::keep_with_variations in
// :4809-4823 (formats 0, 1 and unknown)
func (c *collectFeatureSubstitutesContext) keepWithVariations(cond fvCondition, conditionMap map[int]uint32) condWithVarFlag {
	switch cond.format {
	case 0:
		return keepRecordWithVar
	case 1:
	default:
		c.apply = false
		return dropRecordWithVar
	}
	if !cond.filterRangeValid {
		c.apply = false
		return dropRecordWithVar
	}
	// invalid axis index, drop the entire record
	axisTag, ok := c.p.axesOldIndexTagMap[int(cond.axisIndex)]
	if !ok {
		return dropRecordWithVar
	}
	axisRange := triple{-1, 0, 1}
	axisSetByUser := false
	if r, ok := c.p.axesLocation[axisTag]; ok {
		axisRange = r
		axisSetByUser = true
	}
	filterMin := float32(cond.filterMin) * (1.0 / 16384)
	filterMax := float32(cond.filterMax) * (1.0 / 16384)

	if axisRange.middle < filterMin || axisRange.middle > filterMax {
		c.apply = false
	}
	// condition not met, drop the entire record
	if axisRange.minimum > filterMax || axisRange.maximum < filterMin || filterMin > filterMax {
		return dropRecordWithVar
	}
	// condition met and axis pinned, drop the condition
	if axisSetByUser && axisRange.isPoint() {
		return dropCondWithVar
	}
	if filterMax != axisRange.maximum || filterMin != axisRange.minimum {
		// add axisIndex->value into the map so we can check if the record
		// is unique with variations
		conditionMap[int(cond.axisIndex)] = uint32(uint16(cond.filterMax))<<16 + uint32(uint16(cond.filterMin))
		return keepCondWithVar
	}
	return keepRecordWithVar
}

// conditionMapKey returns a key for the contents of a condition map, the
// equality of hb::shared_ptr<hb_map_t> keys in conditionset_map.
func conditionMapKey(m map[int]uint32) string {
	keys := make([]int, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Ints(keys)
	var sb strings.Builder
	for _, k := range keys {
		fmt.Fprintf(&sb, "%d:%d,", k, m[k])
	}
	return sb.String()
}

// conditionSetKeepWithVariations decides whether a record survives the new
// axis ranges and which of its conditions stay.
// HarfBuzz equivalent: ConditionSet::keep_with_variations in
// hb-ot-layout-common.hh:5370-5422
func (c *collectFeatureSubstitutesContext) conditionSetKeepWithVariations(rec *fvRecord) {
	conditionMap := make(map[int]uint32)
	condSet := make(indexSet)

	c.apply = true
	shouldKeep := false
	// The range map cannot identify value or boolean expressions uniquely.
	canDeduplicate := true
	numKeptCond := 0
	for condIdx, cond := range rec.conditions {
		canDeduplicate = canDeduplicate && cond.format <= 1
		ret := c.keepWithVariations(cond, conditionMap)
		// condition is not met or condition out of range, drop the entire record
		if ret == dropRecordWithVar {
			c.apply = false
			return
		}
		if ret == keepCondWithVar {
			shouldKeep = true
			condSet[condIdx] = true
			numKeptCond++
		}
		if ret == keepRecordWithVar {
			shouldKeep = true
		}
	}

	// Satisfied pinned conditions still terminate first-match processing.
	// Keep their universal record when other axes remain variable.
	c.universal = numKeptCond == 0
	if !shouldKeep && c.p.allAxesPinned {
		return
	}
	key := conditionMapKey(conditionMap)
	// check if condition_set is unique with variations
	if canDeduplicate && c.conditionsetMap[key] {
		// duplicate found, drop the entire record
		return
	}
	if canDeduplicate {
		c.conditionsetMap[key] = true
	}
	c.vs.recordCondIdxMap[c.curRecordIdx] = condSet
}

// collectFeatureSubstitutesWithVariations finds the FeatureVariation
// records that survive the new axis ranges, the alternate features that
// apply at the new default location (the first matching record) and the
// features a catch-all record has to restore.
// HarfBuzz equivalent: FeatureVariations::collect_feature_substitutes_with_variations
// in hb-ot-layout-common.hh:6186-6198, FeatureVariationRecord in
// :5739-5747, FeatureTableSubstitution in :5648-5654,
// FeatureTableSubstitutionRecord in :5509-5518
func (p *Plan) collectFeatureSubstitutesWithVariations(t *layoutTable, featureIndices indexSet, vs *layoutVarState) {
	c := &collectFeatureSubstitutesContext{
		p:               p,
		vs:              vs,
		featureIndices:  featureIndices,
		conditionsetMap: make(map[string]bool),
	}
	if fv := t.fv; fv != nil {
		for i := range fv.records {
			c.curRecordIdx = i
			rec := &fv.records[i]
			c.conditionSetKeepWithVariations(rec)
			if c.apply && !c.variationApplied {
				for _, s := range rec.substitutions {
					if featureIndices[s.featureIndex] {
						vs.substitutes[s.featureIndex] = s.feature
						vs.catchAll[s.featureIndex] = true
					}
				}
				c.variationApplied = true // set variations only once
			}
			if c.universal {
				break
			}
		}
	}
	if c.universal || len(vs.recordCondIdxMap) == 0 {
		vs.catchAll = make(indexSet)
	}
}

// featureVariationCollectLookups adds the lookups of the alternate feature
// tables of the given features, of the retained records when
// recordCondIdxMap is not nil.
// HarfBuzz equivalent: FeatureVariations::collect_lookups in
// hb-ot-layout-common.hh:6206-6219, FeatureTableSubstitution::collect_lookups
// in :5617-5625
func (t *layoutTable) featureVariationCollectLookups(featureIndices indexSet, recordCondIdxMap map[int]indexSet, lookupIndices indexSet) {
	if t.fv == nil {
		return
	}
	for i, rec := range t.fv.records {
		if recordCondIdxMap != nil {
			if _, ok := recordCondIdxMap[i]; !ok {
				continue
			}
		}
		for _, s := range rec.substitutions {
			if !featureIndices[s.featureIndex] {
				continue
			}
			for _, l := range s.feature.lookups {
				lookupIndices[int(l)] = true
			}
		}
	}
}

// featureVariationClosureFeatures returns the features that have an
// alternate feature table, in a retained record when recordCondIdxMap is
// not nil, referencing one of the lookups.
// HarfBuzz equivalent: FeatureVariations::closure_features in
// hb-ot-layout-common.hh:6243-6257, FeatureTableSubstitutionRecord::closure_features
// in :5503-5509
func (t *layoutTable) featureVariationClosureFeatures(lookups map[int]int, recordCondIdxMap map[int]indexSet) indexSet {
	out := make(indexSet)
	if t.fv == nil {
		return out
	}
	for i, rec := range t.fv.records {
		if recordCondIdxMap != nil {
			if _, ok := recordCondIdxMap[i]; !ok {
				continue
			}
		}
		for _, s := range rec.substitutions {
			if s.feature.intersectsLookupIndexes(lookups) {
				out[s.featureIndex] = true
			}
		}
	}
	return out
}

// featureVariationFeatureIndices returns the feature indices of every
// FeatureTableSubstitutionRecord.
// HarfBuzz equivalent: FeatureVariations::collect_feature_indices in
// hb-ot-layout-common.hh:6267-6271
func (t *layoutTable) featureVariationFeatureIndices() indexSet {
	out := make(indexSet)
	if t.fv == nil {
		return out
	}
	for _, rec := range t.fv.records {
		for _, s := range rec.substitutions {
			out[s.featureIndex] = true
		}
	}
	return out
}

// subsetConditionAxisRange writes a ConditionAxisRange, renormalized to
// the new axis range and with the new axis index when the font is
// instanced. ok is false when its axis is not retained.
// HarfBuzz equivalent: ConditionAxisRange::subset in
// hb-ot-layout-common.hh:4445-4481
func (p *Plan) subsetConditionAxisRange(cond fvCondition) (out []byte, ok bool) {
	out = make([]byte, 8)
	binary.BigEndian.PutUint16(out, 1)
	binary.BigEndian.PutUint16(out[2:], cond.axisIndex)
	binary.BigEndian.PutUint16(out[4:], uint16(cond.filterMin))
	binary.BigEndian.PutUint16(out[6:], uint16(cond.filterMax))
	if len(p.axesIndexMap) == 0 {
		return out, true
	}
	axisTag, ok1 := p.axesOldIndexTagMap[int(cond.axisIndex)]
	newIndex, ok2 := p.axesIndexMap[int(cond.axisIndex)]
	if !ok1 || !ok2 {
		return nil, false
	}
	axisLimit := triple{-1, 0, 1}
	if r, ok := p.axesLocation[axisTag]; ok {
		axisLimit = r
	}
	distances := tripleDistances{1, 1}
	if d, ok := p.axesTripleDistances[axisTag]; ok {
		distances = d
	}
	normalizedMin := renormalizeValue(float32(cond.filterMin)*(1.0/16384), axisLimit, distances, false)
	normalizedMax := renormalizeValue(float32(cond.filterMax)*(1.0/16384), axisLimit, distances, false)
	binary.BigEndian.PutUint16(out[2:], uint16(newIndex))
	binary.BigEndian.PutUint16(out[4:], uint16(setF2Dot14(normalizedMin)))
	binary.BigEndian.PutUint16(out[6:], uint16(setF2Dot14(normalizedMax)))
	return out, true
}

// subsetConditionSet writes the ConditionSet of record i: the retained
// conditions (all without axis ranges), subset. nil when none is left.
// The catch-all record gets an empty ConditionSet.
// HarfBuzz equivalent: ConditionSet::subset in hb-ot-layout-common.hh:5424-5466
func (c *subsetLayoutContext) subsetConditionSet(rec *fvRecord, recordIdx int, insertCatchAll bool) []byte {
	if !rec.hasConditionSet {
		return nil
	}
	if insertCatchAll {
		return []byte{0, 0}
	}
	var retained indexSet
	if c.vs != nil && c.vs.recordCondIdxMap != nil {
		retained = c.vs.recordCondIdxMap[recordIdx]
	}
	var conds [][]byte
	for i, cond := range rec.conditions {
		if retained != nil && !retained[i] {
			continue
		}
		// Only ConditionAxisRange (format 1) is subset, see the file
		// comment.
		if cond.format != 1 || !cond.filterRangeValid {
			continue
		}
		if out, ok := c.p.subsetConditionAxisRange(cond); ok {
			conds = append(conds, out)
		}
	}
	if len(conds) == 0 {
		return nil
	}
	set := binary.BigEndian.AppendUint16(nil, uint16(len(conds)))
	pos := 2 + 4*len(conds)
	for _, cond := range conds {
		set = binary.BigEndian.AppendUint32(set, uint32(pos))
		pos += len(cond)
	}
	for _, cond := range conds {
		set = append(set, cond...)
	}
	return set
}

// subsetFeatureTable writes a Feature table with the lookups of the plan;
// the FeatureParams are kept for the tag of the feature index it serves.
// HarfBuzz equivalent: Feature::subset in hb-ot-layout-common.hh:828-858
func (c *subsetLayoutContext) subsetFeatureTable(f *layoutFeature, tag ot.Tag) []byte {
	var lookups []uint16
	for _, l := range f.lookups {
		if n, ok := c.lp.lookups[int(l)]; ok {
			lookups = append(lookups, uint16(n))
		}
	}
	indexArray := c.serializeIndexArray(lookups)
	params := c.t.featureParamsOf(f, tag)
	table := make([]byte, 2, 2+len(indexArray)+len(params))
	if params != nil {
		binary.BigEndian.PutUint16(table, uint16(2+len(indexArray)))
	}
	table = append(table, indexArray...)
	return append(table, params...)
}

// subsetFeatureTableSubstitution writes the FeatureTableSubstitution of a
// record: the substitutions of retained features, or for the catch-all
// record the original features of the catch-all features. nil when no
// substitution is left (or a catch-all feature is not retained).
// HarfBuzz equivalent: FeatureTableSubstitution::subset in
// hb-ot-layout-common.hh:5656-5686, FeatureTableSubstitutionRecord::subset
// in :5543-5558 and ::serialize in :5520-5541
func (c *subsetLayoutContext) subsetFeatureTableSubstitution(rec *fvRecord, insertCatchAll bool) []byte {
	if !rec.hasFTS {
		return nil
	}
	var indices []uint16
	var tables [][]byte
	if insertCatchAll {
		for _, fi := range c.vs.catchAll.sorted() {
			orig, ok := c.vs.oldFeatures[fi]
			if !ok {
				return nil
			}
			newIndex, ok := c.lp.featuresWithDuplicates[fi]
			if !ok {
				return nil
			}
			indices = append(indices, uint16(newIndex))
			tables = append(tables, c.subsetFeatureTable(orig, c.t.featureTag(fi)))
		}
	} else {
		for _, s := range rec.substitutions {
			newIndex, ok := c.lp.featuresWithDuplicates[s.featureIndex]
			if !ok {
				continue
			}
			if c.vs == nil {
				continue
			}
			if _, ok := c.vs.oldFeatures[s.featureIndex]; !ok {
				continue
			}
			indices = append(indices, uint16(newIndex))
			tables = append(tables, c.subsetFeatureTable(s.feature, c.t.featureTag(s.featureIndex)))
		}
	}
	if len(indices) == 0 && !insertCatchAll {
		return nil
	}
	fts := append([]byte(nil), rec.ftsVersion[:]...)
	fts = binary.BigEndian.AppendUint16(fts, uint16(len(indices)))
	pos := 6 + 6*len(indices)
	for k, idx := range indices {
		fts = binary.BigEndian.AppendUint16(fts, idx)
		fts = binary.BigEndian.AppendUint32(fts, uint32(pos))
		pos += len(tables[k])
	}
	for _, tb := range tables {
		fts = append(fts, tb...)
	}
	return fts
}

// subsetFeatureVariations writes the FeatureVariations: records after the
// last one whose substitutions touch a retained feature are dropped, and
// so are those the new axis ranges exclude; the others keep their
// retained conditions, renormalized, and their substitutions of retained
// features. When alternate features replaced default ones, a catch-all
// record at the end restores the default features. nil when no record is
// left. Version 1.0 only (see the file comment).
// HarfBuzz equivalent: FeatureVariations::subset in
// hb-ot-layout-common.hh:6280-6327, FeatureVariationRecord::subset in
// :5749-5765
func (c *subsetLayoutContext) subsetFeatureVariations() []byte {
	fv := c.t.fv
	if fv == nil {
		return nil
	}
	keepUpTo := -1
	for i := len(fv.records) - 1; i >= 0; i-- {
		intersects := false
		for _, s := range fv.records[i].substitutions {
			if _, ok := c.lp.featuresWithDuplicates[s.featureIndex]; ok {
				intersects = true
				break
			}
		}
		if intersects {
			keepUpTo = i
			break
		}
	}

	type outRecord struct{ conditions, substitutions []byte }
	var records []outRecord
	var recordCondIdxMap map[int]indexSet
	if c.vs != nil {
		recordCondIdxMap = c.vs.recordCondIdxMap
	}
	for i := 0; i <= keepUpTo; i++ {
		rec := &fv.records[i]
		var r outRecord
		if recordCondIdxMap != nil {
			retained, ok := recordCondIdxMap[i]
			if !ok {
				continue
			}
			// A null ConditionSet is the unconditional first-match record.
			if len(retained) > 0 {
				r.conditions = c.subsetConditionSet(rec, i, false)
			}
		} else {
			r.conditions = c.subsetConditionSet(rec, i, false)
		}
		r.substitutions = c.subsetFeatureTableSubstitution(rec, false)
		records = append(records, r)
	}
	if len(records) > 0 && c.vs != nil && len(c.vs.catchAll) > 0 {
		rec := &fv.records[0]
		records = append(records, outRecord{
			conditions:    c.subsetConditionSet(rec, 0, true),
			substitutions: c.subsetFeatureTableSubstitution(rec, true),
		})
	}
	if len(records) == 0 {
		return nil
	}

	// Records first, then per record its ConditionSet and its
	// FeatureTableSubstitution.
	out := make([]byte, 8+8*len(records))
	binary.BigEndian.PutUint16(out, 1) // version 1.0
	binary.BigEndian.PutUint32(out[4:], uint32(len(records)))
	for i, r := range records {
		rec := 8 + 8*i
		if r.conditions != nil {
			binary.BigEndian.PutUint32(out[rec:], uint32(len(out)))
			out = append(out, r.conditions...)
		}
		if r.substitutions != nil {
			binary.BigEndian.PutUint32(out[rec+4:], uint32(len(out)))
			out = append(out, r.substitutions...)
		}
	}
	return out
}
