package subset

// The instancer solver: how a variation region ("tent") is represented
// after an axis is limited to a new range. HarfBuzz ports it from
// fontTools' varLib/instancer/solver.py; where that returns None for a
// triple, HarfBuzz and this port use the zero triple.
//
// Products are converted to float32 explicitly before they are added:
// Go may fuse x*y+z into one FMA on arm64, HarfBuzz' expected results
// are computed without fusion.

// solverEpsilon is EPSILON (MAX_F2DOT14 is used only by the disabled
// case 3 and not ported).
// HarfBuzz equivalent: hb-subset-instancer-solver.cc:36
const solverEpsilon = float32(1) / (1 << 14)

// hbMin and hbMax are hb_min and hb_max for floats: the first argument
// wins a tie, so the sign of a zero is kept from it, where Go's min and
// max order -0 before +0. The sign shows in the bits HarfBuzz hashes
// regions by (axisTuples.key).
// HarfBuzz equivalent: hb_min, hb_max in hb-algs.hh:879-892
func hbMin(a, b float32) float32 {
	if a <= b {
		return a
	}
	return b
}

func hbMax(a, b float32) float32 {
	if a >= b {
		return a
	}
	return b
}

// tentSolution is a rebase_tent_result_item_t: a scalar to multiply the
// deltas with and the new tent; the zero triple is a delta set that is
// always applied (the "gain").
type tentSolution struct {
	scalar float32
	tent   triple
}

// reverseNegate is _reverse_negate.
// HarfBuzz equivalent: hb-subset-instancer-solver.cc:39-40
func (t triple) reverseNegate() triple {
	return triple{-t.maximum, -t.middle, -t.minimum}
}

// supportScalar evaluates tent at coord, like VarRegionAxis::evaluate.
// HarfBuzz equivalent: hb-subset-instancer-solver.cc:43-65 (supportScalar)
func supportScalar(coord float32, tent triple) float32 {
	start, peak, end := tent.minimum, tent.middle, tent.maximum
	if start > peak || peak > end {
		return 1
	}
	if start < 0 && end > 0 && peak != 0 {
		return 1
	}
	if peak == 0 || coord == peak {
		return 1
	}
	if coord <= start || end <= coord {
		return 0
	}
	if coord < peak {
		return (coord - start) / (peak - start)
	}
	return (end - coord) / (end - peak)
}

// solve is _solve: the solutions for tent under axisLimit, before the
// tents are renormalized to the new axis range.
// HarfBuzz equivalent: hb-subset-instancer-solver.cc:67-358 (_solve)
func solve(tent, axisLimit triple, negative bool) []tentSolution {
	axisMin := axisLimit.minimum
	axisDef := axisLimit.middle
	axisMax := axisLimit.maximum
	lower := tent.minimum
	peak := tent.middle
	upper := tent.maximum

	// Mirror the problem such that axisDef <= peak.
	if axisDef > peak {
		out := solve(tent.reverseNegate(), axisLimit.reverseNegate(), !negative)
		for i := range out {
			out[i].tent = out[i].tent.reverseNegate()
		}
		return out
	}

	// Case 1: the whole deltaset falls outside the new limit.
	if axisMax <= lower && axisMax < peak {
		return nil
	}

	// Case 2: only the peak and the outermost bound fall outside the new
	// limit; scale by the scalar at the new limit and solve recursively.
	if axisMax < peak {
		mult := supportScalar(axisMax, tent)
		out := solve(triple{lower, axisMax, axisMax}, axisLimit, false)
		for i := range out {
			out[i].scalar *= mult
		}
		return out
	}

	// lower <= axisDef <= peak <= axisMax
	gain := supportScalar(axisDef, tent)
	out := []tentSolution{{gain, triple{}}}

	// First, the positive side. outGain is the scalar of axisMax at the
	// tent.
	outGain := supportScalar(axisMax, tent)

	if gain >= outGain {
		// Case 3a: the tent down-slope crosses the axis into negative.
		// Also taken if both gain and outGain are 0.
		crossing := peak + float32((1-gain)*(upper-peak))

		loc := triple{hbMax(lower, axisDef), peak, crossing}
		var scalar float32 = 1
		out = append(out, tentSolution{scalar - gain, loc})

		if upper >= axisMax {
			// Case 3a1: one tent.
			loc := triple{crossing, axisMax, axisMax}
			scalar := outGain
			out = append(out, tentSolution{scalar - gain, loc})
		} else {
			// Case 3a2: two tents, to keep down to eternity. A tent's
			// peak cannot fall on axis default.
			if upper == axisDef {
				upper += solverEpsilon
			}
			loc1 := triple{crossing, upper, axisMax}
			var scalar1 float32
			loc2 := triple{upper, axisMax, axisMax}
			var scalar2 float32
			out = append(out, tentSolution{scalar1 - gain, loc1})
			out = append(out, tentSolution{scalar2 - gain, loc2})
		}
	} else {
		// Special case if peak is at axisMax.
		if axisMax == peak {
			upper = peak
		}

		// Case 3 (scale the axis upper) is disabled in HarfBuzz and
		// fontTools because ots rejects the result
		// (fonttools/fonttools#3350); only case 4 remains: chop into
		// two tents.
		loc1 := triple{hbMax(axisDef, lower), peak, axisMax}
		var scalar1 float32 = 1
		loc2 := triple{peak, axisMax, axisMax}
		scalar2 := outGain
		out = append(out, tentSolution{scalar1 - gain, loc1})
		// Don't add a dirac delta!
		if peak < axisMax {
			out = append(out, tentSolution{scalar2 - gain, loc2})
		}
	}

	// Now, the negative side.
	if lower <= axisMin {
		// Case 1neg: lower extends beyond axisMin, chop.
		loc := triple{axisMin, axisMin, axisDef}
		scalar := supportScalar(axisMin, tent)
		out = append(out, tentSolution{scalar - gain, loc})
	} else {
		// Case 2neg: lower is between axisMin and axisDef, two tents to
		// keep it down all the way to eternity. A tent's peak cannot
		// fall on axis default.
		if lower == axisDef {
			lower -= solverEpsilon
		}
		loc1 := triple{axisMin, lower, axisDef}
		var scalar1 float32
		loc2 := triple{axisMin, axisMin, lower}
		var scalar2 float32
		out = append(out, tentSolution{scalar1 - gain, loc1})
		out = append(out, tentSolution{scalar2 - gain, loc2})
	}
	return out
}

// reverse is _reverse_triple_distances.
// HarfBuzz equivalent: hb-subset-instancer-solver.cc:360-361
func (d tripleDistances) reverse() tripleDistances {
	return tripleDistances{negative: d.positive, positive: d.negative}
}

// renormalizeValue renormalizes the normalized value v to the range of
// an axis, considering the pre-normalized distances as well as the new
// axis limits.
// HarfBuzz equivalent: hb-subset-instancer-solver.cc:363-412 (renormalizeValue)
func renormalizeValue(v float32, t triple, distances tripleDistances, extrapolate bool) float32 {
	lower, def, upper := t.minimum, t.middle, t.maximum
	if !(lower <= def && def <= upper) {
		return hbMin(hbMax(v, -1), 1)
	}
	if !extrapolate {
		v = hbMin(hbMax(v, lower), upper)
	}
	if v == def {
		return 0
	}
	if def < 0 {
		return -renormalizeValue(-v, t.reverseNegate(), distances.reverse(), extrapolate)
	}

	// default >= 0 and v != default
	if v > def {
		positiveRange := upper - def
		if positiveRange == 0 {
			return 1
		}
		return (v - def) / positiveRange
	}

	// v < def
	if lower >= 0 {
		negativeRange := def - lower
		if negativeRange == 0 {
			return -1
		}
		return (v - def) / negativeRange
	}

	// lower < 0 and v < default
	totalDistance := float32(distances.negative*(-lower)) + float32(distances.positive*def)
	if totalDistance == 0 {
		return 0
	}
	var vDistance float32
	if v >= 0 {
		vDistance = (def - v) * distances.positive
	} else {
		vDistance = float32((-v)*distances.negative) + float32(distances.positive*def)
	}
	return (-vDistance) / totalDistance
}

// rebaseTent solves how to represent tent (lower, peak, upper) under the
// new axis limits (axisMin, axisDefault, axisMax), all in normalized
// coordinates; the tent values can be outside -1..+1. Every solution is a
// scalar to multiply the delta sets with and the new tent, the zero
// triple for a delta set that is always applied. Invalid input gives no
// solution.
// HarfBuzz equivalent: hb-subset-instancer-solver.cc:414-455 (rebase_tent)
func rebaseTent(tent, axisLimit triple, distances tripleDistances) []tentSolution {
	if !(-1 <= axisLimit.minimum && axisLimit.minimum <= axisLimit.middle &&
		axisLimit.middle <= axisLimit.maximum && axisLimit.maximum <= 1) ||
		!(-2 <= tent.minimum && tent.minimum <= tent.middle &&
			tent.middle <= tent.maximum && tent.maximum <= 2) ||
		tent.middle == 0 {
		return nil
	}

	sols := solve(tent, axisLimit, false)

	n := func(v float32) float32 { return renormalizeValue(v, axisLimit, distances, true) }

	var out []tentSolution
	for _, s := range sols {
		if s.scalar == 0 {
			continue
		}
		if s.tent == (triple{}) {
			out = append(out, s)
			continue
		}
		t := s.tent
		out = append(out, tentSolution{s.scalar, triple{n(t.minimum), n(t.middle), n(t.maximum)}})
	}
	return out
}
