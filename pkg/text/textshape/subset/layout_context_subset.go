package subset

// Subsetting of Context and ChainContext subtables (GSUB 5/6, GPOS 7/8).
//
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1796-1840 (LookupRecord,
// serialize_lookuprecord_array), :2592-2653 (Rule::serialize/subset),
// :2848-2890 (RuleSet::subset), :3027 (ContextFormat1_4::subset), :3287
// (ContextFormat2_5::subset), :3491 (ContextFormat3::subset), :4039-4136
// (ChainRule), :4345-4393 (ChainRuleSet), :4529, :4824, :5109
// (ChainContextFormat1_4/2_5/3::subset).

import (
	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// contextSubsetter holds the state shared by the subset functions of one
// context subtable.
type contextSubsetter struct {
	p         *Plan
	v         *contextView
	chain     bool
	lookupMap map[int]int
}

// subsetContextSubtable subsets a context subtable; nil means it is
// dropped. lookupMap is gsub_lookups or gpos_lookups of the plan.
func (p *Plan) subsetContextSubtable(cs *ot.ContextSubtable, chain bool, lookupMap map[int]int) *otObj {
	c := &contextSubsetter{p: p, v: newContextView(cs), chain: chain, lookupMap: lookupMap}
	switch cs.Format {
	case 1:
		return c.subsetFormat1()
	case 2:
		return c.subsetFormat2()
	case 3:
		if chain {
			return c.subsetChainFormat3()
		}
		return c.subsetContextFormat3()
	}
	return nil
}

// serializeLookupRecords appends the lookup records whose lookup is
// retained, with remapped lookup indices, and returns their number.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1798-1808 (LookupRecord::serialize),
// :1822-1838 (serialize_lookuprecord_array)
func (c *contextSubsetter) serializeLookupRecords(o *otObj, records []ot.LookupRecord) int {
	count := 0
	for _, r := range records {
		newIndex, ok := c.lookupMap[int(r.LookupIndex)]
		if !ok {
			continue
		}
		o.u16(r.SequenceIndex)
		o.u16(uint16(newIndex))
		count++
	}
	return count
}

// valueMap maps the values of a rule part; ok is false for a value that
// is not retained.
type valueMap func(uint16) (uint16, bool)

func allMapped(values []uint16, m valueMap) bool {
	for _, v := range values {
		if _, ok := m(v); !ok {
			return false
		}
	}
	return true
}

func (c *contextSubsetter) glyphValueMap(v uint16) (uint16, bool) {
	ng, ok := c.p.glyphMap[ot.GlyphID(v)]
	return uint16(ng), ok
}

func classValueMap(m classMap) valueMap {
	return func(v uint16) (uint16, bool) {
		nv, ok := m[v]
		return nv, ok
	}
}

// subsetRule writes a Rule (Context) or ChainRule (ChainContext); nil
// means the rule is dropped. Without class maps (format 1) the values are
// glyphs.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2592-2627 (Rule::serialize/subset),
// :4039-4108 (ChainRule::serialize/subset)
func (c *contextSubsetter) subsetRule(r *contextRule, klass *[3]valueMap) *otObj {
	o := &otObj{}
	if !c.chain {
		mapping := c.glyphValueMap
		if klass != nil {
			mapping = klass[partInput]
		}
		// Rule::subset fails for inputCount 0; the parsed rule cannot
		// express that, its input is always inputCount-1 values.
		if !allMapped(r.input, mapping) {
			return nil
		}
		o.u16(uint16(r.inputCount()))
		countPos := len(o.data) // lookupCount
		o.u16(0)
		for _, v := range r.input {
			nv, _ := mapping(v)
			o.u16(nv)
		}
		o.setU16(countPos, uint16(c.serializeLookupRecords(o, r.lookupRecords)))
		return o
	}

	var maps [3]valueMap
	if klass == nil {
		// Format 1: the glyphs must be in glyphset_gsub, the mapping is
		// glyph_map.
		inGlyphSet := func(values []uint16) bool {
			for _, v := range values {
				if !c.p.glyphSetGSUB[ot.GlyphID(v)] {
					return false
				}
			}
			return true
		}
		if !inGlyphSet(r.backtrack) || !inGlyphSet(r.input) || !inGlyphSet(r.lookahead) {
			return nil
		}
		maps = [3]valueMap{c.glyphValueMap, c.glyphValueMap, c.glyphValueMap}
	} else {
		maps = *klass
		if !allMapped(r.backtrack, maps[partBacktrack]) ||
			!allMapped(r.input, maps[partInput]) ||
			!allMapped(r.lookahead, maps[partLookahead]) {
			return nil
		}
	}
	writeArray := func(values []uint16, count int, m valueMap) {
		o.u16(uint16(count))
		for _, v := range values {
			nv, _ := m(v)
			o.u16(nv)
		}
	}
	writeArray(r.backtrack, len(r.backtrack), maps[partBacktrack])
	writeArray(r.input, r.inputCount(), maps[partInput])
	writeArray(r.lookahead, len(r.lookahead), maps[partLookahead])
	countPos := len(o.data)
	o.u16(0)
	o.setU16(countPos, uint16(c.serializeLookupRecords(o, r.lookupRecords)))
	return o
}

// subsetRuleSet writes a RuleSet or ChainRuleSet with the rules that
// survive; nil means no rule is left.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2848-2890 (RuleSet::subset),
// :4345-4378 (ChainRuleSet::subset)
func (c *contextSubsetter) subsetRuleSet(rs []contextRule, klass *[3]valueMap) *otObj {
	var rules []*otObj
	for i := range rs {
		if o := c.subsetRule(&rs[i], klass); o != nil {
			rules = append(rules, o)
		}
	}
	if len(rules) == 0 {
		return nil
	}
	o := &otObj{}
	o.u16(uint16(len(rules)))
	for _, r := range rules {
		o.offset(r)
	}
	return o
}

// subsetFormat1 subsets ContextFormat1 or ChainContextFormat1.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:3027-3045 (ContextFormat1_4::subset),
// :4529-4550 (ChainContextFormat1_4::subset)
func (c *contextSubsetter) subsetFormat1() *otObj {
	var ruleSets []*otObj
	var newCoverage []ot.GlyphID
	for i, g := range coverageGlyphs(c.v.Coverage) {
		if i >= len(c.v.ruleSets) {
			break
		}
		if !c.p.glyphSetGSUB[g] {
			continue
		}
		rs := c.subsetRuleSet(c.v.ruleSets[i], nil)
		if rs == nil {
			continue
		}
		ruleSets = append(ruleSets, rs)
		newCoverage = append(newCoverage, c.p.glyphMap[g])
	}
	if len(newCoverage) == 0 {
		return nil
	}
	o := &otObj{}
	o.u16(1)
	o.offset(serializeCoverage(newCoverage))
	o.u16(uint16(len(ruleSets)))
	for _, rs := range ruleSets {
		o.offset(rs)
	}
	return o
}

// subsetClassDefOrNull is OffsetTo<ClassDef>::serialize_subset: a null
// ClassDef stays null and maps no class.
func (c *contextSubsetter) subsetClassDefOrNull(cd *ot.ClassDef) (*otObj, classMap) {
	if cd.Format() == 0 {
		return nil, classMap{}
	}
	// ClassDef::subset with keep_empty_table and use_class_zero.
	return c.p.subsetClassDef(cd, true, nil)
}

// subsetFormat2 subsets ContextFormat2 or ChainContextFormat2.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:3287-3341 (ContextFormat2_5::subset),
// :4824-4889 (ChainContextFormat2_5::subset)
func (c *contextSubsetter) subsetFormat2() *otObj {
	coverage, ok := c.p.subsetCoverage(c.v.Coverage)
	if !ok {
		if !c.chain {
			return nil
		}
		// ChainContext ignores the result and writes a null offset.
		coverage = nil
	}

	var classDefs [3]*otObj
	var klassMaps [3]classMap
	if c.chain {
		classDefs[partBacktrack], klassMaps[partBacktrack] = c.subsetClassDefOrNull(c.v.BacktrackClassDef)
		classDefs[partInput], klassMaps[partInput] = c.subsetClassDefOrNull(c.v.InputClassDef)
		classDefs[partLookahead], klassMaps[partLookahead] = c.subsetClassDefOrNull(c.v.LookaheadClassDef)
	} else {
		classDefs[partInput], klassMaps[partInput] = c.subsetClassDefOrNull(c.v.InputClassDef)
	}
	klass := [3]valueMap{
		classValueMap(klassMaps[partBacktrack]),
		classValueMap(klassMaps[partInput]),
		classValueMap(klassMaps[partLookahead]),
	}

	retained := newSortedSet(intersectSet(c.v.Coverage, c.p.glyphSetGSUB))
	coverageGlyphClasses := classDefIntersectedClasses(c.v.InputClassDef, retained)

	var ruleSets []*otObj // nil entries are null offsets
	nonZeroIndex := -1
	index := 0
	for k, rs := range c.v.ruleSets {
		if _, ok := klassMaps[partInput][uint16(k)]; !ok {
			continue
		}
		var o *otObj
		if coverageGlyphClasses[uint16(k)] {
			o = c.subsetRuleSet(rs, &klass)
		}
		ruleSets = append(ruleSets, o)
		if o != nil {
			nonZeroIndex = index
		}
		index++
	}
	if nonZeroIndex == -1 {
		return nil
	}
	// Prune empty trailing ruleSets.
	ruleSets = ruleSets[:nonZeroIndex+1]

	o := &otObj{}
	o.u16(2)
	o.offset(coverage)
	if c.chain {
		o.offset(classDefs[partBacktrack])
		o.offset(classDefs[partInput])
		o.offset(classDefs[partLookahead])
	} else {
		o.offset(classDefs[partInput])
	}
	o.u16(uint16(len(ruleSets)))
	for _, rs := range ruleSets {
		o.offset(rs)
	}
	return o
}

// subsetContextFormat3 subsets ContextFormat3: every coverage must keep a
// glyph.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:3491-3517 (ContextFormat3::subset)
func (c *contextSubsetter) subsetContextFormat3() *otObj {
	o := &otObj{}
	o.u16(3)
	o.u16(uint16(len(c.v.InputCoverages)))
	countPos := len(o.data)
	o.u16(0)
	for _, cov := range c.v.InputCoverages {
		sub, ok := c.p.subsetCoverage(cov)
		if !ok {
			return nil
		}
		o.offset(sub)
	}
	o.setU16(countPos, uint16(c.serializeLookupRecords(o, c.v.LookupRecords)))
	return o
}

// subsetChainFormat3 subsets ChainContextFormat3: every coverage must keep
// a glyph.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:5091-5139
// (ChainContextFormat3::serialize_coverage_offsets, subset)
func (c *contextSubsetter) subsetChainFormat3() *otObj {
	o := &otObj{}
	o.u16(3)
	for _, covs := range [][]*ot.Coverage{c.v.BacktrackCoverages, c.v.InputCoverages, c.v.LookaheadCoverages} {
		o.u16(uint16(len(covs)))
		for _, cov := range covs {
			sub, ok := c.p.subsetCoverage(cov)
			if !ok {
				return nil
			}
			o.offset(sub)
		}
	}
	countPos := len(o.data)
	o.u16(0)
	o.setU16(countPos, uint16(c.serializeLookupRecords(o, c.v.LookupRecords)))
	return o
}
