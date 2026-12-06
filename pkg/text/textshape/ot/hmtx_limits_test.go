package ot

import "testing"

// numberOfHMetrics larger than the number of glyphs made a negative slice
// length. HarfBuzz clamps it to the glyph count; so do we.
func TestParseHmtxMoreMetricsThanGlyphs(t *testing.T) {
	data := make([]byte, 12) // 3 long metrics
	h, err := ParseHmtx(data, 5, 3)
	if err != nil {
		t.Fatalf("ParseHmtx: %v", err)
	}
	if got := h.GetAdvanceWidth(2); got != 0 {
		t.Errorf("advance of glyph 2 = %d", got)
	}
}
