package subset

// IUP delta optimization: the smallest set of points of each contour
// whose deltas let IUP (interpolate untouched points) reproduce all
// deltas within a tolerance. HarfBuzz' port of fontTools'
// varLib/iup.py returns the referenced points instead of the deltas.

import (
	"math"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// iupMaxLookback is MAX_LOOKBACK.
const iupMaxLookback = 8

// iupPageBits is hb_bit_page_t::PAGE_BITS, the capacity of hb_iup_set_t.
const iupPageBits = 512

// iupSet is hb_iup_set_t (an hb_bit_page_t): a set of point indices
// below 512, iterated in ascending order.
type iupSet [iupPageBits / 64]uint64

func (s *iupSet) add(i int)      { s[i/64] |= 1 << (i % 64) }
func (s *iupSet) has(i int) bool { return i >= 0 && i < iupPageBits && s[i/64]&(1<<(i%64)) != 0 }
func (s *iupSet) isEmpty() bool {
	for _, w := range s {
		if w != 0 {
			return false
		}
	}
	return true
}
func (s *iupSet) population() int {
	n := 0
	for i := 0; i < iupPageBits; i++ {
		if s.has(i) {
			n++
		}
	}
	return n
}
func (s *iupSet) getMax() int {
	for i := iupPageBits - 1; i >= 0; i-- {
		if s.has(i) {
			return i
		}
	}
	return -1
}
func (s *iupSet) members() []int {
	var out []int
	for i := 0; i < iupPageBits; i++ {
		if s.has(i) {
			out = append(out, i)
		}
	}
	return out
}

// iupScratch holds the interpolation buffers reused across contours.
// HarfBuzz equivalent: iup_scratch_t in hb-subset-instancer-iup.hh
type iupScratch struct {
	interpX, interpY []float64
}

// iupContourBoundForcedSet returns the points that must be referenced
// because IUP cannot reach their deltas from their neighbors.
// HarfBuzz equivalent: _iup_contour_bound_forced_set in
// hb-subset-instancer-iup.cc:39-131
func iupContourBoundForcedSet(points []ot.ContourPoint, xDeltas, yDeltas []int, tolerance float64) iupSet {
	var forced iupSet
	n := len(points)
	nextI := 0
	for i := n - 1; i >= 0; i-- {
		lastI := (n + i - 1) % n
		for j := 0; j < 2; j++ {
			var cj, lcj, ncj, dj, ldj, ndj float64
			if j == 0 {
				cj, dj = float64(points[i].X), float64(xDeltas[i])
				lcj, ldj = float64(points[lastI].X), float64(xDeltas[lastI])
				ncj, ndj = float64(points[nextI].X), float64(xDeltas[nextI])
			} else {
				cj, dj = float64(points[i].Y), float64(yDeltas[i])
				lcj, ldj = float64(points[lastI].Y), float64(yDeltas[lastI])
				ncj, ndj = float64(points[nextI].Y), float64(yDeltas[nextI])
			}
			var c1, c2, d1, d2 float64
			if lcj <= ncj {
				c1, c2, d1, d2 = lcj, ncj, ldj, ndj
			} else {
				c1, c2, d1, d2 = ncj, lcj, ndj, ldj
			}
			force := false
			if c1 == c2 {
				if math.Abs(d1-d2) > tolerance && math.Abs(dj) > tolerance {
					force = true
				}
			} else if c1 <= cj && cj <= c2 {
				if !(min(d1, d2)-tolerance <= dj && dj <= max(d1, d2)+tolerance) {
					force = true
				}
			} else if d1 != d2 {
				if cj < c1 {
					if math.Abs(dj) > tolerance && math.Abs(dj-d1) > tolerance &&
						((dj-tolerance < d1) != (d1 < d2)) {
						force = true
					}
				} else {
					if math.Abs(dj) > tolerance && math.Abs(dj-d2) > tolerance &&
						((d2 < dj+tolerance) != (d1 < d2)) {
						force = true
					}
				}
			}
			if force {
				forced.add(i)
				break
			}
		}
		nextI = i
	}
	return forced
}

// rotateSlice returns a rotated right by k (negative k rotates left).
// HarfBuzz equivalent: rotate_array in hb-subset-instancer-iup.cc:133-152
func rotateSlice[T any](a []T, k int) []T {
	n := len(a)
	if n == 0 {
		return nil
	}
	if k < 0 {
		k = n - (-k)%n
	} else {
		k %= n
	}
	out := make([]T, 0, n)
	out = append(out, a[n-k:]...)
	return append(out, a[:n-k]...)
}

// rotateSet rotates the members of a set by k modulo n.
// HarfBuzz equivalent: rotate_set in hb-subset-instancer-iup.cc:154-174
func rotateSet(s iupSet, k, n int) (iupSet, bool) {
	if n == 0 {
		return s, false
	}
	k %= n
	if k < 0 {
		k = n + k
	}
	if k == 0 {
		return s, true
	}
	var out iupSet
	for _, v := range s.members() {
		out.add((v + k) % n)
	}
	return out, true
}

// iupSegment interpolates the deltas of the points between p1 and p2
// and fails as soon as one is off by more than the tolerance.
// HarfBuzz equivalent: _iup_segment in hb-subset-instancer-iup.cc:176-251
func iupSegment(points []ot.ContourPoint, xDeltas, yDeltas []int, p1, p2 ot.ContourPoint,
	p1dx, p2dx, p1dy, p2dy int, toleranceSq float64, s *iupScratch) bool {
	n := len(points)
	if cap(s.interpX) < n {
		s.interpX = make([]float64, n)
		s.interpY = make([]float64, n)
	}
	s.interpX, s.interpY = s.interpX[:n], s.interpY[:n]
	for j := 0; j < 2; j++ {
		var x1, x2, d1, d2 float64
		var in []int
		var out []float64
		coord := func(p ot.ContourPoint) float64 { return float64(p.X) }
		if j == 0 {
			x1, x2, d1, d2 = float64(p1.X), float64(p2.X), float64(p1dx), float64(p2dx)
			in, out = xDeltas, s.interpX
		} else {
			x1, x2, d1, d2 = float64(p1.Y), float64(p2.Y), float64(p1dy), float64(p2dy)
			in, out = yDeltas, s.interpY
			coord = func(p ot.ContourPoint) float64 { return float64(p.Y) }
		}
		if x1 == x2 {
			v := 0.0
			if d1 == d2 {
				v = d1
			}
			for i := 0; i < n; i++ {
				out[i] = v
			}
			continue
		}
		if x1 > x2 {
			x1, x2 = x2, x1
			d1, d2 = d2, d1
		}
		scale := (d2 - d1) / (x2 - x1)
		for i := 0; i < n; i++ {
			x := coord(points[i])
			var d float64
			if x <= x1 {
				d = d1
			} else if x >= x2 {
				d = d2
			} else {
				d = d1 + float64((x-x1)*scale)
			}
			out[i] = d
			err := d - float64(in[i])
			if float64(err*err) > toleranceSq {
				return false
			}
		}
	}
	return true
}

// canIUPInBetween tells whether the points between p1 and p2 can be
// interpolated within the tolerance.
// HarfBuzz equivalent: _can_iup_in_between in hb-subset-instancer-iup.cc:253-281
func canIUPInBetween(points []ot.ContourPoint, xDeltas, yDeltas []int, p1, p2 ot.ContourPoint,
	p1dx, p2dx, p1dy, p2dy int, toleranceSq float64, s *iupScratch) bool {
	if !iupSegment(points, xDeltas, yDeltas, p1, p2, p1dx, p2dx, p1dy, p2dy, toleranceSq, s) {
		return false
	}
	for i := range points {
		dx := float64(xDeltas[i]) - s.interpX[i]
		dy := float64(yDeltas[i]) - s.interpY[i]
		if float64(dx*dx)+float64(dy*dy) > toleranceSq {
			return false
		}
	}
	return true
}

// iupContourOptimizeDP is the dynamic program: costs[i] is the number of
// referenced points up to i, chain[i] the previous referenced point.
// HarfBuzz equivalent: _iup_contour_optimize_dp in
// hb-subset-instancer-iup.cc:283-348
func iupContourOptimizeDP(points []ot.ContourPoint, xDeltas, yDeltas []int, forced iupSet,
	toleranceSq float64, lookback int, s *iupScratch) (costs []int, chain []int) {
	n := len(points)
	costs = make([]int, n)
	chain = make([]int, n)
	lookback = min(lookback, iupMaxLookback)
	for i := 0; i < n; i++ {
		bestCost := 1
		if i > 0 {
			bestCost = costs[i-1] + 1
		}
		costs[i] = bestCost
		chain[i] = i - 1
		if i > 0 && forced.has(i-1) {
			continue
		}
		lookbackIndex := max(i-lookback+1, -1)
		for j := i - 2; j >= lookbackIndex; j-- {
			cost := 1
			if j != -1 {
				cost = costs[j] + 1
			}
			numPoints := i - j - 1
			p1 := j
			if j == -1 {
				p1 = n - 1
			}
			if cost < bestCost &&
				canIUPInBetween(points[j+1:j+1+numPoints], xDeltas[j+1:j+1+numPoints], yDeltas[j+1:j+1+numPoints],
					points[p1], points[i], xDeltas[p1], xDeltas[i], yDeltas[p1], yDeltas[i], toleranceSq, s) {
				bestCost = cost
				costs[i] = bestCost
				chain[i] = j
			}
			if j > 0 && forced.has(j) {
				break
			}
		}
	}
	return costs, chain
}

// iupContourOptimize sets the referenced points of one contour in
// optIndices.
// HarfBuzz equivalent: _iup_contour_optimize in
// hb-subset-instancer-iup.cc:350-550
func iupContourOptimize(points []ot.ContourPoint, xDeltas, yDeltas []int, optIndices []bool,
	tolerance float64, s *iupScratch) bool {
	n := len(points)
	if len(optIndices) != n || len(xDeltas) != n || len(yDeltas) != n {
		return false
	}
	if n > iupPageBits {
		for i := range optIndices {
			optIndices[i] = true
		}
		return true
	}
	allWithinTolerance := true
	toleranceSq := tolerance * tolerance
	for i := 0; i < n; i++ {
		dx, dy := float64(xDeltas[i]), float64(yDeltas[i])
		if float64(dx*dx)+float64(dy*dy) > toleranceSq {
			allWithinTolerance = false
			break
		}
	}
	if allWithinTolerance {
		return true
	}
	if n == 1 {
		optIndices[0] = true
		return true
	}
	allEqual := true
	for i := 1; i < n; i++ {
		if xDeltas[i] != xDeltas[0] || yDeltas[i] != yDeltas[0] {
			allEqual = false
			break
		}
	}
	if allEqual {
		optIndices[0] = true
		return true
	}

	forced := iupContourBoundForcedSet(points, xDeltas, yDeltas, tolerance)
	if !forced.isEmpty() {
		k := n - 1 - forced.getMax()
		if k < 0 {
			return false
		}
		rotPoints := rotateSlice(points, k)
		rotX := rotateSlice(xDeltas, k)
		rotY := rotateSlice(yDeltas, k)
		rotForced, ok := rotateSet(forced, k, n)
		if !ok {
			return false
		}
		_, chain := iupContourOptimizeDP(rotPoints, rotX, rotY, rotForced, toleranceSq, n, s)
		var solution iupSet
		for index := n - 1; index != -1; index = chain[index] {
			solution.add(index)
		}
		if solution.isEmpty() || forced.population() > solution.population() {
			return false
		}
		for _, i := range solution.members() {
			optIndices[i] = true
		}
		rot := rotateSlice(optIndices, -k)
		copy(optIndices, rot)
		return true
	}

	repeatPoints := append(append([]ot.ContourPoint(nil), points...), points...)
	repeatX := append(append([]int(nil), xDeltas...), xDeltas...)
	repeatY := append(append([]int(nil), yDeltas...), yDeltas...)
	costs, chain := iupContourOptimizeDP(repeatPoints, repeatX, repeatY, forced, toleranceSq, n, s)

	// The solution that ends at start is valid if its chain goes through
	// start - n; the links form a forest, numbered in pre-order.
	length := len(costs)
	chainSizes := make([]int, length)
	chainOrder := make([]int, length)
	chainNext := make([]int, length)
	for i := length - 1; i >= 0; i-- {
		chainSizes[i]++
		if parent := chain[i]; parent >= 0 {
			chainSizes[parent] += chainSizes[i]
		}
	}
	nextRoot := 0
	for i := 0; i < length; i++ {
		parent := chain[i]
		next := &nextRoot
		if parent >= 0 {
			next = &chainNext[parent]
		}
		chainOrder[i] = *next
		chainNext[i] = *next + 1
		*next += chainSizes[i]
	}
	bestCost := n + 1
	bestStart := n - 1
	for start := n - 1; start < length; start++ {
		lb := start - n
		// unsigned arithmetic in HarfBuzz: chain_order[start] -
		// chain_order[lookback] wraps when negative.
		if lb >= 0 && uint32(chainOrder[start]-chainOrder[lb]) >= uint32(chainSizes[lb]) {
			continue
		}
		costI := 0
		if lb >= 0 {
			costI = costs[lb]
		}
		cost := costs[start] - costI
		if uint32(cost) <= uint32(bestCost) {
			bestStart = start
			bestCost = cost
		}
	}
	for i := bestStart; i > bestStart-n; i = chain[i] {
		optIndices[i%n] = true
	}
	return true
}

// iupDeltaOptimize returns the referenced points of every contour of a
// glyph; the four phantom points are contours of their own.
// HarfBuzz equivalent: iup_delta_optimize in hb-subset-instancer-iup.cc:552-599
func iupDeltaOptimize(points []ot.ContourPoint, xDeltas, yDeltas []int, tolerance float64, s *iupScratch) ([]bool, bool) {
	count := len(points)
	optIndices := make([]bool, count)
	var endPoints []int
	if count < 4 {
		for i := 0; i < count; i++ {
			endPoints = append(endPoints, i)
		}
	} else {
		for i := 0; i < count-4; i++ {
			if points[i].IsEndPoint {
				endPoints = append(endPoints, i)
			}
		}
		for i := count - 4; i < count; i++ {
			endPoints = append(endPoints, i)
		}
	}
	start := 0
	for _, end := range endPoints {
		l := end - start + 1
		if !iupContourOptimize(points[start:start+l], xDeltas[start:start+l], yDeltas[start:start+l],
			optIndices[start:start+l], tolerance, s) {
			return nil, false
		}
		start = end + 1
	}
	return optIndices, true
}
