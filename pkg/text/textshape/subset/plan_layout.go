package subset

// Plan phase of the layout subsetting: which GSUB/GPOS lookups, features,
// scripts and language systems survive, and which glyphs GSUB adds.
//
// HarfBuzz equivalent: hb-subset-plan-layout.cc (layout_populate_gids_to_retain,
// _closure_glyphs_lookups_features, remap_used_mark_sets) together with the
// GSUBGPOS helpers in hb-ot-layout-gsubgpos.hh and hb-ot-layout.cc.
//
// The context lookups (GSUB 5/6, GPOS 7/8) are in layout_context.go.

import (
	"encoding/binary"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// HarfBuzz equivalent: hb-limits.hh
const (
	hbClosureMaxStages       = 12
	hbMaxScripts             = 500
	hbMaxLangsys             = 2000
	hbMaxLangsysFeatureCount = 50000
	hbMaxFeatureIndices      = 8000
	hbMaxLookupVisitCount    = 35000
)

// indexSet is a set of table indices (hb_set_t of indices).
type indexSet map[int]bool

// sorted returns the members in ascending order, the iteration order of
// hb_set_t.
func (s indexSet) sorted() []int {
	out := make([]int, 0, len(s))
	for i := range s {
		out = append(out, i)
	}
	sort.Ints(out)
	return out
}

// remapIndexes maps the members of indexes, in ascending order, to 0, 1, ...
// HarfBuzz equivalent: hb-subset-plan.cc:95-100 (remap_indexes)
func remapIndexes(indexes indexSet) map[int]int {
	m := make(map[int]int, len(indexes))
	for n, i := range indexes.sorted() {
		m[i] = n
	}
	return m
}

// layoutLangSys is a LangSys table.
type layoutLangSys struct {
	offset          int // absolute, for the visited memo
	reqFeatureIndex uint16
	featureIndices  []uint16
}

func (l *layoutLangSys) hasRequiredFeature() bool { return l.reqFeatureIndex != 0xFFFF }

// layoutScript is a Script table.
type layoutScript struct {
	offset         int
	defaultLangSys *layoutLangSys
	langSysTags    []ot.Tag
	langSys        []*layoutLangSys
}

// layoutFeature is a Feature table.
type layoutFeature struct {
	offset        int // absolute offset of the Feature table
	featureParams uint16
	lookups       []uint16
}

// intersectsLookupIndexes reports whether a lookup of the feature is a key
// of lookups.
// HarfBuzz equivalent: hb-ot-layout-common.hh:796 (Feature::intersects_lookup_indexes)
func (f *layoutFeature) intersectsLookupIndexes(lookups map[int]int) bool {
	for _, l := range f.lookups {
		if _, ok := lookups[int(l)]; ok {
			return true
		}
	}
	return false
}

// layoutLookup is a Lookup table header.
type layoutLookup struct {
	lookupType       uint16 // as stored, 7 (GSUB) or 9 (GPOS) for Extension
	extensionType    uint16 // lookup type inside an Extension lookup
	flag             uint16
	markFilteringSet uint16 // valid when flag has UseMarkFilteringSet
}

// layoutTable is the GSUBGPOS header of a GSUB or GPOS table, read from
// the raw bytes. Lookup subtables are reached through the parsed ot tables.
type layoutTable struct {
	tag          ot.Tag
	version      uint32
	scriptTags   []ot.Tag
	scripts      []*layoutScript
	featureTags  []ot.Tag
	featureOffs  []int // absolute offsets of the Feature tables
	features     []*layoutFeature
	lookupCount  int
	lookups      []layoutLookup
	fv           *layoutFeatureVariations
	data         []byte
	extensionTyp uint16 // 7 for GSUB, 9 for GPOS

	// lookupIntersects is SubstLookup/PosLookup::intersects.
	lookupIntersects func(lookupIndex int, glyphs map[ot.GlyphID]bool) bool
	// lookupContexts returns the context subtables of a lookup, the only
	// ones closure_lookups recurses into.
	lookupContexts func(lookupIndex int) []*ot.ContextSubtable
}

// parseLayoutTable reads the script, feature and lookup lists of a GSUB or
// GPOS table. It returns nil for a table it cannot read.
func parseLayoutTable(tag ot.Tag, data []byte) *layoutTable {
	if len(data) < 10 {
		return nil
	}
	u16 := func(off int) (uint16, bool) {
		if off < 0 || off+2 > len(data) {
			return 0, false
		}
		return binary.BigEndian.Uint16(data[off:]), true
	}
	if major, _ := u16(0); major != 1 {
		return nil
	}
	minor, _ := u16(2)
	scriptListOff, _ := u16(4)
	featureListOff, _ := u16(6)
	lookupListOff, _ := u16(8)
	t := &layoutTable{tag: tag, version: 1<<16 | uint32(minor), data: data, extensionTyp: 7}
	if tag == ot.TagGPOS {
		t.extensionTyp = 9
	}

	parseLangSys := func(off int) *layoutLangSys {
		req, ok1 := u16(off + 2)
		n, ok2 := u16(off + 4)
		if !ok1 || !ok2 || off+6+int(n)*2 > len(data) {
			return nil
		}
		l := &layoutLangSys{offset: off, reqFeatureIndex: req, featureIndices: make([]uint16, n)}
		for i := range l.featureIndices {
			l.featureIndices[i] = binary.BigEndian.Uint16(data[off+6+i*2:])
		}
		return l
	}

	// ScriptList
	if scriptListOff != 0 {
		base := int(scriptListOff)
		n, ok := u16(base)
		if ok && base+2+int(n)*6 <= len(data) {
			for i := 0; i < int(n); i++ {
				rec := base + 2 + i*6
				soff := base + int(binary.BigEndian.Uint16(data[rec+4:]))
				s := &layoutScript{offset: soff}
				if dl, ok := u16(soff); ok {
					if dl != 0 {
						s.defaultLangSys = parseLangSys(soff + int(dl))
					}
					if ln, ok := u16(soff + 2); ok && soff+4+int(ln)*6 <= len(data) {
						for j := 0; j < int(ln); j++ {
							lrec := soff + 4 + j*6
							ls := parseLangSys(soff + int(binary.BigEndian.Uint16(data[lrec+4:])))
							if ls == nil {
								ls = &layoutLangSys{offset: -1, reqFeatureIndex: 0xFFFF}
							}
							s.langSysTags = append(s.langSysTags, ot.Tag(binary.BigEndian.Uint32(data[lrec:])))
							s.langSys = append(s.langSys, ls)
						}
					}
				}
				t.scriptTags = append(t.scriptTags, ot.Tag(binary.BigEndian.Uint32(data[rec:])))
				t.scripts = append(t.scripts, s)
			}
		}
	}

	// FeatureList
	if featureListOff != 0 {
		base := int(featureListOff)
		n, ok := u16(base)
		if ok && base+2+int(n)*6 <= len(data) {
			for i := 0; i < int(n); i++ {
				rec := base + 2 + i*6
				foff := base + int(binary.BigEndian.Uint16(data[rec+4:]))
				f := &layoutFeature{offset: foff}
				params, ok1 := u16(foff)
				ln, ok2 := u16(foff + 2)
				if ok1 && ok2 && foff+4+int(ln)*2 <= len(data) {
					f.featureParams = params
					f.lookups = make([]uint16, ln)
					for j := range f.lookups {
						f.lookups[j] = binary.BigEndian.Uint16(data[foff+4+j*2:])
					}
				}
				t.featureTags = append(t.featureTags, ot.Tag(binary.BigEndian.Uint32(data[rec:])))
				t.featureOffs = append(t.featureOffs, foff)
				t.features = append(t.features, f)
			}
		}
	}

	// FeatureVariations (version 1.1 and later)
	if t.version >= 0x00010001 && len(data) >= 14 {
		t.fv = parseFeatureVariations(data, int(binary.BigEndian.Uint32(data[10:])))
	}

	// LookupList
	if lookupListOff != 0 {
		base := int(lookupListOff)
		if n, ok := u16(base); ok {
			t.lookupCount = int(n)
			t.lookups = make([]layoutLookup, n)
			for i := range t.lookups {
				o, ok := u16(base + 2 + i*2)
				if !ok || o == 0 {
					continue
				}
				loff := base + int(o)
				typ, _ := u16(loff)
				flag, _ := u16(loff + 2)
				count, _ := u16(loff + 4)
				l := layoutLookup{lookupType: typ, flag: flag}
				if flag&ot.LookupFlagUseMarkFilteringSet != 0 {
					l.markFilteringSet, _ = u16(loff + 6 + int(count)*2)
				}
				if typ == t.extensionTyp && count > 0 {
					if so, ok := u16(loff + 6); ok {
						l.extensionType, _ = u16(loff + int(so) + 2)
					}
				}
				t.lookups[i] = l
			}
		}
	}
	return t
}

// feature returns feature i, or an empty feature (Null) when out of range.
func (t *layoutTable) feature(i int) *layoutFeature {
	if i < 0 || i >= len(t.features) {
		return &layoutFeature{}
	}
	return t.features[i]
}

// featureTag returns the tag of feature i, 0 when out of range.
func (t *layoutTable) featureTag(i int) ot.Tag {
	if i < 0 || i >= len(t.featureTags) {
		return 0
	}
	return t.featureTags[i]
}

// findScriptIndex looks up a script tag by binary search.
// HarfBuzz equivalent: hb-ot-layout-common.hh:912 (RecordArrayOf::find_index, bfind)
func (t *layoutTable) findScriptIndex(tag ot.Tag) (int, bool) {
	lo, hi := 0, len(t.scriptTags)-1
	for lo <= hi {
		mid := int(uint(lo+hi) >> 1)
		switch c := t.scriptTags[mid]; {
		case tag < c:
			hi = mid - 1
		case tag > c:
			lo = mid + 1
		default:
			return mid, true
		}
	}
	return 0, false
}

// filterTagList removes the tags that are not in the filter and drops
// duplicates. It reports whether a tag was removed (duplicates do not
// count).
// HarfBuzz equivalent: hb-subset-plan-layout.cc:61-88 (_filter_tag_list)
func filterTagList(tags []ot.Tag, keep func(ot.Tag) bool) ([]ot.Tag, bool) {
	out := make([]ot.Tag, 0, len(tags))
	removed := false
	visited := make(map[ot.Tag]bool)
	for _, tag := range tags {
		if tag == 0 || visited[tag] {
			continue
		}
		if !keep(tag) {
			removed = true
			continue
		}
		visited[tag] = true
		out = append(out, tag)
	}
	return out, removed
}

// collectFeaturesContext is hb_collect_features_context_t.
// HarfBuzz equivalent: hb-ot-layout.cc:1088-1182
type collectFeaturesContext struct {
	t                    *layoutTable
	featureIndices       indexSet
	featureIndicesFilter indexSet
	hasFeatureFilter     bool
	visitedScript        map[int]bool
	visitedLangsys       map[int]bool
	scriptCount          int
	langsysCount         int
	featureIndexCount    int
}

func (c *collectFeaturesContext) visitedS(s *layoutScript) bool {
	if s.defaultLangSys == nil && len(s.langSys) == 0 {
		return true
	}
	c.scriptCount++
	if c.scriptCount-1 > hbMaxScripts {
		return true
	}
	if c.visitedScript[s.offset] {
		return true
	}
	c.visitedScript[s.offset] = true
	return false
}

func (c *collectFeaturesContext) visitedL(l *layoutLangSys) bool {
	if !l.hasRequiredFeature() && len(l.featureIndices) == 0 {
		return true
	}
	c.langsysCount++
	if c.langsysCount-1 > hbMaxLangsys {
		return true
	}
	if c.visitedLangsys[l.offset] {
		return true
	}
	c.visitedLangsys[l.offset] = true
	return false
}

func (c *collectFeaturesContext) visitedFeatureIndices(count int) bool {
	c.featureIndexCount += count
	return c.featureIndexCount > hbMaxFeatureIndices
}

// HarfBuzz equivalent: hb-ot-layout.cc:1184-1212 (langsys_collect_features)
func (c *collectFeaturesContext) langsysCollectFeatures(l *layoutLangSys) {
	if c.visitedL(l) {
		return
	}
	if !c.hasFeatureFilter {
		// All features.
		if l.hasRequiredFeature() && !c.visitedFeatureIndices(1) {
			c.featureIndices[int(l.reqFeatureIndex)] = true
		}
		if !c.visitedFeatureIndices(len(l.featureIndices)) {
			for _, fi := range l.featureIndices {
				c.featureIndices[int(fi)] = true
			}
		}
		return
	}
	if len(c.featureIndicesFilter) == 0 {
		return
	}
	for _, fi := range l.featureIndices {
		if !c.featureIndicesFilter[int(fi)] {
			continue
		}
		c.featureIndices[int(fi)] = true
		delete(c.featureIndicesFilter, int(fi))
	}
}

// HarfBuzz equivalent: hb-ot-layout.cc:1214-1246 (script_collect_features),
// languages == nullptr (all languages)
func (c *collectFeaturesContext) scriptCollectFeatures(s *layoutScript) {
	if c.visitedS(s) {
		return
	}
	if s.defaultLangSys != nil {
		c.langsysCollectFeatures(s.defaultLangSys)
	}
	for _, l := range s.langSys {
		c.langsysCollectFeatures(l)
	}
}

// collectFeatures returns the feature indices under the given scripts
// (nil: all) and features (nil: all), for all languages.
// HarfBuzz equivalent: hb-ot-layout.cc:1268-1298 (hb_ot_layout_collect_features)
func (t *layoutTable) collectFeatures(scripts, features []ot.Tag) indexSet {
	c := &collectFeaturesContext{
		t:              t,
		featureIndices: make(indexSet),
		visitedScript:  make(map[int]bool),
		visitedLangsys: make(map[int]bool),
	}
	// compute_feature_filter
	if features != nil {
		c.hasFeatureFilter = true
		c.featureIndicesFilter = make(indexSet)
		want := make(map[ot.Tag]bool, len(features))
		for _, f := range features {
			want[f] = true
		}
		for i, tag := range t.featureTags {
			if want[tag] {
				c.featureIndicesFilter[i] = true
			}
		}
	}
	if scripts == nil {
		for _, s := range t.scripts {
			c.scriptCollectFeatures(s)
		}
	} else {
		for _, tag := range scripts {
			if i, ok := t.findScriptIndex(tag); ok {
				c.scriptCollectFeatures(t.scripts[i])
			}
		}
	}
	return c.featureIndices
}

// collectLayoutIndices collects the features selected by the input's
// feature and script filters and the lookups they reference; with axis
// ranges the alternate features at the new default location replace the
// default ones (vs).
// HarfBuzz equivalent: hb-subset-plan-layout.cc:146-257 (_collect_layout_indices).
// The lookup variations of FeatureVariations version 1.1 are not ported.
func (p *Plan) collectLayoutIndices(t *layoutTable, vs *layoutVarState) (lookupIndices, featureIndices indexSet) {
	lookupIndices = make(indexSet)
	features, removedFeature := filterTagList(t.featureTags, p.input.ShouldKeepFeature)
	retainAllFeatures := !removedFeature
	scripts, removedScript := filterTagList(t.scriptTags, p.input.ShouldKeepScript)
	retainAllScripts := !removedScript

	var scriptArg, featureArg []ot.Tag
	if !retainAllScripts {
		scriptArg = scripts
	}
	if !retainAllFeatures {
		featureArg = features
	}
	featureIndices = t.collectFeatures(scriptArg, featureArg)

	// collect feature substitutes with variations
	if len(p.userAxesLocation) > 0 {
		p.collectFeatureSubstitutesWithVariations(t, featureIndices, vs)
	}

	for _, fi := range featureIndices.sorted() {
		for _, l := range vs.featureOf(t, fi).lookups {
			lookupIndices[int(l)] = true
		}
	}

	for _, fi := range vs.catchAll.sorted() {
		f := t.feature(fi)
		for _, l := range f.lookups {
			lookupIndices[int(l)] = true
		}
		vs.oldFeatures[fi] = f
	}

	// If all axes are pinned all feature variations are dropped, so there
	// is no need to collect lookups from them.
	if !p.allAxesPinned {
		t.featureVariationCollectLookups(featureIndices, vs.recordCondIdxMap, lookupIndices)
	}
	return lookupIndices, featureIndices
}

// closureLookups adds the lookups reachable from lookupIndexes and removes
// the lookups that do not intersect the glyph set.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:5683-5697 (GSUBGPOS::closure_lookups)
// and OT/Layout/GSUB/SubstLookup.hh (SubstLookup::closure_lookups), the
// same for PosLookup.
func (t *layoutTable) closureLookups(glyphs map[ot.GlyphID]bool, lookupIndexes indexSet) {
	c := &closureLookupsContext{
		t:                t,
		glyphs:           glyphs,
		set:              newSortedSet(glyphs),
		visited:          make(indexSet),
		inactive:         make(indexSet),
		nestingLevelLeft: hbMaxNestingLevel,
	}
	for _, li := range lookupIndexes.sorted() {
		c.lookupClosureLookups(li)
	}
	for li := range c.visited {
		lookupIndexes[li] = true
	}
	for li := range c.inactive {
		delete(lookupIndexes, li)
	}
}

// pruneFeatures removes features none of whose lookups (those of the
// substitute, if any) survived and that have no surviving alternate.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:6947-6992 (GSUBGPOS::prune_features)
func (t *layoutTable) pruneFeatures(lookups map[int]int, vs *layoutVarState, featureIndices indexSet) {
	alternate := t.featureVariationClosureFeatures(lookups, vs.recordCondIdxMap)
	for _, i := range featureIndices.sorted() {
		tag := t.featureTag(i)
		// Never drop 'pref', even if it is empty: HarfBuzz picks the Khmer
		// shaper by its presence.
		if tag == ot.MakeTag('p', 'r', 'e', 'f') {
			continue
		}
		f := vs.featureOf(t, i)
		if f.featureParams != 0 && tag == ot.MakeTag('s', 'i', 'z', 'e') {
			continue
		}
		if !f.intersectsLookupIndexes(lookups) && !alternate[i] {
			delete(featureIndices, i)
		}
	}
}

// featuresHaveEqualParams reports whether two features with the same tag
// have the same FeatureParams of the formats HarfBuzz knows.
// HarfBuzz equivalent: hb-subset-plan-layout.cc:260-284 (_features_have_equal_params)
func (t *layoutTable) featuresHaveEqualParams(a, b *layoutFeature, tag ot.Tag) bool {
	if (a.featureParams != 0) != (b.featureParams != 0) {
		return false
	}
	if a.featureParams == 0 {
		return true
	}
	pa, pb := t.featureParamsOf(a, tag), t.featureParamsOf(b, tag)
	if pa == nil && pb == nil {
		// Other tags: only the presence counts.
		return true
	}
	return string(pa) == string(pb)
}

// findDuplicateFeatures maps each feature to an earlier feature with the
// same tag and the same surviving lookups, or to itself.
// HarfBuzz equivalent: hb-subset-plan-layout.cc:183-246 (_GSUBGPOS_find_duplicate_features)
func (t *layoutTable) findDuplicateFeatures(lookups map[int]int, featureIndices indexSet, vs *layoutVarState, allAxesPinned bool) map[int]int {
	dup := make(map[int]int)
	if len(featureIndices) == 0 {
		return dup
	}
	// Matching base lookups do not imply matching alternate behavior.
	variableFeatures := make(indexSet)
	if !allAxesPinned {
		variableFeatures = t.featureVariationFeatureIndices()
	}
	unique := make(map[ot.Tag][]int) // tag -> feature indices, ascending
	filtered := func(f *layoutFeature) []uint16 {
		var out []uint16
		for _, l := range f.lookups {
			if _, ok := lookups[int(l)]; ok {
				out = append(out, l)
			}
		}
		return out
	}
	for _, i := range featureIndices.sorted() {
		tag := t.featureTag(i)
		same, seen := unique[tag]
		if !seen {
			unique[tag] = []int{i}
			dup[i] = i
			continue
		}
		found := false
		f := vs.featureOf(t, i)
		fl := filtered(f)
		for _, other := range same {
			if variableFeatures[i] || variableFeatures[other] {
				continue
			}
			otherF := vs.featureOf(t, other)
			if !t.featuresHaveEqualParams(f, otherF, tag) {
				continue
			}
			ol := filtered(otherF)
			if len(fl) != len(ol) {
				continue
			}
			equal := true
			for k := range fl {
				if fl[k] != ol[k] {
					equal = false
					break
				}
			}
			if !equal {
				continue
			}
			found = true
			dup[i] = other
			break
		}
		if !found {
			unique[tag] = append(same, i)
			dup[i] = i
		}
	}
	return dup
}

// pruneLangsysContext is hb_prune_langsys_context_t.
// HarfBuzz equivalent: hb-ot-layout-common.hh:79-109
type pruneLangsysContext struct {
	scriptLangsys       map[int]indexSet
	duplicateFeatureMap map[int]int
	newFeatureIndexes   indexSet
	scriptCount         int
	langsysFeatureCount int
}

func (c *pruneLangsysContext) visitScript() bool {
	c.scriptCount++
	return c.scriptCount-1 < hbMaxScripts
}

func (c *pruneLangsysContext) visitLangsys(featureCount int) bool {
	c.langsysFeatureCount += featureCount
	return c.langsysFeatureCount < hbMaxLangsysFeatureCount
}

// compareLangSys reports whether l and o have the same required feature
// and the same features after mapping through featureIndexMap.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1000-1027 (LangSys::compare)
func compareLangSys(l, o *layoutLangSys, featureIndexMap map[int]int) bool {
	if l.reqFeatureIndex != o.reqFeatureIndex {
		return false
	}
	mapped := func(ls *layoutLangSys) []int {
		var out []int
		for _, fi := range ls.featureIndices {
			if v, ok := featureIndexMap[int(fi)]; ok {
				out = append(out, v)
			}
		}
		return out
	}
	a, b := mapped(l), mapped(o)
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// HarfBuzz equivalent: hb-ot-layout-common.hh:1029-1040 (LangSys::collect_features)
func (c *pruneLangsysContext) collectFeatures(l *layoutLangSys) {
	if !l.hasRequiredFeature() && len(l.featureIndices) == 0 {
		return
	}
	if l.hasRequiredFeature() {
		if _, ok := c.duplicateFeatureMap[int(l.reqFeatureIndex)]; ok {
			c.newFeatureIndexes[int(l.reqFeatureIndex)] = true
		}
	}
	for _, fi := range l.featureIndices {
		if _, ok := c.duplicateFeatureMap[int(fi)]; ok {
			c.newFeatureIndexes[int(fi)] = true
		}
	}
}

// HarfBuzz equivalent: hb-ot-layout-common.hh:1106-1146 (Script::prune_langsys)
func (c *pruneLangsysContext) pruneScript(s *layoutScript, scriptIndex int) {
	if s.defaultLangSys == nil && len(s.langSys) == 0 {
		return
	}
	if !c.visitScript() {
		return
	}
	active, ok := c.scriptLangsys[scriptIndex]
	if !ok {
		active = make(indexSet)
		c.scriptLangsys[scriptIndex] = active
	}
	if d := s.defaultLangSys; d != nil {
		// Only collect features from non-redundant langsys.
		if c.visitLangsys(len(d.featureIndices)) {
			c.collectFeatures(d)
		}
		for i, l := range s.langSys {
			if !c.visitLangsys(len(l.featureIndices)) {
				continue
			}
			if compareLangSys(l, d, c.duplicateFeatureMap) {
				continue
			}
			c.collectFeatures(l)
			active[i] = true
		}
		return
	}
	for i, l := range s.langSys {
		if !c.visitLangsys(len(l.featureIndices)) {
			continue
		}
		c.collectFeatures(l)
		active[i] = true
	}
}

// pruneLangsys collects the language systems to keep per script and the
// features they reference.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:5699-5714 (GSUBGPOS::prune_langsys)
func (t *layoutTable) pruneLangsys(duplicateFeatureMap map[int]int, keepScript func(ot.Tag) bool) (map[int]indexSet, indexSet) {
	c := &pruneLangsysContext{
		scriptLangsys:       make(map[int]indexSet),
		duplicateFeatureMap: duplicateFeatureMap,
		newFeatureIndexes:   make(indexSet),
	}
	for i, s := range t.scripts {
		if !keepScript(t.scriptTags[i]) {
			continue
		}
		c.pruneScript(s, i)
	}
	return c.scriptLangsys, c.newFeatureIndexes
}

// remapFeatureIndices numbers the surviving features; duplicates get the
// number of the feature they duplicate. Features a catch-all record
// restores (oldFeatures) keep their own number.
// HarfBuzz equivalent: hb-subset-plan-layout.cc:378-406 (remap_feature_indices)
func remapFeatureIndices(featureIndices indexSet, duplicateFeatureMap map[int]int, oldFeatures map[int]*layoutFeature) (mapping, mappingWithDuplicates map[int]int) {
	mapping = make(map[int]int)
	mappingWithDuplicates = make(map[int]int)
	i := 0
	for _, fi := range featureIndices.sorted() {
		// retain those features in case we need to insert a catch-all
		// record to reinstate the old features
		if _, ok := oldFeatures[fi]; ok {
			mapping[fi] = i
			mappingWithDuplicates[fi] = i
			i++
			continue
		}
		fIdx, ok := duplicateFeatureMap[fi]
		if !ok {
			fIdx = -1 // HB_MAP_VALUE_INVALID
		}
		if newIdx, ok := mapping[fIdx]; ok {
			mappingWithDuplicates[fi] = newIdx
			continue
		}
		mapping[fi] = i
		mappingWithDuplicates[fi] = i
		i++
	}
	return mapping, mappingWithDuplicates
}

// layoutPlan is the plan of one GSUB or GPOS table.
type layoutPlan struct {
	// lookups maps old to new lookup indices.
	lookups map[int]int
	// features maps old to new feature indices, without duplicates.
	features map[int]int
	// featuresWithDuplicates also maps duplicate features to the index of
	// the feature they duplicate.
	featuresWithDuplicates map[int]int
	// langsys holds, per old script index, the old indices of the
	// LangSys records to keep (the default LangSys is not listed).
	langsys map[int]indexSet
	// vars are the FeatureVariations members.
	vars *layoutVarState
}

// closureGlyphsLookupsFeatures computes the lookups, features and
// language systems of t to keep; for GSUB it also adds the glyphs reachable
// through substitution to glyphs.
// HarfBuzz equivalent: hb-subset-plan-layout.cc:285-335 (_closure_glyphs_lookups_features)
func (p *Plan) closureGlyphsLookupsFeatures(t *layoutTable, glyphs map[ot.GlyphID]bool) *layoutPlan {
	vs := &layoutVarState{
		substitutes: make(map[int]*layoutFeature),
		catchAll:    make(indexSet),
		oldFeatures: make(map[int]*layoutFeature),
	}
	if len(p.userAxesLocation) > 0 {
		vs.recordCondIdxMap = make(map[int]indexSet)
	}
	lookupIndices, featureIndices := p.collectLayoutIndices(t, vs)

	if t.tag == ot.TagGSUB && p.input.Flags&FlagNoLayoutClosure == 0 {
		p.lookupsSubstituteClosure(lookupIndices, glyphs)
	}
	t.closureLookups(glyphs, lookupIndices)
	lp := &layoutPlan{lookups: remapIndexes(lookupIndices), vars: vs}

	t.pruneFeatures(lp.lookups, vs, featureIndices)
	duplicateFeatureMap := t.findDuplicateFeatures(lp.lookups, featureIndices, vs, p.allAxesPinned)

	lp.langsys, featureIndices = t.pruneLangsys(duplicateFeatureMap, p.input.ShouldKeepScript)
	lp.features, lp.featuresWithDuplicates = remapFeatureIndices(featureIndices, duplicateFeatureMap, vs.oldFeatures)

	// Populate alternate parameter tags after deduplication. Before this
	// point the map contains only catch-all features and also controls
	// their retention.
	// HarfBuzz equivalent: hb-subset-plan-layout.cc:450-460
	if t.fv.recordCount() > 0 {
		for fi := range lp.featuresWithDuplicates {
			vs.oldFeatures[fi] = t.feature(fi)
		}
	}
	return lp
}

// layoutPopulateGidsToRetain runs the layout closure for GSUB and GPOS on
// glyphSetGSUB.
// HarfBuzz equivalent: hb-subset-plan-layout.cc:355-384 (layout_populate_gids_to_retain)
func (p *Plan) layoutPopulateGidsToRetain() {
	if !p.shouldDropTable(ot.TagGSUB) && p.gsubTable != nil {
		p.gsubPlan = p.closureGlyphsLookupsFeatures(p.gsubTable, p.glyphSetGSUB)
	}
	if !p.shouldDropTable(ot.TagGPOS) && p.gposTable != nil {
		p.gposPlan = p.closureGlyphsLookupsFeatures(p.gposTable, p.glyphSetGSUB)
	}
}

// shouldDropTable is drop_tables->has (tag) for the layout tables.
func (p *Plan) shouldDropTable(tag ot.Tag) bool {
	if p.input.Flags&FlagDropLayoutTables != 0 &&
		(tag == ot.TagGSUB || tag == ot.TagGPOS || tag == ot.TagGDEF) {
		return true
	}
	return p.input.ShouldDropTable(tag)
}

// remapUsedMarkSets numbers the GDEF mark glyph sets that intersect
// glyphSetGSUB.
// HarfBuzz equivalent: hb-subset-plan-layout.cc:39-55 (remap_used_mark_sets)
// and OT/Layout/GDEF/GDEF.hh:445-457 (MarkGlyphSetsFormat1::collect_used_mark_sets)
func (p *Plan) remapUsedMarkSets() {
	p.usedMarkSetsMap = make(map[int]int)
	if p.gdef == nil || !p.gdef.HasMarkGlyphSets() {
		return
	}
	used := make(indexSet)
	for i := 0; i < p.gdef.MarkGlyphSetCount(); i++ {
		if coverageIntersects(p.gdef.MarkGlyphSetCoverage(i), p.glyphSetGSUB) {
			used[i] = true
		}
	}
	p.usedMarkSetsMap = remapIndexes(used)
}

// --- Glyph closure (GSUB) ---

// closureContext is hb_closure_context_t.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:68-200
type closureContext struct {
	gsub             *ot.GSUB
	numGlyphs        int
	glyphs           map[ot.GlyphID]bool
	glyphsSorted     *sortedSet // glyphs in order, nil when stale
	output           map[ot.GlyphID]bool
	activeGlyphs     []map[ot.GlyphID]bool // active_glyphs_stack
	nestingLevelLeft int
	doneCount        map[int]int
	doneSet          map[int]map[ot.GlyphID]bool
	lookupCount      int
}

// sortedGlyphSet returns glyphs as a sortedSet; glyphs only changes in
// flush.
func (c *closureContext) sortedGlyphSet() *sortedSet {
	if c.glyphsSorted == nil {
		c.glyphsSorted = newSortedSet(c.glyphs)
	}
	return c.glyphsSorted
}

func (c *closureContext) lookupLimitExceeded() bool {
	return c.lookupCount > hbMaxLookupVisitCount
}

// parentActiveGlyphs is the top of the active glyphs stack, or glyphs.
func (c *closureContext) parentActiveGlyphs() map[ot.GlyphID]bool {
	if len(c.activeGlyphs) == 0 {
		return c.glyphs
	}
	return c.activeGlyphs[len(c.activeGlyphs)-1]
}

// pushActiveGlyphs is push_cur_active_glyphs with the new entry filled in.
// HarfBuzz fills the entry after the push from previous_parent_active_glyphs,
// the entry below the new top; callers here read parentActiveGlyphs before
// the push instead, which is the same set.
func (c *closureContext) pushActiveGlyphs(glyphs map[ot.GlyphID]bool) {
	c.activeGlyphs = append(c.activeGlyphs, glyphs)
}

// popActiveGlyphs is pop_cur_done_glyphs.
func (c *closureContext) popActiveGlyphs() {
	if len(c.activeGlyphs) > 0 {
		c.activeGlyphs = c.activeGlyphs[:len(c.activeGlyphs)-1]
	}
}

// recurse closes over a lookup referenced by a context rule.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:74-82 (hb_closure_context_t::recurse),
// OT/Layout/GSUB/SubstLookup.hh:199-212 (dispatch_closure_recurse_func),
// hb-ot-layout-gsub-table.hh:53-59 (closure_glyphs_recurse_func)
func (c *closureContext) recurse(lookupIndex int, coveredSeqIndices map[int]bool, seqIndex, endIndex int) {
	if c.nestingLevelLeft == 0 {
		return
	}
	c.nestingLevelLeft--
	if c.shouldVisitLookup(lookupIndex) {
		if lookup := c.gsub.GetLookup(lookupIndex); lookup != nil {
			subtables := lookup.Subtables()
			for _, st := range subtables {
				if gsubSubtableMayHaveNon1to1(st) {
					for i := seqIndex; i <= endIndex; i++ {
						coveredSeqIndices[i] = true
					}
					break
				}
			}
			for _, st := range subtables {
				c.subtableClosure(st)
			}
		}
		// No flush here: a recursive lookup can keep growing the glyph
		// set; the outer loop retries up to hbClosureMaxStages times.
	}
	c.nestingLevelLeft++
}

func (c *closureContext) shouldVisitLookup(lookupIndex int) bool {
	c.lookupCount++
	if c.lookupCount-1 > hbMaxLookupVisitCount {
		return false
	}
	return !c.isLookupDone(lookupIndex)
}

// isLookupDone reports whether the lookup was already visited with the
// current glyphs.
func (c *closureContext) isLookupDone(lookupIndex int) bool {
	pop := len(c.glyphs)
	if n, ok := c.doneCount[lookupIndex]; !ok || n != pop {
		c.doneCount[lookupIndex] = pop
		c.doneSet[lookupIndex] = make(map[ot.GlyphID]bool)
	}
	covered := c.doneSet[lookupIndex]
	parent := c.parentActiveGlyphs()
	subset := true
	for g := range parent {
		if !covered[g] {
			subset = false
			break
		}
	}
	if subset {
		return true
	}
	for g := range parent {
		covered[g] = true
	}
	return false
}

// flush moves the output of a lookup into the glyph set.
func (c *closureContext) flush() {
	for g := range c.output {
		if int(g) < c.numGlyphs {
			c.glyphs[g] = true
		}
	}
	c.output = make(map[ot.GlyphID]bool)
	c.glyphsSorted = nil
	c.activeGlyphs = nil
}

// lookupClosure is SubstLookup::closure.
// HarfBuzz equivalent: OT/Layout/GSUB/SubstLookup.hh:51-62
func (c *closureContext) lookupClosure(lookupIndex int) {
	if !c.shouldVisitLookup(lookupIndex) {
		return
	}
	lookup := c.gsub.GetLookup(lookupIndex)
	if lookup != nil {
		for _, st := range lookup.Subtables() {
			c.subtableClosure(st)
		}
	}
	c.flush()
}

// subtableClosure dispatches closure to a GSUB subtable.
func (c *closureContext) subtableClosure(st ot.GSUBSubtable) {
	active := c.parentActiveGlyphs()
	switch s := st.(type) {
	case *ot.SingleSubst:
		cov := s.Coverage()
		if cov == nil {
			return
		}
		if s.Format() == 1 {
			// HarfBuzz equivalent: OT/Layout/GSUB/SingleSubstFormat1.hh (closure)
			const mask = 0xFFFF
			d := int(s.Delta())
			covGlyphs := cov.Glyphs()
			if len(covGlyphs) >= mask {
				return
			}
			var intersection []ot.GlyphID
			for _, g := range covGlyphs {
				if active[g] {
					intersection = append(intersection, g)
				}
			}
			if len(intersection) == 0 {
				return
			}
			sort.Slice(intersection, func(i, j int) bool { return intersection[i] < intersection[j] })
			intersection = dedupGlyphs(intersection)
			minBefore := int(intersection[0])
			maxBefore := int(intersection[len(intersection)-1])
			minAfter := (minBefore + d) & mask
			maxAfter := (maxBefore + d) & mask
			// Refuse to close over a mapping of a glyph range onto an
			// overlapping range (degenerate fonts).
			if len(intersection) == maxBefore-minBefore+1 &&
				((minBefore <= minAfter && minAfter <= maxBefore) ||
					(minBefore <= maxAfter && maxAfter <= maxBefore)) {
				return
			}
			for _, g := range intersection {
				c.output[ot.GlyphID((int(g)+d)&mask)] = true
			}
			return
		}
		// HarfBuzz equivalent: OT/Layout/GSUB/SingleSubstFormat2.hh (closure)
		subs := s.Substitutes()
		for i, g := range cov.Glyphs() {
			if i < len(subs) && active[g] {
				c.output[subs[i]] = true
			}
		}

	case *ot.MultipleSubst:
		// HarfBuzz equivalent: OT/Layout/GSUB/MultipleSubstFormat1.hh, Sequence.hh (closure)
		cov := s.Coverage()
		if cov == nil {
			return
		}
		seqs := s.Sequences()
		for i, g := range cov.Glyphs() {
			if i < len(seqs) && active[g] {
				for _, out := range seqs[i] {
					c.output[out] = true
				}
			}
		}

	case *ot.AlternateSubst:
		// HarfBuzz equivalent: OT/Layout/GSUB/AlternateSubstFormat1.hh, AlternateSet.hh (closure)
		cov := s.Coverage()
		if cov == nil {
			return
		}
		sets := s.AlternateSets()
		for i, g := range cov.Glyphs() {
			if i < len(sets) && active[g] {
				for _, out := range sets[i] {
					c.output[out] = true
				}
			}
		}

	case *ot.LigatureSubst:
		// HarfBuzz equivalent: OT/Layout/GSUB/LigatureSubstFormat1.hh, LigatureSet.hh,
		// Ligature.hh (closure)
		cov := s.Coverage()
		if cov == nil {
			return
		}
		sets := s.LigatureSets()
		for i, g := range cov.Glyphs() {
			if i >= len(sets) || !active[g] {
				continue
			}
			for _, lig := range sets[i] {
				if allGlyphsIn(lig.Components, c.glyphs) {
					c.output[lig.LigGlyph] = true
				}
			}
		}

	case *ot.ReverseChainSingleSubst:
		// HarfBuzz equivalent: OT/Layout/GSUB/ReverseChainSingleSubstFormat1.hh (closure)
		if !reverseChainIntersects(s, c.glyphs) {
			return
		}
		subs := s.Substitutes()
		for i, g := range s.Coverage().Glyphs() {
			if i < len(subs) && active[g] {
				c.output[subs[i]] = true
			}
		}

	case *ot.ContextSubst:
		c.contextClosure(newContextView(s.ContextSubtable()))

	case *ot.ChainContextSubst:
		c.contextClosure(newContextView(s.ContextSubtable()))
	}
}

// lookupsSubstituteClosure adds all glyphs reachable through the given
// GSUB lookups to glyphs.
// HarfBuzz equivalent: hb-ot-layout.cc:1616-1645 (hb_ot_layout_lookups_substitute_closure)
func (p *Plan) lookupsSubstituteClosure(lookups indexSet, glyphs map[ot.GlyphID]bool) {
	if p.gsub == nil {
		return
	}
	c := &closureContext{
		gsub:             p.gsub,
		numGlyphs:        p.source.NumGlyphs(),
		glyphs:           glyphs,
		output:           make(map[ot.GlyphID]bool),
		nestingLevelLeft: hbMaxNestingLevel,
		doneCount:        make(map[int]int),
		doneSet:          make(map[int]map[ot.GlyphID]bool),
	}
	order := lookups.sorted()
	iteration := 0
	for {
		c.lookupCount = 0
		before := len(glyphs)
		for _, li := range order {
			c.lookupClosure(li)
		}
		more := iteration <= hbClosureMaxStages && before != len(glyphs)
		iteration++
		if !more {
			break
		}
	}
}

// --- intersects ---

func dedupGlyphs(sorted []ot.GlyphID) []ot.GlyphID {
	out := sorted[:0]
	for i, g := range sorted {
		if i == 0 || g != sorted[i-1] {
			out = append(out, g)
		}
	}
	return out
}

func allGlyphsIn(gids []ot.GlyphID, glyphs map[ot.GlyphID]bool) bool {
	for _, g := range gids {
		if !glyphs[g] {
			return false
		}
	}
	return true
}

// coverageIntersects is Coverage::intersects.
func coverageIntersects(cov *ot.Coverage, glyphs map[ot.GlyphID]bool) bool {
	if cov == nil {
		return false
	}
	for g := range glyphs {
		if cov.GetCoverage(g) != ot.NotCovered {
			return true
		}
	}
	return false
}

// classDefIntersects is ClassDef::intersects: a glyph of the set has a
// class other than 0.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1631 (ClassDefFormat1_3::intersects),
// :1898 (ClassDefFormat2_4::intersects)
func classDefIntersects(cd *ot.ClassDef, glyphs map[ot.GlyphID]bool) bool {
	if cd == nil {
		return false
	}
	for g := range glyphs {
		if cd.GetClass(g) != 0 {
			return true
		}
	}
	return false
}

// HarfBuzz equivalent: OT/Layout/GSUB/ReverseChainSingleSubstFormat1.hh (intersects)
func reverseChainIntersects(s *ot.ReverseChainSingleSubst, glyphs map[ot.GlyphID]bool) bool {
	if !coverageIntersects(s.Coverage(), glyphs) {
		return false
	}
	for _, c := range s.BacktrackCoverages() {
		if !coverageIntersects(c, glyphs) {
			return false
		}
	}
	for _, c := range s.LookaheadCoverages() {
		if !coverageIntersects(c, glyphs) {
			return false
		}
	}
	return true
}

// gsubLookupIntersects is SubstLookup::intersects: any subtable intersects.
// HarfBuzz equivalent: OT/Layout/GSUB/SubstLookup.hh:45-49
func gsubLookupIntersects(gsub *ot.GSUB) func(int, map[ot.GlyphID]bool) bool {
	return func(lookupIndex int, glyphs map[ot.GlyphID]bool) bool {
		lookup := gsub.GetLookup(lookupIndex)
		if lookup == nil {
			return false
		}
		for _, st := range lookup.Subtables() {
			if gsubSubtableIntersects(st, glyphs) {
				return true
			}
		}
		return false
	}
}

// gsubSubtableIntersects is the intersects() of a GSUB subtable.
// HarfBuzz equivalent: intersects() in OT/Layout/GSUB/*.hh
func gsubSubtableIntersects(st ot.GSUBSubtable, glyphs map[ot.GlyphID]bool) bool {
	switch s := st.(type) {
	case *ot.SingleSubst:
		return coverageIntersects(s.Coverage(), glyphs)
	case *ot.MultipleSubst:
		return coverageIntersects(s.Coverage(), glyphs)
	case *ot.AlternateSubst:
		return coverageIntersects(s.Coverage(), glyphs)
	case *ot.LigatureSubst:
		// HarfBuzz equivalent: LigatureSubstFormat1::intersects
		cov := s.Coverage()
		if cov == nil {
			return false
		}
		sets := s.LigatureSets()
		for i, g := range cov.Glyphs() {
			if i >= len(sets) || !glyphs[g] {
				continue
			}
			for _, lig := range sets[i] {
				if allGlyphsIn(lig.Components, glyphs) {
					return true
				}
			}
		}
		return false
	case *ot.ReverseChainSingleSubst:
		return reverseChainIntersects(s, glyphs)
	case *ot.ContextSubst:
		return newContextView(s.ContextSubtable()).intersects(glyphs)
	case *ot.ChainContextSubst:
		return newContextView(s.ContextSubtable()).intersects(glyphs)
	}
	return false
}

// gposLookupIntersects is PosLookup::intersects.
// HarfBuzz equivalent: OT/Layout/GPOS/PosLookup.hh
func gposLookupIntersects(gpos *ot.GPOS) func(int, map[ot.GlyphID]bool) bool {
	return func(lookupIndex int, glyphs map[ot.GlyphID]bool) bool {
		lookup := gpos.GetLookup(lookupIndex)
		if lookup == nil {
			return false
		}
		for _, st := range lookup.Subtables() {
			if gposSubtableIntersects(st, glyphs) {
				return true
			}
		}
		return false
	}
}

// gposSubtableIntersects is the intersects() of a GPOS subtable.
// HarfBuzz equivalent: intersects() in OT/Layout/GPOS/*.hh
func gposSubtableIntersects(st ot.GPOSSubtable, glyphs map[ot.GlyphID]bool) bool {
	switch s := st.(type) {
	case *ot.SinglePos:
		return coverageIntersects(s.Coverage(), glyphs)
	case *ot.PairPos:
		if s.Format() == 1 {
			// HarfBuzz equivalent: PairPosFormat1::intersects, PairSet::intersects
			cov := s.Coverage()
			if cov == nil {
				return false
			}
			sets := s.PairSets()
			for i, g := range cov.Glyphs() {
				if i >= len(sets) || !glyphs[g] {
					continue
				}
				for _, rec := range sets[i] {
					if glyphs[rec.SecondGlyph] {
						return true
					}
				}
			}
			return false
		}
		// HarfBuzz equivalent: PairPosFormat2::intersects
		return coverageIntersects(s.Coverage(), glyphs) && classDefIntersects(s.ClassDef2(), glyphs)
	case *ot.CursivePos:
		return coverageIntersects(s.Coverage(), glyphs)
	case *ot.MarkBasePos:
		return coverageIntersects(s.MarkCoverage(), glyphs) && coverageIntersects(s.BaseCoverage(), glyphs)
	case *ot.MarkLigPos:
		return coverageIntersects(s.MarkCoverage(), glyphs) && coverageIntersects(s.LigatureCoverage(), glyphs)
	case *ot.MarkMarkPos:
		return coverageIntersects(s.Mark1Coverage(), glyphs) && coverageIntersects(s.Mark2Coverage(), glyphs)
	case *ot.ContextPos:
		return newContextView(s.ContextSubtable()).intersects(glyphs)
	case *ot.ChainContextPos:
		return newContextView(s.ContextSubtable()).intersects(glyphs)
	}
	return false
}
