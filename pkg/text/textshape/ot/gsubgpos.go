package ot

// Matching helpers shared by GSUB and GPOS.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh

// hbMaxContextLength limits the length of an input sequence.
// HarfBuzz equivalent: HB_MAX_CONTEXT_LENGTH in hb-ot-layout-gsubgpos.hh
const hbMaxContextLength = 64

// matchGlyph compares the glyph ID with the pattern value.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh (match_glyph)
func matchGlyph(info *GlyphInfo, value uint16) bool {
	return info.GlyphID == value
}

// matchAlways matches every glyph.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh (match_always)
func matchAlways(info *GlyphInfo, value uint16) bool {
	return true
}

// ligNumCompsInLigation returns the number of components a glyph adds
// to a ligature: non-first pieces of a MultipleSubst add none.
// HarfBuzz equivalent: hb-ot-layout.hh:589-601
// (_hb_glyph_info_get_lig_num_comps_in_ligation)
func ligNumCompsInLigation(info *GlyphInfo) int {
	if info.IsMultiplied() && info.GetLigComp() != 0 {
		return 0
	}
	return info.GetLigNumComps()
}

// setMatchPosition stores the buffer position of input glyph i.
func (ctx *OTApplyContext) setMatchPosition(i, pos int) {
	for len(ctx.MatchPositions) <= i {
		ctx.MatchPositions = append(ctx.MatchPositions, 0)
	}
	ctx.MatchPositions[i] = pos
}

// matchInput matches count glyphs (including the current one) against
// input, which holds the pattern values of the glyphs after the first. It
// stores the matched positions in ctx.MatchPositions. On a mismatch of
// the skipping iterator endPosition receives the end of the range the
// result depends on; the ligature component checks fail without setting
// it.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2071-2217 (match_input)
func (ctx *OTApplyContext) matchInput(count int, input []uint16, matchFunc skipMatchFunc,
	endPosition *int, totalComponentCount *int) bool {
	buf := ctx.Buffer

	if count == 1 {
		*endPosition = buf.Idx + 1
		ctx.setMatchPosition(0, buf.Idx)
		ctx.MatchPositions = ctx.MatchPositions[:1]
		if totalComponentCount != nil {
			*totalComponentCount = buf.Info[buf.Idx].GetLigNumComps()
		}
		return true
	}

	if count > hbMaxContextLength {
		return false
	}

	skippyIter := ctx.iterInput()
	skippyIter.reset(buf.Idx)
	skippyIter.setMatchFunc(matchFunc)

	total := 0

	firstLigID := buf.Info[buf.Idx].GetLigID()
	firstLigComp := buf.Info[buf.Idx].GetLigComp()

	const (
		ligbaseNotChecked = iota
		ligbaseMayNotSkip
		ligbaseMaySkip
	)
	ligbase := ligbaseNotChecked

	for i := 1; i < count; i++ {
		var unsafeTo int
		if !skippyIter.next(&unsafeTo, input[i-1]) {
			*endPosition = unsafeTo
			return false
		}

		ctx.setMatchPosition(i, skippyIter.idx)

		thisLigID := buf.Info[skippyIter.idx].GetLigID()
		thisLigComp := buf.Info[skippyIter.idx].GetLigComp()

		if firstLigID != 0 && firstLigComp != 0 {
			// If first component was attached to a previous ligature
			// component, all subsequent components should be attached to
			// the same ligature component, otherwise we shouldn't ligate
			// them...
			if firstLigID != thisLigID || firstLigComp != thisLigComp {
				// ...unless, we are attached to a base ligature and that
				// base ligature is ignorable.
				if ligbase == ligbaseNotChecked {
					found := false
					j := buf.outLen
					for j > 0 && buf.outInfoAt(j-1).GetLigID() == firstLigID {
						if buf.outInfoAt(j-1).GetLigComp() == 0 {
							j--
							found = true
							break
						}
						j--
					}

					if found && ctx.maySkipInfo(buf.outInfoAt(j), false, skippyIter.lookupProps) == SkipYes {
						ligbase = ligbaseMaySkip
					} else {
						ligbase = ligbaseMayNotSkip
					}
				}

				if ligbase == ligbaseMayNotSkip {
					return false
				}
			}
		} else {
			// If first component was NOT attached to a previous ligature
			// component, all subsequent components should also NOT be
			// attached to any ligature component, unless they are
			// attached to the first component itself!
			if thisLigID != 0 && thisLigComp != 0 && thisLigID != firstLigID {
				return false
			}
		}

		total += ligNumCompsInLigation(&buf.Info[skippyIter.idx])
	}

	*endPosition = skippyIter.idx + 1

	if totalComponentCount != nil {
		total += buf.Info[buf.Idx].GetLigNumComps()
		*totalComponentCount = total
	}

	ctx.setMatchPosition(0, buf.Idx)
	ctx.MatchPositions = ctx.MatchPositions[:count]

	return true
}

// ligateInput replaces the matched input glyphs with the ligature glyph.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2218-2337 (ligate_input);
// the general category change of a ligated nonspacing mark is not
// ported, textshape derives the category from the codepoint.
func (ctx *OTApplyContext) ligateInput(count, matchEnd int, ligGlyph GlyphID, totalComponentCount int) {
	buf := ctx.Buffer
	pos := ctx.MatchPositions

	buf.MergeClusters(buf.Idx, matchEnd)

	isBaseLigature := buf.Info[pos[0]].IsBaseGlyph()
	isMarkLigature := buf.Info[pos[0]].IsMark()
	for i := 1; i < count; i++ {
		if !buf.Info[pos[i]].IsMark() {
			isBaseLigature = false
			isMarkLigature = false
			break
		}
	}
	isLigature := !isBaseLigature && !isMarkLigature

	klass := 0
	var ligID uint8
	if isLigature {
		klass = int(GlyphPropsLigature)
		ligID = buf.AllocateLigID()
	}
	lastLigID := buf.Info[buf.Idx].GetLigID()
	lastNumComponents := buf.Info[buf.Idx].GetLigNumComps()
	componentsSoFar := lastNumComponents

	if isLigature {
		buf.Info[buf.Idx].SetLigPropsForLigature(ligID, totalComponentCount)
	}
	ctx.ReplaceGlyphWithLigature(ligGlyph, klass)

	for i := 1; i < count; i++ {
		for buf.Idx < pos[i] {
			if isLigature {
				thisComp := int(buf.Info[buf.Idx].GetLigComp())
				if thisComp == 0 {
					thisComp = lastNumComponents
				}
				newLigComp := componentsSoFar - lastNumComponents + min(thisComp, lastNumComponents)
				buf.Info[buf.Idx].SetLigPropsForMark(ligID, newLigComp)
			}
			buf.nextGlyph()
		}

		lastLigID = buf.Info[buf.Idx].GetLigID()
		lastNumComponents = ligNumCompsInLigation(&buf.Info[buf.Idx])
		componentsSoFar += lastNumComponents

		// Skip the base glyph
		buf.Idx++
	}

	if !isMarkLigature && lastLigID != 0 {
		// Re-adjust components for any marks following.
		for i := buf.Idx; i < len(buf.Info); i++ {
			if lastLigID != buf.Info[i].GetLigID() {
				break
			}
			thisComp := int(buf.Info[i].GetLigComp())
			if thisComp == 0 {
				break
			}
			newLigComp := componentsSoFar - lastNumComponents + min(thisComp, lastNumComponents)
			buf.Info[i].SetLigPropsForMark(ligID, newLigComp)
		}
	}
}

// matchBacktrack matches the backtrack sequence against the output
// buffer, nearest glyph first. matchStart receives the start of the
// range the result depends on.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2339-2376 (match_backtrack)
func (ctx *OTApplyContext) matchBacktrack(backtrack []uint16, matchFunc skipMatchFunc, matchStart *int) bool {
	buf := ctx.Buffer
	if len(backtrack) == 0 {
		*matchStart = buf.BacktrackLen()
		return true
	}

	skippyIter := ctx.iterContext()
	skippyIter.resetBack(buf.BacktrackLen())
	skippyIter.setMatchFunc(matchFunc)

	for i := range backtrack {
		var unsafeFrom int
		if !skippyIter.prev(&unsafeFrom, backtrack[i]) {
			*matchStart = unsafeFrom
			return false
		}
	}

	*matchStart = skippyIter.idx
	return true
}

// matchLookahead matches the lookahead sequence from startIndex on.
// endIndex receives the end of the range the result depends on.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2378-2413 (match_lookahead)
func (ctx *OTApplyContext) matchLookahead(lookahead []uint16, matchFunc skipMatchFunc, startIndex int, endIndex *int) bool {
	if len(lookahead) == 0 {
		*endIndex = startIndex
		return true
	}

	skippyIter := ctx.iterContext()
	skippyIter.reset(startIndex - 1)
	skippyIter.setMatchFunc(matchFunc)

	for i := range lookahead {
		var unsafeTo int
		if !skippyIter.next(&unsafeTo, lookahead[i]) {
			*endIndex = unsafeTo
			return false
		}
	}

	*endIndex = skippyIter.idx + 1
	return true
}

// contextApplyLookup matches the input sequence (the values after the
// first glyph) and runs apply with the input count on a match.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:3209-3238 (context_apply_lookup)
func (ctx *OTApplyContext) contextApplyLookup(input []uint16, matchFunc skipMatchFunc, apply func(count int)) bool {
	inputCount := len(input) + 1
	if inputCount > hbMaxContextLength {
		return false
	}

	buf := ctx.Buffer
	matchEnd := 0
	if ctx.matchInput(inputCount, input, matchFunc, &matchEnd, nil) {
		buf.unsafeToBreak(buf.Idx, matchEnd)
		apply(inputCount)
		return true
	}
	buf.unsafeToConcat(buf.Idx, matchEnd)
	return false
}

// chainContextApplyLookup matches input, lookahead and backtrack and
// runs apply with the input count on a match. matchFuncs holds the
// functions for backtrack, input and lookahead.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:4786-4830
// (chain_context_apply_lookup)
func (ctx *OTApplyContext) chainContextApplyLookup(backtrack, input, lookahead []uint16,
	matchFuncs [3]skipMatchFunc, apply func(count int)) bool {
	inputCount := len(input) + 1
	if inputCount > hbMaxContextLength {
		return false
	}

	buf := ctx.Buffer
	startIndex := buf.outLen
	endIndex := buf.Idx
	matchEnd := 0
	// A failing match_input leaves end_index at idx.
	if !ctx.matchInput(inputCount, input, matchFuncs[1], &matchEnd, nil) {
		buf.unsafeToConcat(buf.Idx, endIndex)
		return false
	}
	endIndex = matchEnd
	if !ctx.matchLookahead(lookahead, matchFuncs[2], matchEnd, &endIndex) {
		buf.unsafeToConcat(buf.Idx, endIndex)
		return false
	}

	if !ctx.matchBacktrack(backtrack, matchFuncs[0], &startIndex) {
		buf.unsafeToConcatFromOutbuffer(startIndex, endIndex)
		return false
	}

	buf.unsafeToBreakFromOutbuffer(startIndex, endIndex)
	apply(inputCount)
	return true
}

// ruleSetFastPath walks to the first two glyphs after the current one
// for the rule set fast paths. It reports false when the fast path does
// not apply because a glyph may be skipped; matched is false when no
// glyph follows.
// HarfBuzz equivalent: the shared head of RuleSet::apply and
// ChainRuleSet::apply in hb-ot-layout-gsubgpos.hh:3539-3600, 5200-5265
func (ctx *OTApplyContext) ruleSetFastPath() (first, second *GlyphInfo, unsafeTo1, unsafeTo2 int, matched, ok bool) {
	// We use the iter_context instead of iter_input, to avoid skipping
	// default-ignorables and such.
	// Related: https://github.com/harfbuzz/harfbuzz/issues/4813
	buf := ctx.Buffer
	skippyIter := ctx.iterContext()
	skippyIter.reset(buf.Idx)
	skippyIter.setMatchFunc(matchAlways)
	if !skippyIter.next(&unsafeTo1, 0) {
		return nil, nil, unsafeTo1, 0, false, true
	}
	if ctx.maySkipInfo(&buf.Info[skippyIter.idx], true, skippyIter.lookupProps) != SkipNo {
		// Can't use the fast path if eg. the next char is a
		// default-ignorable or other skippable.
		return nil, nil, 0, 0, false, false
	}
	first = &buf.Info[skippyIter.idx]
	unsafeTo1 = skippyIter.idx + 1

	if skippyIter.next(nil, 0) {
		if ctx.maySkipInfo(&buf.Info[skippyIter.idx], true, skippyIter.lookupProps) != SkipNo {
			return nil, nil, 0, 0, false, false
		}
		second = &buf.Info[skippyIter.idx]
		unsafeTo2 = skippyIter.idx + 1
	}
	return first, second, unsafeTo1, unsafeTo2, true, true
}

// ruleSetApply tries the rules of a (non-chained) rule set. inputOf
// returns the input values of a rule after the first glyph.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:3517-3655 (RuleSet::apply,
// without the digest)
func (ctx *OTApplyContext) ruleSetApply(numRules int, inputOf func(i int) []uint16,
	applyRule func(i int) bool, matchInputFunc skipMatchFunc) bool {
	slow := func() bool {
		for i := 0; i < numRules; i++ {
			if applyRule(i) {
				return true
			}
		}
		return false
	}
	if numRules <= 4 {
		return slow()
	}

	buf := ctx.Buffer
	first, second, unsafeTo1, unsafeTo2, matched, ok := ctx.ruleSetFastPath()
	if !ok {
		return slow()
	}
	if !matched {
		unsafeToConcat := false
		ret := false
		for i := 0; i < numRules; i++ {
			if len(inputOf(i))+1 > 1 {
				unsafeToConcat = true
				continue
			}
			if applyRule(i) {
				ret = true
				break
			}
		}
		if unsafeToConcat {
			buf.unsafeToConcat(buf.Idx, unsafeTo1)
		}
		return ret
	}

	unsafeTo := -1
	for i := 0; i < numRules; i++ {
		input := inputOf(i)
		inputCount := len(input) + 1

		if inputCount <= 1 || matchInputFunc(first, input[0]) {
			if second == nil || inputCount <= 2 || matchInputFunc(second, input[1]) {
				if applyRule(i) {
					if unsafeTo != -1 {
						buf.unsafeToConcat(buf.Idx, unsafeTo)
					}
					return true
				}
			} else {
				unsafeTo = unsafeTo2
			}
		} else {
			if unsafeTo == -1 {
				unsafeTo = unsafeTo1
			}

			// Skip ahead to next possible first glyph match.
			for ; i+1 < numRules; i++ {
				input2 := inputOf(i + 1)
				if len(input2)+1 <= 1 || input2[0] != input[0] {
					break
				}
			}
		}
	}
	if unsafeTo != -1 {
		buf.unsafeToConcat(buf.Idx, unsafeTo)
	}
	return false
}

// chainRuleSetApply tries the rules of a chained rule set. inputOf
// returns the input values of a rule after the first glyph.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:5178-5330
// (ChainRuleSet::apply, without the digest)
func (ctx *OTApplyContext) chainRuleSetApply(numRules int, inputOf, lookaheadOf func(i int) []uint16,
	applyRule func(i int) bool, matchInputFunc, matchLookaheadFunc skipMatchFunc) bool {
	slow := func() bool {
		for i := 0; i < numRules; i++ {
			if applyRule(i) {
				return true
			}
		}
		return false
	}
	if numRules <= 4 {
		return slow()
	}

	buf := ctx.Buffer
	first, second, unsafeTo1, unsafeTo2, matched, ok := ctx.ruleSetFastPath()
	if !ok {
		return slow()
	}
	if !matched {
		unsafeToConcat := false
		ret := false
		for i := 0; i < numRules; i++ {
			if !(len(inputOf(i))+1 <= 1 && len(lookaheadOf(i)) == 0) {
				unsafeToConcat = true
				continue
			}
			if applyRule(i) {
				ret = true
				break
			}
		}
		if unsafeToConcat {
			buf.unsafeToConcat(buf.Idx, unsafeTo1)
		}
		return ret
	}

	unsafeTo := -1
	for i := 0; i < numRules; i++ {
		input := inputOf(i)
		lookahead := lookaheadOf(i)

		lenP1 := len(input) + 1
		var firstOK bool
		if lenP1 > 1 {
			firstOK = matchInputFunc(first, input[0])
		} else {
			firstOK = len(lookahead) == 0 || matchLookaheadFunc(first, lookahead[0])
		}
		if firstOK {
			var secondOK bool
			switch {
			case second == nil:
				secondOK = true
			case lenP1 > 2:
				secondOK = matchInputFunc(second, input[1])
			default:
				secondOK = len(lookahead) <= 2-lenP1 || matchLookaheadFunc(second, lookahead[2-lenP1])
			}
			if secondOK {
				if applyRule(i) {
					if unsafeTo != -1 {
						buf.unsafeToConcat(buf.Idx, unsafeTo)
					}
					return true
				}
			} else {
				unsafeTo = unsafeTo2
			}
		} else {
			if unsafeTo == -1 {
				unsafeTo = unsafeTo1
			}

			if lenP1 > 1 {
				// Skip ahead to next possible first glyph match.
				for ; i+1 < numRules; i++ {
					input2 := inputOf(i + 1)
					if len(input2)+1 <= 1 || input2[0] != input[0] {
						break
					}
				}
			}
		}
	}
	if unsafeTo != -1 {
		buf.unsafeToConcat(buf.Idx, unsafeTo)
	}
	return false
}

// coverageMatchFunc matches a glyph against coverages[value].
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh (match_coverage)
func coverageMatchFunc(coverages []*Coverage) skipMatchFunc {
	return func(info *GlyphInfo, value uint16) bool {
		return coverages[value].GetCoverage(info.GlyphID) != NotCovered
	}
}

// classMatchFunc matches the class of a glyph against the value.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh (match_class)
func classMatchFunc(classDef *ClassDef) skipMatchFunc {
	return func(info *GlyphInfo, value uint16) bool {
		return classDef.GetClass(info.GlyphID) == int(value)
	}
}

// coverageIndices returns 1..n-1, the pattern values of coverage-based
// input after the first glyph, or 0..n-1 for backtrack and lookahead.
func coverageIndices(start, n int) []uint16 {
	if n <= start {
		return nil
	}
	v := make([]uint16, n-start)
	for i := range v {
		v[i] = uint16(start + i)
	}
	return v
}
