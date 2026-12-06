package subset

import (
	"math"
	"testing"
)

// solverCheck is one assertion of HarfBuzz' solver test on solution i:
// its scalar (scalar true) or its tent, exact or approx (1e-6).
type solverCheck struct {
	i      int
	scalar bool
	approx bool
	s      float32
	t      triple
}

// solverCases are the cases of HarfBuzz' test-subset-instancer-solver.cc
// (ported from fontTools' Tests/varLib/instancer/solver_test.py),
// generated from that file. renorm cases call renormalizeValue.
var solverCases = []struct {
	renorm      bool
	tent, axis  triple
	dist        tripleDistances
	n           int
	checks      []solverCheck
	value, want float32
}{
	{
		tent: triple{float32(0.0), float32(1.0), float32(1.0)}, axis: triple{float32(0.0), float32(0.0), float32(0.0)}, dist: tripleDistances{1, 1}, n: 0,
	},
	{
		tent: triple{float32(0.0), float32(1.0), float32(1.0)}, axis: triple{float32(0.5), float32(0.5), float32(0.5)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 0.5},
			{i: 0, approx: false, t: triple{}},
		},
	},
	{
		tent: triple{float32(0.3), float32(0.5), float32(0.8)}, axis: triple{float32(0.1), float32(0.2), float32(0.3)}, dist: tripleDistances{1, 1}, n: 0,
	},
	{
		tent: triple{float32(0.3), float32(0.5), float32(0.8)}, axis: triple{float32(0.4), float32(0.2), float32(0.3)}, dist: tripleDistances{1, 1}, n: 0,
	},
	{
		renorm: true, tent: triple{float32(0.4), float32(0.2), float32(0.3)}, value: 0.25, want: 0.25,
	},
	{
		tent: triple{float32(0.0), float32(1.0), float32(1.0)}, axis: triple{float32(-1.0), float32(0.0), float32(0.5)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 0.5},
			{i: 0, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(1.0), float32(1.0)}, axis: triple{float32(-1.0), float32(0.0), float32(0.75)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 0.75},
			{i: 0, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.2), float32(1.0)}, axis: triple{float32(-1.0), float32(0.0), float32(0.8)}, dist: tripleDistances{1, 1}, n: 2,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(0.0), float32(0.25), float32(1.0)}},
			{i: 1, scalar: true, approx: true, s: 0.250},
			{i: 1, approx: false, t: triple{float32(0.25), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.4), float32(1.0)}, axis: triple{float32(-1.0), float32(0.0), float32(0.5)}, dist: tripleDistances{1, 1}, n: 2,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(0.0), float32(0.8), float32(1.0)}},
			{i: 1, scalar: true, approx: true, s: 2.5 / 3},
			{i: 1, approx: false, t: triple{float32(0.8), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.25), float32(1.0)}, axis: triple{float32(-1.0), float32(0.0), float32(0.4)}, dist: tripleDistances{1, 1}, n: 2,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(0.0), float32(0.625), float32(1.0)}},
			{i: 1, scalar: true, approx: true, s: 0.80},
			{i: 1, approx: false, t: triple{float32(0.625), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.25), float32(0.3), float32(1.05)}, axis: triple{float32(0.0), float32(0.2), float32(0.4)}, dist: tripleDistances{1, 1}, n: 2,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: true, t: triple{float32(0.25), float32(0.5), float32(1.0)}},
			{i: 1, scalar: true, approx: true, s: 2.6 / 3},
			{i: 1, approx: true, t: triple{float32(0.5), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.25), float32(0.5), float32(1.0)}, axis: triple{float32(0.0), float32(0.25), float32(0.5)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.5), float32(1.0)}, axis: triple{float32(0.0), float32(0.5), float32(1.0)}, dist: tripleDistances{1, 1}, n: 3,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: -1.0},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
			{i: 2, scalar: true, approx: false, s: -1.0},
			{i: 2, approx: false, t: triple{float32(-1.0), float32(-1.0), float32(0.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.5), float32(1.0)}, axis: triple{float32(0.0), float32(0.5), float32(0.75)}, dist: tripleDistances{1, 1}, n: 3,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: -0.5},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
			{i: 2, scalar: true, approx: false, s: -1.0},
			{i: 2, approx: false, t: triple{float32(-1.0), float32(-1.0), float32(0.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.50), float32(1.0)}, axis: triple{float32(0.0), float32(0.25), float32(0.8)}, dist: tripleDistances{1, 1}, n: 4,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 0.5},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: 0.5},
			{i: 1, approx: true, t: triple{float32(0.0), float32(0.454545), float32(0.909091)}},
			{i: 2, scalar: true, approx: true, s: -0.1},
			{i: 2, approx: true, t: triple{float32(0.909091), float32(1.0), float32(1.0)}},
			{i: 3, scalar: true, approx: false, s: -0.5},
			{i: 3, approx: false, t: triple{float32(-1.0), float32(-1.0), float32(0.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.5), float32(2.0)}, axis: triple{float32(0.2), float32(0.5), float32(0.8)}, dist: tripleDistances{1, 1}, n: 3,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: true, s: -0.2},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
			{i: 2, scalar: true, approx: true, s: -0.6},
			{i: 2, approx: true, t: triple{float32(-1.0), float32(-1.0), float32(0.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.5), float32(2.0)}, axis: triple{float32(0.2), float32(0.5), float32(1.0)}, dist: tripleDistances{1, 1}, n: 3,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: true, s: -1.0 / 3},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
			{i: 2, scalar: true, approx: true, s: -0.6},
			{i: 2, approx: true, t: triple{float32(-1.0), float32(-1.0), float32(0.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.5), float32(1.0)}, axis: triple{float32(0.25), float32(0.25), float32(0.75)}, dist: tripleDistances{1, 1}, n: 2,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 0.5},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: 0.5},
			{i: 1, approx: false, t: triple{float32(0.0), float32(0.5), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.5), float32(1.0)}, axis: triple{float32(0.0), float32(0.25), float32(0.5)}, dist: tripleDistances{1, 1}, n: 3,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 0.5},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: 0.5},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
			{i: 2, scalar: true, approx: false, s: -0.5},
			{i: 2, approx: false, t: triple{float32(-1.0), float32(-1.0), float32(0.0)}},
		},
	},
	{
		tent: triple{float32(0.05), float32(0.55), float32(1.0)}, axis: triple{float32(0.0), float32(0.25), float32(0.5)}, dist: tripleDistances{1, 1}, n: 4,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: true, s: 0.4},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: true, s: 0.5},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
			{i: 2, scalar: true, approx: true, s: -0.4},
			{i: 2, approx: false, t: triple{float32(-1.0), float32(-0.8), float32(0.0)}},
			{i: 3, scalar: true, approx: true, s: -0.4},
			{i: 3, approx: false, t: triple{float32(-1.0), float32(-1.0), float32(-0.8)}},
		},
	},
	{
		tent: triple{float32(-1.0), float32(-0.55), float32(-0.05)}, axis: triple{float32(-0.5), float32(-0.25), float32(0.0)}, dist: tripleDistances{1, 1}, n: 4,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: true, s: 0.4},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: true, s: 0.5},
			{i: 1, approx: false, t: triple{float32(-1.0), float32(-1.0), float32(0.0)}},
			{i: 2, scalar: true, approx: true, s: -0.4},
			{i: 2, approx: false, t: triple{float32(0.0), float32(0.8), float32(1.0)}},
			{i: 3, scalar: true, approx: true, s: -0.4},
			{i: 3, approx: false, t: triple{float32(0.8), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.5), float32(0.5), float32(0.5)}, axis: triple{float32(0.5), float32(0.5), float32(0.5)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
		},
	},
	{
		tent: triple{float32(0.3), float32(0.5), float32(0.7)}, axis: triple{float32(0.1), float32(0.5), float32(0.9)}, dist: tripleDistances{1, 1}, n: 5,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: -1.0},
			{i: 1, approx: true, t: triple{float32(0.0), float32(0.5), float32(1.0)}},
			{i: 2, scalar: true, approx: false, s: -1.0},
			{i: 2, approx: true, t: triple{float32(0.5), float32(1.0), float32(1.0)}},
			{i: 3, scalar: true, approx: false, s: -1.0},
			{i: 3, approx: true, t: triple{float32(-1.0), float32(-0.5), float32(0.0)}},
			{i: 4, scalar: true, approx: false, s: -1.0},
			{i: 4, approx: true, t: triple{float32(-1.0), float32(-1.0), float32(-0.5)}},
		},
	},
	{
		tent: triple{float32(0.5), float32(0.5), float32(0.5)}, axis: triple{float32(0.25), float32(0.25), float32(0.5)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(1.0), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.5), float32(0.5), float32(0.5)}, axis: triple{float32(0.25), float32(0.35), float32(0.5)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(1.0), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.5), float32(0.5), float32(0.55)}, axis: triple{float32(0.25), float32(0.35), float32(0.5)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(1.0), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.5), float32(0.5), float32(1.0)}, axis: triple{float32(0.5), float32(0.5), float32(1.0)}, dist: tripleDistances{1, 1}, n: 2,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: -1.0},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.25), float32(0.5), float32(1.0)}, axis: triple{float32(0.5), float32(0.5), float32(1.0)}, dist: tripleDistances{1, 1}, n: 2,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: -1.0},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.2), float32(1.0)}, axis: triple{float32(0.0), float32(0.0), float32(0.5)}, dist: tripleDistances{1, 1}, n: 2,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(0.0), float32(0.4), float32(1.0)}},
			{i: 1, scalar: true, approx: false, s: 0.625},
			{i: 1, approx: false, t: triple{float32(0.4), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(0.5), float32(1.0)}, axis: triple{float32(-1.0), float32(0.25), float32(1.0)}, dist: tripleDistances{1, 1}, n: 5,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 0.5},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: 0.5},
			{i: 1, approx: false, t: triple{float32(0.0), float32(1.0 / 3), float32(2.0 / 3)}},
			{i: 2, scalar: true, approx: false, s: -0.5},
			{i: 2, approx: false, t: triple{float32(2.0 / 3), float32(1.0), float32(1.0)}},
			{i: 3, scalar: true, approx: false, s: -0.5},
			{i: 3, approx: false, t: triple{float32(-1.0), float32(-0.2), float32(0.0)}},
			{i: 4, scalar: true, approx: false, s: -0.5},
			{i: 4, approx: false, t: triple{float32(-1.0), float32(-1.0), float32(-0.2)}},
		},
	},
	{
		tent: triple{float32(0.5), float32(0.5), float32(0.5)}, axis: triple{float32(0.0), float32(0.5), float32(1.0)}, dist: tripleDistances{1, 1}, n: 5,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{}},
			{i: 1, scalar: true, approx: false, s: -1.0},
			{i: 1, approx: false, t: triple{float32(0.0), float32(2.0 / 16384), float32(1.0)}},
			{i: 2, scalar: true, approx: false, s: -1.0},
			{i: 2, approx: false, t: triple{float32(2.0 / 16384), float32(1.0), float32(1.0)}},
			{i: 3, scalar: true, approx: false, s: -1.0},
			{i: 3, approx: false, t: triple{float32(-1.0), float32(-2.0 / 16384), float32(0.0)}},
			{i: 4, scalar: true, approx: false, s: -1.0},
			{i: 4, approx: false, t: triple{float32(-1.0), float32(-1.0), float32(-2.0 / 16384)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(1.0), float32(1.0)}, axis: triple{float32(-1.0), float32(-0.5), float32(1.0)}, dist: tripleDistances{1, 1}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(1.0 / 3), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.0), float32(1.0), float32(1.0)}, axis: triple{float32(-1.0), float32(-0.5), float32(1.0)}, dist: tripleDistances{2.0, 1.0}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: false, t: triple{float32(0.5), float32(1.0), float32(1.0)}},
		},
	},
	{
		tent: triple{float32(0.6), float32(0.7), float32(0.8)}, axis: triple{float32(-1.0), float32(0.2), float32(1.0)}, dist: tripleDistances{1.0, 1.0}, n: 1,
		checks: []solverCheck{
			{i: 0, scalar: true, approx: false, s: 1.0},
			{i: 0, approx: true, t: triple{float32(0.5), float32(0.625), float32(0.75)}},
		},
	},
}

func approxSolver(a, b float32) bool { return math.Abs(float64(a-b)) < 0.000001 }

// TestRebaseTent runs HarfBuzz' solver test.
// HarfBuzz equivalent: test-subset-instancer-solver.cc
func TestRebaseTent(t *testing.T) {
	for k, c := range solverCases {
		if c.renorm {
			if got := renormalizeValue(c.value, c.tent, c.dist, true); !approxSolver(got, c.want) {
				t.Errorf("case %d: renormalizeValue = %v, want %v", k, got, c.want)
			}
			continue
		}
		out := rebaseTent(c.tent, c.axis, c.dist)
		if len(out) != c.n {
			t.Errorf("case %d: tent %v axis %v: %d solutions %v, want %d", k, c.tent, c.axis, len(out), out, c.n)
			continue
		}
		for _, ch := range c.checks {
			got := out[ch.i]
			switch {
			case ch.scalar && ch.approx:
				if !approxSolver(got.scalar, ch.s) {
					t.Errorf("case %d: out[%d].scalar = %v, want ~%v", k, ch.i, got.scalar, ch.s)
				}
			case ch.scalar:
				if got.scalar != ch.s {
					t.Errorf("case %d: out[%d].scalar = %v, want %v", k, ch.i, got.scalar, ch.s)
				}
			case ch.approx:
				if !approxSolver(got.tent.minimum, ch.t.minimum) || !approxSolver(got.tent.middle, ch.t.middle) || !approxSolver(got.tent.maximum, ch.t.maximum) {
					t.Errorf("case %d: out[%d].tent = %v, want ~%v", k, ch.i, got.tent, ch.t)
				}
			default:
				if got.tent != ch.t {
					t.Errorf("case %d: out[%d].tent = %v, want %v", k, ch.i, got.tent, ch.t)
				}
			}
		}
	}
}
