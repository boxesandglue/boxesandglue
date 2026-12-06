package ot

// Dotted circle insertion between vowel sequences that look like another
// vowel. The constraint data is generated (vowel_constraints.go).
//
// HarfBuzz equivalent: hb-ot-shaper-vowel-constraints.cc

// vowelConstraintGlyph returns the codepoint i positions after the current
// glyph, with default ignorables between the listed codepoints skipped, or
// 0 after the end of the buffer.
// HarfBuzz equivalent: _vowel_constraint_glyph() in hb-ot-shaper-vowel-constraints.cc:23-34
func vowelConstraintGlyph(buf *Buffer, i int) Codepoint {
	pos := buf.Idx
	for j := 0; j < i && pos < len(buf.Info); j++ {
		pos++
		for pos < len(buf.Info) && infoIsDefaultIgnorable(&buf.Info[pos]) {
			pos++
		}
	}
	if pos < len(buf.Info) {
		return buf.Info[pos].Codepoint
	}
	return 0
}

// nextVowelConstraintGlyph copies the current glyph and the default
// ignorables after it to the output.
// HarfBuzz equivalent: _next_vowel_constraint_glyph() in hb-ot-shaper-vowel-constraints.cc:36-44
func nextVowelConstraintGlyph(buf *Buffer) {
	buf.nextGlyph()
	for buf.Idx < len(buf.Info) && infoIsDefaultIgnorable(&buf.Info[buf.Idx]) {
		buf.nextGlyph()
	}
}

// outputWithDottedCircle outputs a dotted circle with the properties of
// the current glyph (cluster, mask) and then the current glyph.
// HarfBuzz equivalent: _output_dotted_circle() and _output_with_dotted_circle()
// in hb-ot-shaper-vowel-constraints.cc:46-59
func outputWithDottedCircle(buf *Buffer) {
	// output_glyph (0x25CC) copies cur(); at this stage GlyphID still holds
	// the codepoint, so set both.
	info := buf.Info[buf.Idx]
	info.GlyphID = GlyphID(DottedCircle)
	info.Codepoint = DottedCircle
	// _hb_glyph_info_set_unicode_props for U+25CC: none of the default
	// ignorable flags.
	info.GlyphProps &^= GlyphPropsDefaultIgnorable | GlyphPropsZWNJ | GlyphPropsZWJ | GlyphPropsHidden
	buf.outputInfo(info)
	nextVowelConstraintGlyph(buf)
}

// PreprocessVowelConstraints inserts dotted circles between invalid vowel
// sequences, before the last codepoint of a prohibited sequence.
// HarfBuzz equivalent: _hb_preprocess_text_vowel_constraints() in
// hb-ot-shaper-vowel-constraints.cc:61-... (the per-script switch is the
// generated VowelConstraints table here)
func PreprocessVowelConstraints(buf *Buffer) {
	if buf.Flags&BufferFlagDoNotInsertDottedCircle != 0 {
		return
	}
	if !NeedsVowelConstraintProcessing(buf.Script) {
		return
	}
	constraints := VowelConstraints[scriptNameFromTag(buf.Script)]

	buf.clearOutput()
	count := len(buf.Info)
	for buf.Idx = 0; buf.Idx+1 < count; {
		start := buf.outLen
		matchLen := 0
		for _, c := range constraints {
			match := true
			for i, cp := range c.Codepoints {
				if vowelConstraintGlyph(buf, i) != cp {
					match = false
					break
				}
			}
			if match {
				matchLen = len(c.Codepoints)
				break
			}
		}

		if matchLen == 0 {
			nextVowelConstraintGlyph(buf)
			continue
		}
		for i := 0; i < matchLen-1; i++ {
			nextVowelConstraintGlyph(buf)
		}
		outputWithDottedCircle(buf)
		// The dotted circle depends on the surrounding context, so the
		// matched run (possibly split across clusters by a transparent
		// default ignorable) must not be broken or concatenated.
		buf.unsafeToBreakInOutbuffer(start, buf.outLen)
	}
	buf.sync()
}
