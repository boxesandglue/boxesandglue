package ot

// Applying the legacy 'kern' table.
// HarfBuzz equivalent: hb_ot_layout_kern (hb-ot-layout.cc:130-142),
// AAT::KerxTable::apply (hb-aat-layout-kerx-table.hh:1114-1222) and
// hb_kern_machine_t (hb-kern.hh). textshape does not apply format 1
// (state machine) and cross-stream subtables.

// maskKernTableShift places the temporary mask bits of a non-global kern
// feature, below the fraction bits.
const maskKernTableShift = 24

// applyKernTableFallback applies the kern table when GPOS has no kern
// feature.
// HarfBuzz equivalent: hb-ot-shape.cc:165-173 (apply_kern) and
// hb-ot-shape.cc:270-271 (hb_ot_layout_kern)
func (s *Shaper) applyKernTableFallback(buf *Buffer, features []Feature) {
	if s.kern == nil || !s.kern.HasKerning() {
		return
	}

	// Not all shapers apply legacy `kern` (script_fallback_position).
	if !scriptAllowsKernFallback(buf.Script) {
		return
	}

	kernTag := TagKern
	if !buf.Direction.IsHorizontal() {
		kernTag = MakeTag('v', 'k', 'r', 'n')
	}

	// needs_kerning = !has_gpos_kern || !apply_gpos
	if s.gpos != nil {
		if featureList, err := s.gpos.ParseFeatureList(); err == nil {
			if featureList.FindFeature(kernTag) != nil {
				return
			}
		}
	}

	kernMask := setupKernTableMask(buf, kernTag, features)
	s.kernTableApply(buf, kernMask)
	if kernMask != MaskGlobal {
		for i := range buf.Info {
			buf.Info[i].Mask &^= kernMask
		}
	}
}

// setupKernTableMask returns the kern mask of the plan (0 when kerning is
// off) and sets its bits on the glyphs for a non-global kern feature.
// HarfBuzz equivalent: hb-ot-shape.cc:121-123 (kern_mask,
// requested_kerning) with the masks of hb-ot-map.cc:250-324 and
// hb-ot-shape.cc:771-779
func setupKernTableMask(buf *Buffer, kernTag Tag, features []Feature) uint32 {
	info := mergeFeatureInfo(kernTag, features)
	if info.MaxValue == 0 {
		return 0
	}
	if info.IsGlobal && info.MaxValue == 1 {
		return MaskGlobal
	}

	bits := min(bitStorage(info.MaxValue), 3)
	mask := uint32((1<<bits)-1) << maskKernTableShift
	for i := range buf.Info {
		buf.Info[i].Mask = buf.Info[i].Mask&^mask | (info.DefaultValue<<maskKernTableShift)&mask
	}
	for _, f := range features {
		if f.Tag != kernTag || f.IsGlobal() || (f.Start == 0 && f.End == 0) {
			continue
		}
		buf.SetMasksForClusterRange(f.Value<<maskKernTableShift, mask, clusterIndex(f.Start), clusterIndex(f.End))
	}
	return mask
}

// kernTableApply runs the kern subtables over the buffer.
// HarfBuzz equivalent: hb-aat-layout-kerx-table.hh:1114-1222
// (KerxTable::apply) with the subtable apply of KerxSubTableFormat0,
// KerxSubTableFormat2 and KernSubTableFormat3
func (s *Shaper) kernTableApply(buf *Buffer, kernMask uint32) {
	buf.unsafeToConcat(0, -1)

	applyGPOS := s.gpos != nil
	reversed := false
	for _, st := range s.kern.subtables {
		// Only simple, in-stream kerning may run alongside GPOS.
		if applyGPOS && (st.format == 1 || st.crossStream) {
			continue
		}
		if st.variation {
			continue
		}
		if buf.Direction.IsHorizontal() != st.horizontal {
			continue
		}
		// textshape: format 1 and cross-stream subtables are not applied.
		if st.pairs == nil || st.crossStream {
			continue
		}

		// The kern tables have no Backwards flag.
		reverse := buf.Direction.IsBackward()
		if reverse != reversed {
			s.reverseBuffer(buf)
			reversed = !reversed
		}

		// if (!c->plan->requested_kerning) return false;
		if kernMask == 0 {
			continue
		}
		s.kernMachine(buf, st.pairs, kernMask)
	}

	if reversed {
		s.reverseBuffer(buf)
	}
}

// kernMachine applies the pairs of one subtable.
// HarfBuzz equivalent: hb-kern.hh:47-158 (hb_kern_machine_t::kern,
// without cross-stream)
func (s *Shaper) kernMachine(buf *Buffer, pairs kernSubtable, kernMask uint32) {
	ctx := NewOTApplyContext(TableGPOS, buf, s.font, s.gdef)
	ctx.FeatureMask = kernMask
	ctx.LookupFlag = LookupFlagIgnoreMarks
	skippyIter := ctx.iterInput()

	horizontal := buf.Direction.IsHorizontal()
	info := buf.Info
	pos := buf.Pos
	count := len(info)
	for idx := 0; idx < count; {
		if info[idx].Mask&kernMask == 0 {
			idx++
			continue
		}

		i := idx
		j := i + 1
		// An enabled neighbor is an immediate match unless IgnoreMarks or
		// default-ignorable handling requires the skipping iterator.
		if j == count || info[j].Mask&kernMask == 0 || info[j].IsMark() ||
			(info[j].GlyphProps&GlyphPropsDefaultIgnorable != 0 && info[j].GlyphProps&GlyphPropsSubstituted == 0) {
			skippyIter.resetFast(i)
			var unsafeTo int
			if !skippyIter.next(&unsafeTo, 0) {
				idx = unsafeTo
				continue
			}
			j = skippyIter.idx
		}

		kern := pairs.KernPair(info[i].GlyphID, info[j].GlyphID)
		if kern != 0 {
			kern1 := kern >> 1
			kern2 := kern - kern1
			if horizontal {
				pos[i].XAdvance += kern1
				pos[j].XAdvance += kern2
				pos[j].XOffset += kern2
			} else {
				// A positive value moves the glyphs apart. Vertical
				// advances are negative, so the value is subtracted.
				pos[i].YAdvance -= kern1
				pos[j].YAdvance -= kern2
				pos[j].YOffset -= kern2
			}
			buf.unsafeToBreak(i, j+1)
		}

		idx = j
	}
}
