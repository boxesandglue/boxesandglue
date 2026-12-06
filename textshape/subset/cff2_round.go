package subset

import "math"

// cff2Coordinate is an absolute coordinate of a CharString being rounded:
// the sum of the relative operands so far, and for partial instances the
// sum of their deltas per instanced region.
// HarfBuzz equivalent: cff2_cs_rounding_t::coordinate_t in
// hb-subset-cff2-round.hh:15-41
type cff2Coordinate struct {
	value  float64
	deltas []float64
}

// clone copies the coordinate with its deltas.
func (c cff2Coordinate) clone() cff2Coordinate {
	c.deltas = append([]float64(nil), c.deltas...)
	return c
}

// round adds the relative operand *v with its k deltas and replaces them
// by the differences between the rounded new and the rounded previous
// absolute values, with OpenType rounding (floor(x + .5), also for
// negative half-integers). An operand whose rounded deltas are all zero
// no longer varies.
func (c *cff2Coordinate) round(v *float64, b *cff2BlendArg, k int) {
	c.deltas = resizeFloats(c.deltas, k)
	b.deltas = resizeFloats(b.deltas, k)
	previous := c.value
	c.value += *v
	*v = math.Floor(c.value+.5) - math.Floor(previous+.5)
	variable := false
	for r := 0; r < k; r++ {
		previous = c.deltas[r]
		c.deltas[r] += b.deltas[r]
		d := math.Floor(c.deltas[r]+.5) - math.Floor(previous+.5)
		b.deltas[r] = d
		variable = variable || d != 0
	}
	if !variable {
		b.deltas = nil
	}
}

// resizeFloats is hb_vector_t::resize: it keeps the first n values and
// adds zeros.
func resizeFloats(s []float64, n int) []float64 {
	if len(s) >= n {
		return s[:n]
	}
	return append(s, make([]float64, n-len(s))...)
}

// cff2Rounding rounds the operands of a CFF2 instance on absolute
// coordinates, so that rounding errors do not accumulate along a contour
// and stem edges stay in place.
// HarfBuzz equivalent: cff2_cs_rounding_t in hb-subset-cff2-round.hh
// (HarfBuzz de3011962, f30667652)
type cff2Rounding struct {
	point [2]cff2Coordinate
	args  []float64
	blend []cff2BlendArg
	k     int
}

// rnd rounds operand i on coordinate c.
func (r *cff2Rounding) rnd(c *cff2Coordinate, i int) {
	c.round(&r.args[i], &r.blend[i], r.k)
}

// alternating rounds the operands from..to-1 alternately on the x and y
// coordinate, starting with axis.
// HarfBuzz equivalent: cff2_cs_rounding_t::alternating in
// hb-subset-cff2-round.hh:143-151
func (r *cff2Rounding) alternating(from, to, axis int) {
	for i := from; i < to; i++ {
		r.rnd(&r.point[axis], i)
		axis = 1 - axis
	}
}

// round rounds the operands of operator op in place. It reports false
// for an operand count the operator does not take, and for an operator
// it does not expect.
// HarfBuzz equivalent: cff2_cs_rounding_t::round in
// hb-subset-cff2-round.hh:43-140
func (r *cff2Rounding) round(op int, args []float64, blend []cff2BlendArg, k int) bool {
	r.args, r.blend, r.k = args, blend, k
	defer func() { r.args, r.blend = nil, nil }()
	n := len(args)
	axisOf := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	switch op {
	case csOpRmoveto:
		if n != 2 {
			return false
		}
		r.alternating(0, n, 0)
	case csOpHmoveto, csOpVmoveto:
		if n != 1 {
			return false
		}
		axis := axisOf(op == csOpVmoveto)
		r.rnd(&r.point[axis], 0)
	case csOpRlineto:
		if n == 0 || n%2 != 0 {
			return false
		}
		r.alternating(0, n, 0)
	case csOpRrcurveto:
		if n == 0 || n%6 != 0 {
			return false
		}
		r.alternating(0, n, 0)
	case csOpRcurveline:
		if n < 8 || (n-2)%6 != 0 {
			return false
		}
		r.alternating(0, n, 0)
	case csOpRlinecurve:
		if n < 8 || n%2 != 0 {
			return false
		}
		r.alternating(0, n, 0)
	case csOpHlineto, csOpVlineto:
		if n == 0 {
			return false
		}
		r.alternating(0, n, axisOf(op == csOpVlineto))
	case csOpHhcurveto, csOpVvcurveto:
		if n < 4 || n%4 > 1 {
			return false
		}
		axis := axisOf(op == csOpVvcurveto)
		i := 0
		if n&1 != 0 {
			r.rnd(&r.point[1-axis], 0)
			i++
		}
		for ; i < n; i += 4 {
			r.rnd(&r.point[axis], i)
			r.rnd(&r.point[0], i+1)
			r.rnd(&r.point[1], i+2)
			r.rnd(&r.point[axis], i+3)
		}
	case csOpHvcurveto, csOpVhcurveto:
		if n < 4 || n%4 > 1 {
			return false
		}
		axis := axisOf(op == csOpVhcurveto)
		for i := 0; i+4 <= n; i, axis = i+4, 1-axis {
			r.rnd(&r.point[axis], i)
			r.rnd(&r.point[0], i+1)
			r.rnd(&r.point[1], i+2)
			r.rnd(&r.point[1-axis], i+3)
			if i+5 == n {
				r.rnd(&r.point[axis], i+4)
				return true
			}
		}
	case csOpFlex:
		if n != 13 {
			return false
		}
		r.alternating(0, 12, 0)
		// The flex depth is not a coordinate.
		var depth cff2Coordinate
		r.rnd(&depth, 12)
	case csOpHflex, csOpHflex1:
		want := 9
		if op == csOpHflex {
			want = 7
		}
		if n != want {
			return false
		}
		// These operators return to the initial y coordinate.
		y := r.point[1].clone()
		for i := range args {
			var isY bool
			if op == csOpHflex {
				isY = i == 2
			} else {
				isY = i == 1 || i == 3 || i == 7
			}
			r.rnd(&r.point[axisOf(isY)], i)
		}
		r.point[1] = y
	case csOpHstem, csOpHstemhm, csOpVstem, csOpVstemhm, csOpHintmask, csOpCntrmask:
		// Stem operands are successive edges, relative to zero per
		// operator. A mask's operands declare implicit vertical stems.
		if n%2 != 0 {
			return false
		}
		var stem cff2Coordinate
		for i := range args {
			r.rnd(&stem, i)
		}
	default:
		return false
	}
	return true
}
