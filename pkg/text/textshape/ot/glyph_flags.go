package ot

// GlyphFlags are the flags the shaper sets on output glyphs.
// HarfBuzz equivalent: hb_glyph_flags_t in hb-buffer.h:160-166
//
// HarfBuzz keeps them in the low bits of hb_glyph_info_t.mask; textshape
// has a separate mask layout and stores them in GlyphInfo.Flags.
type GlyphFlags uint32

const (
	// GlyphFlagUnsafeToBreak: if the text is broken at the start of the
	// cluster this glyph belongs to, both sides have to be shaped again,
	// the result might differ.
	GlyphFlagUnsafeToBreak GlyphFlags = 0x00000001
	// GlyphFlagUnsafeToConcat: if the text changes on one side of the
	// start of the cluster this glyph belongs to, the shaping result of
	// the other side might change. Produced reliably only with
	// BufferFlagProduceUnsafeToConcat. GlyphFlagUnsafeToBreak implies it.
	GlyphFlagUnsafeToConcat GlyphFlags = 0x00000002
	// GlyphFlagSafeToInsertTatweel: in scripts with elongation (Arabic,
	// Mongolian, Syriac, ...) a U+0640 TATWEEL can be inserted before this
	// cluster without changing the shaping. Produced only with
	// BufferFlagProduceSafeToInsertTatweel.
	GlyphFlagSafeToInsertTatweel GlyphFlags = 0x00000004
	// GlyphFlagDefined is the OR of all defined glyph flags.
	GlyphFlagDefined GlyphFlags = 0x00000007
)
