package ot

// Automatic fractions.
//
// HarfBuzz adds 'frac', 'numr' and 'dnom' as non-global features to the
// shape plan (hb-ot-shape.cc:338-343) and gives each a mask bit
// (hb-ot-shape.cc:110-113). hb_ot_shape_setup_masks_fraction sets these
// bits on the digits around a FRACTION SLASH, and the lookups of the three
// features then run with the rest of the GSUB stage.
//
// textshape applies GSUB features one pass after the other, and the passes
// allocate their range bits from bit 8 upward. The fraction bits therefore
// live at the top, below MaskGlobal, and are cleared once the fraction
// lookups have run, so that no later pass sees them.

const (
	maskNumr uint32 = 1 << 28
	maskFrac uint32 = 1 << 29
	maskDnom uint32 = 1 << 30
)

var (
	tagFrac = MakeTag('f', 'r', 'a', 'c')
	tagNumr = MakeTag('n', 'u', 'm', 'r')
	tagDnom = MakeTag('d', 'n', 'o', 'm')
)

// fractionPlan holds the fraction masks of the plan. A mask is 0 when the
// feature is not in the map.
// HarfBuzz equivalent: hb_ot_shape_plan_t::frac_mask, numr_mask, dnom_mask,
// has_frac in hb-ot-shape.hh
type fractionPlan struct {
	fracMask, numrMask, dnomMask uint32
	hasFrac                      bool
	lookups                      []LookupMap
}

// compileFractionPlan finds the fraction features in the font and collects
// their lookups.
// HarfBuzz equivalent: hb-ot-shape.cc:110-113 (hb_ot_shape_plan_t::init0)
// with the features added in hb-ot-shape.cc:338-343
// (hb_ot_shape_collect_features)
func (s *Shaper) compileFractionPlan(buf *Buffer, userFeatures []Feature, variationsIndex uint32) fractionPlan {
	var p fractionPlan
	if s.gsub == nil {
		return p
	}
	for _, f := range []struct {
		tag  Tag
		bit  uint32
		mask *uint32
	}{
		{tagFrac, maskFrac, &p.fracMask},
		{tagNumr, maskNumr, &p.numrMask},
		{tagDnom, maskDnom, &p.dnomMask},
	} {
		// map->add_feature (tag) is non-global with value 1, user
		// features merge into it (hb-ot-map.cc:213-240). A disabled
		// feature leaves the map (hb-ot-map.cc:268).
		maxValue, isGlobal := uint32(1), false
		for _, uf := range userFeatures {
			if uf.Tag != f.tag {
				continue
			}
			if uf.IsGlobal() || (uf.Start == 0 && uf.End == 0) {
				isGlobal = true
				maxValue = uf.Value
			} else {
				isGlobal = false
				maxValue = max(maxValue, uf.Value)
			}
		}
		if maxValue == 0 {
			continue
		}
		lookups := s.gsub.featureLookupsForBuffer(f.tag, buf, variationsIndex)
		if lookups == nil {
			continue
		}
		if isGlobal {
			// The feature has the global bit; the user feature pass of
			// textshape applies its lookups to every glyph.
			*f.mask = MaskGlobal
			continue
		}
		*f.mask = f.bit
		for _, l := range lookups {
			p.lookups = append(p.lookups, LookupMap{
				Index:      l,
				Mask:       f.bit,
				FeatureTag: f.tag,
				AutoZWNJ:   true,
				AutoZWJ:    true,
			})
		}
	}
	p.lookups = deduplicateLookups(p.lookups)
	p.hasFrac = p.fracMask != 0 || (p.numrMask != 0 && p.dnomMask != 0)
	return p
}

// setupMasksFraction marks the digits around each FRACTION SLASH with the
// numerator, fraction and denominator masks.
// HarfBuzz equivalent: hb-ot-shape.cc:678-735 (hb_ot_shape_setup_masks_fraction)
func setupMasksFraction(buf *Buffer, p *fractionPlan) {
	// HB_BUFFER_SCRATCH_FLAG_HAS_FRACTION_SLASH is set by
	// hb_set_unicode_props when the buffer holds U+2044.
	hasSlash := false
	for i := range buf.Info {
		if buf.Info[i].Codepoint == 0x2044 {
			hasSlash = true
			break
		}
	}
	if !hasSlash || !p.hasFrac {
		return
	}

	var preMask, postMask uint32
	if buf.Direction.IsForward() {
		preMask = p.numrMask | p.fracMask
		postMask = p.fracMask | p.dnomMask
	} else {
		preMask = p.fracMask | p.dnomMask
		postMask = p.numrMask | p.fracMask
	}

	count := len(buf.Info)
	info := buf.Info
	for i := 0; i < count; i++ {
		if info[i].Codepoint != 0x2044 { // FRACTION SLASH
			continue
		}
		start, end := i, i+1
		for start > 0 && getGeneralCategory(info[start-1].Codepoint) == GCDecimalNumber {
			start--
		}
		for end < count && getGeneralCategory(info[end].Codepoint) == GCDecimalNumber {
			end++
		}
		if start == i || end == i+1 {
			if start == i {
				buf.unsafeToConcat(start, start+1)
			}
			if end == i+1 {
				buf.unsafeToConcat(end-1, end)
			}
			continue
		}

		buf.unsafeToBreak(start, end)

		for j := start; j < i; j++ {
			info[j].Mask |= preMask
		}
		info[i].Mask |= p.fracMask
		for j := i + 1; j < end; j++ {
			info[j].Mask |= postMask
		}

		i = end - 1
	}
}

// applyAutomaticFractions sets the fraction masks and applies the lookups
// of 'frac', 'numr' and 'dnom' in lookup order.
// HarfBuzz equivalent: hb-ot-shape.cc:746 (hb_ot_shape_setup_masks calls
// hb_ot_shape_setup_masks_fraction), the lookups run in
// hb_ot_map_t::apply (hb-ot-layout.cc:2010-2060)
func (s *Shaper) applyAutomaticFractions(buf *Buffer, userFeatures []Feature, variationsIndex uint32) {
	p := s.compileFractionPlan(buf, userFeatures, variationsIndex)
	setupMasksFraction(buf, &p)
	if !p.hasFrac {
		return
	}
	for i := range p.lookups {
		s.gsub.applyLookupWithMap(int(p.lookups[i].Index), buf, s.font, s.gdef, &p.lookups[i])
	}
	for i := range buf.Info {
		buf.Info[i].Mask &^= maskNumr | maskFrac | maskDnom
	}
}
