package ot

// skipMatchFunc reports whether a glyph matches the value at the current
// position of a pattern (glyph ID, class or coverage index).
// HarfBuzz equivalent: matcher_t::match_func_t in hb-ot-layout-gsubgpos.hh
type skipMatchFunc func(info *GlyphInfo, value uint16) bool

// skipMatch is the result of skippingIterator.match.
// HarfBuzz equivalent: skipping_iterator_t::match_t
type skipMatch int

const (
	skipMatchMatch skipMatch = iota
	skipMatchNotMatch
	skipMatchSkip
)

// skippingIterator walks the buffer from a start position, skipping
// glyphs the lookup ignores.
// HarfBuzz equivalent: matcher_t and skipping_iterator_t in
// hb-ot-layout-gsubgpos.hh:906-1235
type skippingIterator struct {
	ctx *OTApplyContext
	idx int
	end int

	contextMatch bool
	lookupProps  uint16
	mask         uint32
	perSyllable  bool
	syllable     uint8
	matchFunc    skipMatchFunc
}

// iterInput returns the iterator for input glyphs (lookup mask checked).
// HarfBuzz equivalent: hb_ot_apply_context_t::iter_input
// (skipping_iterator_t::init (c, false))
func (ctx *OTApplyContext) iterInput() skippingIterator {
	return ctx.newSkippingIterator(false)
}

// iterContext returns the iterator for backtrack and lookahead glyphs
// (mask not checked).
// HarfBuzz equivalent: hb_ot_apply_context_t::iter_context
// (skipping_iterator_t::init (c, true))
func (ctx *OTApplyContext) iterContext() skippingIterator {
	return ctx.newSkippingIterator(true)
}

// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:910-924 (matcher_t::init),
// hb-ot-layout-gsubgpos.hh:1046-1052 (skipping_iterator_t::init)
func (ctx *OTApplyContext) newSkippingIterator(contextMatch bool) skippingIterator {
	it := skippingIterator{
		ctx:          ctx,
		end:          len(ctx.Buffer.Info),
		contextMatch: contextMatch,
		lookupProps:  ctx.LookupFlag,
		mask:         0xFFFFFFFF,
		// Per syllable matching is only for GSUB.
		perSyllable: ctx.TableType == TableGSUB && ctx.PerSyllable,
	}
	// textshape: a lookup mask of 0 means no mask filtering.
	if !contextMatch && ctx.FeatureMask != 0 {
		it.mask = ctx.FeatureMask
	}
	return it
}

// setLookupProps overrides the lookup flags used to skip glyphs.
// HarfBuzz equivalent: skipping_iterator_t::set_lookup_props
func (it *skippingIterator) setLookupProps(props uint16) { it.lookupProps = props }

// setMatchFunc sets the function that compares glyphs with the pattern.
// HarfBuzz equivalent: skipping_iterator_t::set_match_func
func (it *skippingIterator) setMatchFunc(f skipMatchFunc) { it.matchFunc = f }

// reset starts a forward walk at start (GSUB).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1066-1072 (reset)
func (it *skippingIterator) reset(start int) {
	it.idx = start
	it.end = len(it.ctx.Buffer.Info)
	it.syllable = it.curSyllable()
}

// resetBack starts a backward walk at start (GSUB).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1073-1078 (reset_back)
func (it *skippingIterator) resetBack(start int) {
	it.idx = start
	it.syllable = it.curSyllable()
}

// resetFast starts a walk without updating end or syllable (GPOS).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1083-1087 (reset_fast)
func (it *skippingIterator) resetFast(start int) {
	it.idx = start
}

func (it *skippingIterator) curSyllable() uint8 {
	b := it.ctx.Buffer
	if b.Idx < len(b.Info) {
		return b.Info[b.Idx].Syllable
	}
	return 0
}

// mayMatch checks the mask and the match function.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:961-971 (matcher_t::may_match)
func (it *skippingIterator) mayMatch(info *GlyphInfo, glyphData uint16) MayMatchResult {
	if info.Mask&it.mask == 0 {
		return MatchNo
	}
	if it.matchFunc != nil {
		if it.matchFunc(info, glyphData) {
			return MatchYes
		}
		return MatchNo
	}
	return MatchMaybe
}

// match classifies a glyph for the walk.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1103-1124 (skipping_iterator_t::match)
func (it *skippingIterator) match(info *GlyphInfo, glyphData uint16) skipMatch {
	// Do not skip glyphs from another syllable.
	if it.perSyllable && it.syllable != 0 && it.syllable != info.Syllable {
		return skipMatchNotMatch
	}

	skip := it.ctx.maySkipInfo(info, it.contextMatch, it.lookupProps)
	if skip == SkipYes {
		return skipMatchSkip
	}

	m := it.mayMatch(info, glyphData)
	if m == MatchYes || (m == MatchMaybe && skip == SkipNo) {
		return skipMatchMatch
	}

	if skip == SkipNo {
		return skipMatchNotMatch
	}

	return skipMatchSkip
}

// next advances to the next glyph that is not skipped. On failure
// unsafeTo (when not nil) receives the end of the range the result
// depends on.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1126-1172 (next, next_slow)
func (it *skippingIterator) next(unsafeTo *int, glyphData uint16) bool {
	info := it.ctx.Buffer.Info
	for it.idx < it.end-1 {
		it.idx++
		switch it.match(&info[it.idx], glyphData) {
		case skipMatchMatch:
			return true
		case skipMatchNotMatch:
			if unsafeTo != nil {
				*unsafeTo = it.idx + 1
			}
			return false
		}
	}
	if unsafeTo != nil {
		*unsafeTo = it.end
	}
	return false
}

// prev steps back to the previous glyph of the output buffer that is not
// skipped. On failure unsafeFrom (when not nil) receives the start of the
// range the result depends on.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:1174-1217 (prev, prev_slow)
func (it *skippingIterator) prev(unsafeFrom *int, glyphData uint16) bool {
	b := it.ctx.Buffer
	for it.idx > 0 {
		it.idx--
		switch it.match(b.outInfoAt(it.idx), glyphData) {
		case skipMatchMatch:
			return true
		case skipMatchNotMatch:
			if unsafeFrom != nil {
				*unsafeFrom = max(1, it.idx) - 1
			}
			return false
		}
	}
	if unsafeFrom != nil {
		*unsafeFrom = 0
	}
	return false
}

// outInfoAt returns out_info[i]: the output buffer while one is built,
// the input buffer otherwise.
// HarfBuzz equivalent: hb_buffer_t::out_info (aliases info without
// separate output)
func (b *Buffer) outInfoAt(i int) *GlyphInfo {
	if b.haveOutput {
		return &b.outInfo[i]
	}
	return &b.Info[i]
}
