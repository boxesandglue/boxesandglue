package math

import (
	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/font"
)

// fuToSP converts a raw font-unit value (an int16 from the MATH table) to
// scaled points at the given style's body size. Uses int64 arithmetic so the
// intermediate product never overflows for sane fonts (UPEM ≤ 16384, size in
// ScaledPoint = ≈ 1e7 for 100pt → product ≈ 1.6e11, fits comfortably).
//
// The font's units-per-em is read via f.Face.UnitsPerEM (an int set at face
// construction). For style-scaled values, the caller passes the scaled body
// size from scaledSize().
func fuToSP(fu int16, size bag.ScaledPoint, upem int) bag.ScaledPoint {
	if upem == 0 || fu == 0 {
		return 0
	}
	return bag.ScaledPoint(int64(fu) * int64(size) / int64(upem))
}

// spToFU converts a scaled-point span back to font units at the given
// style's body size — the inverse of fuToSP, used when a layout-derived
// target (e.g. "stretch this fence to the body's span") must be handed to
// the MATH-table variant machinery, which speaks font units. The result
// is clamped to [1, 65535] so it always fits the uint16 the OT layer
// expects; the fallback warning in the stretch pipeline fires when the
// clamp truncates a pathologically large request.
func spToFU(sp, size bag.ScaledPoint, upem int) uint16 {
	if upem == 0 || size == 0 || sp <= 0 {
		return 1
	}
	fu := int64(sp) * int64(upem) / int64(size)
	if fu < 1 {
		return 1
	}
	if fu > 65535 {
		return 65535
	}
	return uint16(fu)
}

// upemOf is a small accessor that hides the lookup chain
// f.Face.UnitsPerEM. Returns 0 for a nil font — callers treat the zero
// from fuToSP as "use 0 SP" without panicking.
func upemOf(f *font.Font) int {
	if f == nil || f.Face == nil {
		return 0
	}
	return int(f.Face.UnitsPerEM)
}
