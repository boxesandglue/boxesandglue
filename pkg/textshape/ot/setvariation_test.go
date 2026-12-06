package ot

import (
	"os"
	"slices"
	"testing"
)

// TestSetVariationKeepsOtherAxes checks that SetVariation maps every axis
// through avar exactly once, like hb_font_set_variation. Callers such as
// boxes and glue set the axes one by one before every shaping call; the
// coordinates must not drift, and they must equal those of SetVariations.
// The advances at wght=700, wdth=75 are from hb-shape.
func TestSetVariationKeepsOtherAxes(t *testing.T) {
	data, err := os.ReadFile("../harfbuzz-tests/fonts/NotoSans-VF.abc.ttf")
	if err != nil {
		t.Skipf("font fixture missing: %v", err)
	}
	font, err := ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	want, err := NewShaper(font)
	if err != nil {
		t.Fatal(err)
	}
	want.SetVariations([]Variation{{Tag: MakeTag('w', 'g', 'h', 't'), Value: 700}, {Tag: MakeTag('w', 'd', 't', 'h'), Value: 75}})

	s, err := NewShaper(font)
	if err != nil {
		t.Fatal(err)
	}
	for round := 1; round <= 3; round++ {
		s.SetVariation(MakeTag('w', 'g', 'h', 't'), 700)
		s.SetVariation(MakeTag('w', 'd', 't', 'h'), 75)
		if !slices.Equal(s.normalizedCoordsI, want.normalizedCoordsI) {
			t.Fatalf("round %d: SetVariation coords %v, SetVariations %v", round, s.normalizedCoordsI, want.normalizedCoordsI)
		}
	}
	for gid, adv := range map[GlyphID]uint16{1: 506, 2: 540, 3: 434} {
		if got := s.GetGlyphHAdvanceVar(gid); got != adv {
			t.Errorf("glyph %d: advance %d, hb-shape %d", gid, got, adv)
		}
	}
}
