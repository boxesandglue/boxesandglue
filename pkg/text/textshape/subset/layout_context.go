package subset

// Context and ChainContext lookups (GSUB 5/6, GPOS 7/8) in the plan phase:
// intersects, the GSUB glyph closure with its recursion into nested
// lookups, and closure_lookups.
//
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1240-1360 (intersect
// helpers), :1842-1912 (context_closure_recurse_lookups), :2284-3580
// (Context), :3580-5205 (ChainContext). HarfBuzz has separate Context and
// ChainContext templates; for intersects, closure and closure_lookups they
// only differ in the missing backtrack and lookahead, so both run through
// one view here (ot.ContextSubtable).

import (
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// hbMaxNestingLevel is HB_MAX_NESTING_LEVEL.
// HarfBuzz equivalent: hb-limits.hh:52
const hbMaxNestingLevel = 64

// hbSetValueInvalid is HB_SET_VALUE_INVALID, the start value of
// hb_set_t::next.
const hbSetValueInvalid = 0xFFFFFFFF

// gsubContextSubtable returns the context view of a GSUB 5/6 subtable, nil
// for other types.
func gsubContextSubtable(st ot.GSUBSubtable) *ot.ContextSubtable {
	switch s := st.(type) {
	case *ot.ContextSubst:
		return s.ContextSubtable()
	case *ot.ChainContextSubst:
		return s.ContextSubtable()
	}
	return nil
}

// gposContextSubtable returns the context view of a GPOS 7/8 subtable, nil
// for other types.
func gposContextSubtable(st ot.GPOSSubtable) *ot.ContextSubtable {
	switch s := st.(type) {
	case *ot.ContextPos:
		return s.ContextSubtable()
	case *ot.ChainContextPos:
		return s.ContextSubtable()
	}
	return nil
}

// --- Sets ---

// sortedSet is a glyph set with its members in ascending order, for the
// hb_set_t::next walks of the ClassDef helpers.
type sortedSet struct {
	m map[ot.GlyphID]bool
	s []ot.GlyphID
}

func newSortedSet(m map[ot.GlyphID]bool) *sortedSet {
	return &sortedSet{m: m, s: sortedGlyphs(m)}
}

// next is hb_set_t::next: the smallest member greater than g, where
// hbSetValueInvalid starts at the minimum.
func (s *sortedSet) next(g uint32) (uint32, bool) {
	i := 0
	if g != hbSetValueInvalid {
		i = sort.Search(len(s.s), func(i int) bool { return uint32(s.s[i]) > g })
	}
	if i >= len(s.s) {
		return hbSetValueInvalid, false
	}
	return uint32(s.s[i]), true
}

// intersectSet returns the glyphs of cov that are in glyphs.
// HarfBuzz equivalent: OT/Layout/Common/Coverage.hh:265 (Coverage::intersect_set)
func intersectSet(cov *ot.Coverage, glyphs map[ot.GlyphID]bool) map[ot.GlyphID]bool {
	out := make(map[ot.GlyphID]bool)
	if cov == nil {
		return out
	}
	for g := range glyphs {
		if cov.GetCoverage(g) != ot.NotCovered {
			out[g] = true
		}
	}
	return out
}

func copyGlyphSet(m map[ot.GlyphID]bool) map[ot.GlyphID]bool {
	out := make(map[ot.GlyphID]bool, len(m))
	for g := range m {
		out[g] = true
	}
	return out
}

// --- ClassDef helpers ---

// classDefIntersectsClass reports whether a glyph of glyphs has class
// klass. Class 0 matches glyphs that are not listed.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1640-1660 (ClassDefFormat1_3::intersects_class),
// :1911-1942 (ClassDefFormat2_4::intersects_class), :2226 (ClassDef::intersects_class)
func classDefIntersectsClass(cd *ot.ClassDef, glyphs *sortedSet, klass uint16) bool {
	switch cd.Format() {
	case 1:
		start := uint32(cd.StartGlyph())
		values := cd.ClassValues()
		if klass == 0 {
			// Match if there's any glyph that is not listed!
			g, ok := glyphs.next(hbSetValueInvalid)
			if !ok {
				return false
			}
			if g < start {
				return true
			}
			if _, ok := glyphs.next(start + uint32(len(values)) - 1); ok {
				return true
			}
		}
		for i, v := range values {
			if v == klass && glyphs.m[ot.GlyphID(start+uint32(i))] {
				return true
			}
		}
		return false
	case 2:
		n := cd.RangeCount()
		if klass == 0 {
			// Match if there's any glyph that is not listed! The loop
			// compares the ranges against a separate iterator `it` that only
			// advances on a match, as in HarfBuzz.
			g := uint32(hbSetValueInvalid)
			last := uint32(hbSetValueInvalid)
			it := 0
			for i := 0; i < n; i++ {
				itFirst := uint32(0)
				if it < n {
					f, _, _ := cd.Range(it)
					itFirst = uint32(f)
				}
				if itFirst == last+1 {
					it++
					continue
				}
				var ok bool
				if g, ok = glyphs.next(g); !ok {
					break
				}
				first, rlast, _ := cd.Range(i)
				if g < uint32(first) {
					return true
				}
				g = uint32(rlast)
				last = g
			}
			if g != hbSetValueInvalid {
				if _, ok := glyphs.next(g); ok {
					return true
				}
			}
		}
		for i := 0; i < n; i++ {
			first, last, class := cd.Range(i)
			if class == klass && rangeIntersects(first, last, glyphs) {
				return true
			}
		}
		return false
	}
	return false
}

// rangeIntersects is RangeRecord::intersects.
func rangeIntersects(first, last ot.GlyphID, glyphs *sortedSet) bool {
	if first == 0 {
		return len(glyphs.s) > 0 && glyphs.s[0] <= last
	}
	g, ok := glyphs.next(uint32(first) - 1)
	return ok && g <= uint32(last)
}

// classDefIntersectedClassGlyphs adds the glyphs of glyphs with class
// klass to out. For class 0 these are the glyphs outside the listed
// glyphs or ranges.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1662-1693 (ClassDefFormat1_3::intersected_class_glyphs),
// :1944-1990 (ClassDefFormat2_4::intersected_class_glyphs)
func classDefIntersectedClassGlyphs(cd *ot.ClassDef, glyphs *sortedSet, klass uint16, out map[ot.GlyphID]bool) {
	switch cd.Format() {
	case 1:
		start := uint32(cd.StartGlyph())
		values := cd.ClassValues()
		if klass == 0 {
			for _, g := range glyphs.s {
				if uint32(g) >= start {
					break
				}
				out[g] = true
			}
			for g, ok := glyphs.next(start + uint32(len(values)) - 1); ok; g, ok = glyphs.next(g) {
				out[ot.GlyphID(g)] = true
			}
			return
		}
		for i, v := range values {
			if v == klass && glyphs.m[ot.GlyphID(start+uint32(i))] {
				out[ot.GlyphID(start+uint32(i))] = true
			}
		}
	case 2:
		n := cd.RangeCount()
		if klass == 0 {
			g := uint32(hbSetValueInvalid)
			var ok bool
			for i := 0; i < n; i++ {
				if g, ok = glyphs.next(g); !ok {
					return
				}
				first, last, _ := cd.Range(i)
				for g < uint32(first) {
					out[ot.GlyphID(g)] = true
					if g, ok = glyphs.next(g); !ok {
						return
					}
				}
				g = uint32(last)
			}
			for g, ok = glyphs.next(g); ok; g, ok = glyphs.next(g) {
				out[ot.GlyphID(g)] = true
			}
			return
		}
		// Both HarfBuzz branches add the glyphs of the set with class klass.
		for _, g := range glyphs.s {
			if uint16(cd.GetClass(g)) == klass {
				out[g] = true
			}
		}
	}
}

// classDefIntersectedClasses returns the classes of the glyphs of glyphs,
// with 0 for a glyph that is not listed.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1695-1708 (ClassDefFormat1_3::intersected_classes),
// :1992-2014 (ClassDefFormat2_4::intersected_classes)
func classDefIntersectedClasses(cd *ot.ClassDef, glyphs *sortedSet) map[uint16]bool {
	out := make(map[uint16]bool)
	if len(glyphs.s) == 0 {
		return out
	}
	switch cd.Format() {
	case 1:
		start := uint32(cd.StartGlyph())
		values := cd.ClassValues()
		end := start + uint32(len(values)) - 1
		if uint32(glyphs.s[0]) < start || uint32(glyphs.s[len(glyphs.s)-1]) > end {
			out[0] = true
		}
		for i, v := range values {
			if glyphs.m[ot.GlyphID(start+uint32(i))] {
				out[v] = true
			}
		}
	case 2:
		n := cd.RangeCount()
		g := uint32(hbSetValueInvalid)
		for i := 0; i < n; i++ {
			var ok bool
			if g, ok = glyphs.next(g); !ok {
				break
			}
			first, last, _ := cd.Range(i)
			if g < uint32(first) {
				out[0] = true
				break
			}
			g = uint32(last)
		}
		if g != hbSetValueInvalid {
			if _, ok := glyphs.next(g); ok {
				out[0] = true
			}
		}
		for i := 0; i < n; i++ {
			first, last, class := cd.Range(i)
			if rangeIntersects(first, last, glyphs) {
				out[class] = true
			}
		}
	}
	return out
}

// --- Rules ---

// contextRule is a Rule or ChainRule; for format 3 the values are indices
// into the coverage arrays.
type contextRule struct {
	backtrack, input, lookahead []uint16
	lookupRecords               []ot.LookupRecord
}

// inputCount is inputCount of the rule, including the first glyph.
func (r *contextRule) inputCount() int { return len(r.input) + 1 }

func glyphValues(gids []ot.GlyphID) []uint16 {
	out := make([]uint16, len(gids))
	for i, g := range gids {
		out[i] = uint16(g)
	}
	return out
}

func indexValues(from, n int) []uint16 {
	out := make([]uint16, 0, n)
	for i := from; i < n; i++ {
		out = append(out, uint16(i))
	}
	return out
}

// contextView wraps an ot.ContextSubtable with its rules in one shape.
type contextView struct {
	*ot.ContextSubtable
	ruleSets [][]contextRule // formats 1 and 2
	rule3    contextRule     // format 3
}

func newContextView(cs *ot.ContextSubtable) *contextView {
	v := &contextView{ContextSubtable: cs}
	if cs.Format == 3 {
		v.rule3 = contextRule{
			backtrack:     indexValues(0, len(cs.BacktrackCoverages)),
			input:         indexValues(1, len(cs.InputCoverages)),
			lookahead:     indexValues(0, len(cs.LookaheadCoverages)),
			lookupRecords: cs.LookupRecords,
		}
		return v
	}
	v.ruleSets = make([][]contextRule, len(cs.RuleSets))
	for i, rs := range cs.RuleSets {
		for _, r := range rs {
			v.ruleSets[i] = append(v.ruleSets[i], contextRule{
				backtrack:     glyphValues(r.Backtrack),
				input:         glyphValues(r.Input),
				lookahead:     glyphValues(r.Lookahead),
				lookupRecords: r.LookupRecords,
			})
		}
	}
	return v
}

// firstCoverage is get_coverage (): the coverage of the first glyph.
func (v *contextView) firstCoverage() *ot.Coverage {
	if v.Format == 3 {
		if len(v.InputCoverages) == 0 {
			return nil
		}
		return v.InputCoverages[0]
	}
	return v.Coverage
}

// Sequence parts of a rule.
const (
	partBacktrack = iota
	partInput
	partLookahead
)

func (v *contextView) classDef(part int) *ot.ClassDef {
	switch part {
	case partBacktrack:
		return v.BacktrackClassDef
	case partLookahead:
		return v.LookaheadClassDef
	}
	return v.InputClassDef
}

func (v *contextView) coverages(part int) []*ot.Coverage {
	switch part {
	case partBacktrack:
		return v.BacktrackCoverages
	case partLookahead:
		return v.LookaheadCoverages
	}
	return v.InputCoverages
}

// intersectsValue is intersects_glyph, intersects_class or
// intersects_coverage for a value of the given rule part.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1266-1290
func (v *contextView) intersectsValue(glyphs *sortedSet, part int, value uint16) bool {
	switch v.Format {
	case 1:
		return glyphs.m[ot.GlyphID(value)]
	case 2:
		return classDefIntersectsClass(v.classDef(part), glyphs, value)
	case 3:
		covs := v.coverages(part)
		if int(value) >= len(covs) {
			return false
		}
		return coverageIntersects(covs[value], glyphs.m)
	}
	return false
}

// intersectedGlyphs is intersected_glyph, intersected_class_glyphs or
// intersected_coverage_glyphs for an input value.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1292-1327
func (v *contextView) intersectedGlyphs(glyphs *sortedSet, value uint16, out map[ot.GlyphID]bool) {
	switch v.Format {
	case 1:
		out[ot.GlyphID(value)] = true
	case 2:
		classDefIntersectedClassGlyphs(v.InputClassDef, glyphs, value, out)
	case 3:
		if int(value) < len(v.InputCoverages) {
			for g := range intersectSet(v.InputCoverages[value], glyphs.m) {
				out[g] = true
			}
		}
	}
}

// ruleIntersects is chain_context_intersects (context_intersects for a
// rule without backtrack and lookahead).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2307-2318, :3605-3632
func (v *contextView) ruleIntersects(glyphs *sortedSet, r *contextRule) bool {
	for _, val := range r.backtrack {
		if !v.intersectsValue(glyphs, partBacktrack, val) {
			return false
		}
	}
	for _, val := range r.input {
		if !v.intersectsValue(glyphs, partInput, val) {
			return false
		}
	}
	for _, val := range r.lookahead {
		if !v.intersectsValue(glyphs, partLookahead, val) {
			return false
		}
	}
	return true
}

func (v *contextView) ruleSetIntersects(glyphs *sortedSet, rs []contextRule) bool {
	for i := range rs {
		if v.ruleIntersects(glyphs, &rs[i]) {
			return true
		}
	}
	return false
}

// intersects is the intersects() of the subtable.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2898 (ContextFormat1_4::intersects),
// :3075 (ContextFormat2_5), :3369 (ContextFormat3), :4400, :4576, :4929 (ChainContext)
func (v *contextView) intersects(glyphs map[ot.GlyphID]bool) bool {
	set := newSortedSet(glyphs)
	switch v.Format {
	case 1:
		for i, g := range coverageGlyphs(v.Coverage) {
			if i >= len(v.ruleSets) {
				break
			}
			if glyphs[g] && v.ruleSetIntersects(set, v.ruleSets[i]) {
				return true
			}
		}
		return false
	case 2:
		if !coverageIntersects(v.Coverage, glyphs) {
			return false
		}
		retained := newSortedSet(intersectSet(v.Coverage, glyphs))
		coverageGlyphClasses := classDefIntersectedClasses(v.InputClassDef, retained)
		for k, rs := range v.ruleSets {
			if classDefIntersectsClass(v.InputClassDef, set, uint16(k)) &&
				coverageGlyphClasses[uint16(k)] &&
				v.ruleSetIntersects(set, rs) {
				return true
			}
		}
		return false
	case 3:
		if !coverageIntersects(v.firstCoverage(), glyphs) {
			return false
		}
		return v.ruleIntersects(set, &v.rule3)
	}
	return false
}

// --- Glyph closure (GSUB) ---

// contextClosureRecurseLookups pushes the glyphs active at each sequence
// index of the rule and closes over its nested lookups.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1842-1912 (context_closure_recurse_lookups)
func (c *closureContext) contextClosureRecurseLookups(v *contextView, r *contextRule, value uint16) {
	covered := make(map[int]bool)
	inputCount := r.inputCount()
	if v.Format == 3 {
		inputCount = len(v.InputCoverages)
	}
	for _, rec := range r.lookupRecords {
		seqIndex := int(rec.SequenceIndex)
		if seqIndex >= inputCount {
			continue
		}
		var posGlyphs map[ot.GlyphID]bool
		if !covered[seqIndex] {
			posGlyphs = make(map[ot.GlyphID]bool)
			if seqIndex == 0 {
				switch v.Format {
				case 1:
					posGlyphs[ot.GlyphID(value)] = true
				case 2:
					v.intersectedGlyphs(newSortedSet(c.parentActiveGlyphs()), value, posGlyphs)
				case 3:
					posGlyphs = copyGlyphSet(c.parentActiveGlyphs())
				}
			} else {
				v.intersectedGlyphs(c.sortedGlyphSet(), r.input[seqIndex-1], posGlyphs)
			}
		}
		covered[seqIndex] = true
		if posGlyphs != nil {
			c.pushActiveGlyphs(posGlyphs)
		} else {
			// The entry is only read, so it can share the glyph set.
			c.pushActiveGlyphs(c.glyphs)
		}
		endIndex := inputCount
		if v.Format == 3 {
			endIndex++
		}
		c.recurse(int(rec.LookupIndex), covered, seqIndex, endIndex)
		c.popActiveGlyphs()
	}
}

// ruleClosure is Rule::closure / ChainRule::closure.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2538-2548, :3958-3973 (with
// context_closure_lookup :2321 and chain_context_closure_lookup :3635)
func (c *closureContext) ruleClosure(v *contextView, r *contextRule, value uint16) {
	if c.lookupLimitExceeded() {
		return
	}
	if v.ruleIntersects(c.sortedGlyphSet(), r) {
		c.contextClosureRecurseLookups(v, r, value)
	}
}

// ruleSetClosure is RuleSet::closure / ChainRuleSet::closure.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2679-2689, :4159-4168
func (c *closureContext) ruleSetClosure(v *contextView, rs []contextRule, value uint16) {
	if c.lookupLimitExceeded() {
		return
	}
	for i := range rs {
		c.ruleClosure(v, &rs[i], value)
	}
}

// contextClosure is the closure() of a context subtable.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2944 (ContextFormat1_4::closure),
// :3147 (ContextFormat2_5), :3412 (ContextFormat3), :4446, :4655, :4983 (ChainContext)
func (c *closureContext) contextClosure(v *contextView) {
	switch v.Format {
	case 1:
		// HarfBuzz pushes first and then reads previous_parent_active_glyphs,
		// which is the parent before the push.
		prev := c.parentActiveGlyphs()
		c.pushActiveGlyphs(intersectSet(v.Coverage, prev))
		for i, g := range coverageGlyphs(v.Coverage) {
			if i >= len(v.ruleSets) {
				break
			}
			if prev[g] {
				c.ruleSetClosure(v, v.ruleSets[i], uint16(g))
			}
		}
		c.popActiveGlyphs()
	case 2:
		if !coverageIntersects(v.Coverage, c.glyphs) {
			return
		}
		c.pushActiveGlyphs(intersectSet(v.Coverage, c.parentActiveGlyphs()))
		parent := newSortedSet(c.parentActiveGlyphs())
		for k, rs := range v.ruleSets {
			if classDefIntersectsClass(v.InputClassDef, parent, uint16(k)) {
				c.ruleSetClosure(v, rs, uint16(k))
			}
		}
		c.popActiveGlyphs()
	case 3:
		if !coverageIntersects(v.firstCoverage(), c.glyphs) {
			return
		}
		c.pushActiveGlyphs(intersectSet(v.firstCoverage(), c.parentActiveGlyphs()))
		c.ruleClosure(v, &v.rule3, 0)
		c.popActiveGlyphs()
	}
}

// --- closure_lookups ---

// closureLookupsContext is hb_closure_lookups_context_t.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:207-284
type closureLookupsContext struct {
	t                *layoutTable
	glyphs           map[ot.GlyphID]bool
	set              *sortedSet
	visited          indexSet
	inactive         indexSet
	lookupCount      int
	nestingLevelLeft int
}

func (c *closureLookupsContext) lookupLimitExceeded() bool {
	return c.lookupCount > hbMaxLookupVisitCount
}

func (c *closureLookupsContext) isLookupVisited(lookupIndex int) bool {
	c.lookupCount++
	if c.lookupCount-1 > hbMaxLookupVisitCount {
		return true
	}
	return c.visited[lookupIndex]
}

// recurse visits a lookup referenced by a context rule.
func (c *closureLookupsContext) recurse(lookupIndex int) {
	if c.nestingLevelLeft == 0 {
		return
	}
	// Return if new lookup was recursed to before.
	if c.lookupLimitExceeded() || c.visited[lookupIndex] {
		return
	}
	c.nestingLevelLeft--
	c.lookupClosureLookups(lookupIndex)
	c.nestingLevelLeft++
}

// lookupClosureLookups is SubstLookup/PosLookup::closure_lookups.
// HarfBuzz equivalent: OT/Layout/GSUB/SubstLookup.hh:70-84, OT/Layout/GPOS/PosLookup.hh:38-52
func (c *closureLookupsContext) lookupClosureLookups(lookupIndex int) {
	if c.isLookupVisited(lookupIndex) {
		return
	}
	c.visited[lookupIndex] = true
	if !c.t.lookupIntersects(lookupIndex, c.glyphs) {
		c.inactive[lookupIndex] = true
		return
	}
	// Only context subtables recurse.
	for _, cs := range c.t.lookupContexts(lookupIndex) {
		c.contextClosureLookups(newContextView(cs))
	}
}

func (c *closureLookupsContext) recurseLookups(records []ot.LookupRecord) {
	for _, rec := range records {
		c.recurse(int(rec.LookupIndex))
	}
}

// ruleSetClosureLookups is RuleSet/ChainRuleSet::closure_lookups with
// Rule/ChainRule::closure_lookups.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2550-2560, :2691-2700, :3975-3986, :4170-4180
func (c *closureLookupsContext) ruleSetClosureLookups(v *contextView, rs []contextRule) {
	if c.lookupLimitExceeded() {
		return
	}
	for i := range rs {
		if c.lookupLimitExceeded() {
			return
		}
		if !v.ruleIntersects(c.set, &rs[i]) {
			continue
		}
		c.recurseLookups(rs[i].lookupRecords)
	}
}

// contextClosureLookups is the closure_lookups() of a context subtable.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2967 (ContextFormat1_4::closure_lookups),
// :3183 (ContextFormat2_5), :3436 (ContextFormat3), :4470, :4695, :5013 (ChainContext)
func (c *closureLookupsContext) contextClosureLookups(v *contextView) {
	switch v.Format {
	case 1:
		for i, g := range coverageGlyphs(v.Coverage) {
			if i >= len(v.ruleSets) {
				break
			}
			if c.glyphs[g] {
				c.ruleSetClosureLookups(v, v.ruleSets[i])
			}
		}
	case 2:
		if !coverageIntersects(v.Coverage, c.glyphs) {
			return
		}
		for k, rs := range v.ruleSets {
			if classDefIntersectsClass(v.InputClassDef, c.set, uint16(k)) {
				c.ruleSetClosureLookups(v, rs)
			}
		}
	case 3:
		if !v.intersects(c.glyphs) {
			return
		}
		c.recurseLookups(v.rule3.lookupRecords)
	}
}

// --- Lookup helpers ---

// gsubLookupContexts returns the context views of the subtables of a GSUB
// lookup.
func gsubLookupContexts(gsub *ot.GSUB) func(int) []*ot.ContextSubtable {
	return func(lookupIndex int) []*ot.ContextSubtable {
		lookup := gsub.GetLookup(lookupIndex)
		if lookup == nil {
			return nil
		}
		var out []*ot.ContextSubtable
		for _, st := range lookup.Subtables() {
			if cs := gsubContextSubtable(st); cs != nil {
				out = append(out, cs)
			}
		}
		return out
	}
}

// gposLookupContexts returns the context views of the subtables of a GPOS
// lookup.
func gposLookupContexts(gpos *ot.GPOS) func(int) []*ot.ContextSubtable {
	return func(lookupIndex int) []*ot.ContextSubtable {
		lookup := gpos.GetLookup(lookupIndex)
		if lookup == nil {
			return nil
		}
		var out []*ot.ContextSubtable
		for _, st := range lookup.Subtables() {
			if cs := gposContextSubtable(st); cs != nil {
				out = append(out, cs)
			}
		}
		return out
	}
}

// gsubSubtableMayHaveNon1to1 is may_have_non_1to1 () of a GSUB subtable.
// HarfBuzz equivalent: OT/Layout/GSUB/*.hh (may_have_non_1to1)
func gsubSubtableMayHaveNon1to1(st ot.GSUBSubtable) bool {
	switch st.(type) {
	case *ot.SingleSubst, *ot.AlternateSubst, *ot.ReverseChainSingleSubst:
		return false
	case *ot.MultipleSubst, *ot.LigatureSubst, *ot.ContextSubst, *ot.ChainContextSubst:
		return true
	}
	return false
}
