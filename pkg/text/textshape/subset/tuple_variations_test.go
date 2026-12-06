package subset

import (
	"bytes"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Ported from HarfBuzz' src/test-tuple-varstore.cc (main d7964c5c1).

var tagWght = ot.MakeTag('w', 'g', 'h', 't')

// testCvarData is the cvar table of Muli-ABC.ttf.
var testCvarData = []byte{
	0x00, 0x01, 0x00, 0x00, 0x00, 0x02, 0x00, 0x14, 0x00, 0x51, 0xa0, 0x00, 0xc0, 0x00, 0x00, 0x54,
	0xa0, 0x00, 0x40, 0x00, 0x2a, 0x29, 0x17, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
	0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
	0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
	0x0d, 0xff, 0x00, 0xfd, 0x01, 0x00, 0xff, 0x00, 0xfd, 0x01, 0x00, 0xdb, 0xdb, 0xe6, 0xe6, 0x82,
	0x00, 0xfd, 0x84, 0x06, 0xfd, 0x00, 0x02, 0xe3, 0xe3, 0xec, 0xec, 0x82, 0x04, 0x01, 0xe3, 0xe3,
	0xec, 0xec, 0x82, 0x00, 0x01, 0x2a, 0x29, 0x17, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
	0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
	0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01, 0x01,
	0x01, 0x0d, 0x01, 0x00, 0x05, 0xfd, 0x00, 0x01, 0x00, 0x05, 0xfd, 0x00, 0x61, 0x61, 0x44, 0x44,
	0x82, 0x00, 0x05, 0x81, 0x09, 0x01, 0xff, 0x01, 0x07, 0xff, 0xfb, 0x49, 0x49, 0x35, 0x35, 0x82,
	0x04, 0xff, 0x49, 0x49, 0x35, 0x35, 0x82, 0x00, 0xff,
}

// HarfBuzz equivalent: test_iup_shifted_default in test-tuple-varstore.cc
// (#6462: a fractional shift makes distinct reference coordinates round
// to the same glyf coordinate; IUP must not infer against the fractional
// base).
func TestIUPShiftedDefault(t *testing.T) {
	positions := [][2]float32{{0, 1000}, {1000, 1000}, {1000, 0}, {0, 0}}
	deltas := []float32{499, 500, 500, 500}
	for axis := 0; axis < 2; axis++ {
		for _, sign := range []float32{1, -1} {
			points := make([]ot.ContourPoint, 8)
			for i := 0; i < 4; i++ {
				points[i] = ot.ContourPoint{X: sign * positions[i][axis], Y: sign * positions[i][1-axis]}
			}
			points[3].IsEndPoint = true
			// Fractional phantom positions must survive the optimization
			// unchanged.
			for i := 4; i < 8; i++ {
				points[i] = ot.ContourPoint{X: float32(i) + 0.25, Y: float32(i) + 0.75}
			}
			tuple := tupleDelta{
				axisTuples: axisTuples{tagWght: {0, 1, 1}},
				indices:    make([]bool, 8),
				deltasX:    make([]float32, 8),
				deltasY:    make([]float32, 8),
			}
			for i := 0; i < 8; i++ {
				tuple.indices[i] = true
				if i < 4 && axis == 0 {
					tuple.deltasX[i] = sign * deltas[i]
				}
				if i < 4 && axis == 1 {
					tuple.deltasY[i] = sign * deltas[i]
				}
			}
			vars := tupleVariations{tupleVars: []tupleDelta{tuple}}
			limits := map[ot.Tag]triple{tagWght: {0.002, 0.002, 1}}
			distances := map[ot.Tag]tripleDistances{tagWght: {1, 1}}
			var scratch iupScratch
			if !vars.instantiateTuples(limits, distances, points, true, &scratch) {
				t.Fatal("instantiate failed")
			}
			if len(vars.tupleVars) != 1 {
				t.Fatalf("got %d tuples", len(vars.tupleVars))
			}
			result := vars.tupleVars[0]
			for i := 0; i < 4; i++ {
				if !result.indices[i] {
					t.Errorf("axis %d sign %g: point %d not referenced", axis, sign, i)
				}
				d := result.deltasX[i]
				if axis == 1 {
					d = result.deltasY[i]
				}
				want := sign * 499
				if i == 0 {
					want = sign * 498
				}
				if roundf32(d) != want {
					t.Errorf("axis %d sign %g: delta %d = %g, want %g", axis, sign, i, roundf32(d), want)
				}
			}
			for i := 4; i < 8; i++ {
				if points[i].X != float32(i)+0.25 || points[i].Y != float32(i)+0.75 {
					t.Errorf("phantom point %d changed: %v", i, points[i])
				}
			}
		}
	}
}

// HarfBuzz equivalent: test_iup_no_forced_point in test-tuple-varstore.cc
// (deltas that grow linearly force no point; the optimizer keeps the two
// extremes and one more point for every seven in between).
func TestIUPNoForcedPoint(t *testing.T) {
	for _, count := range []int{8, 512} {
		for rotation := 0; rotation < count; rotation++ {
			points := make([]ot.ContourPoint, count+4)
			xDeltas := make([]int, count+4)
			yDeltas := make([]int, count+4)
			for i := 0; i < count; i++ {
				x := (i + rotation) % count
				points[i] = ot.ContourPoint{X: float32(x), IsEndPoint: i == count-1}
				xDeltas[i] = 10 * x
			}
			var scratch iupScratch
			opt, ok := iupDeltaOptimize(points, xDeltas, yDeltas, 0, &scratch)
			if !ok || len(opt) != count+4 {
				t.Fatalf("count %d rotation %d: optimize failed", count, rotation)
			}
			refCount := 0
			for i := 0; i < count; i++ {
				x := (i + rotation) % count
				if (x == 0 || x == count-1) && !opt[i] {
					t.Fatalf("count %d rotation %d: extreme %d not referenced", count, rotation, i)
				}
				if opt[i] {
					refCount++
				}
			}
			if refCount != 2+(count-2)/7 {
				t.Fatalf("count %d rotation %d: %d references, want %d", count, rotation, refCount, 2+(count-2)/7)
			}
		}
	}
}

// HarfBuzz equivalent: test_decompile_cvar in test-tuple-varstore.cc
func TestDecompileCvar(t *testing.T) {
	axisIdxTagMap := map[int]ot.Tag{0: tagWght}
	var sharedIndices []int
	// The C string literal carries a trailing NUL into var_data_bytes.
	data := append(append([]byte(nil), testCvarData...), 0)
	it, ok := newTupleIterator(data, cvarVersionSize, 1, &sharedIndices)
	if !ok {
		t.Fatal("tuple iterator")
	}
	tv, ok := decompileTupleVariations(it, 65, false, axisIdxTagMap, sharedIndices, nil, false)
	if !ok || len(tv.tupleVars) != 2 {
		t.Fatalf("decompile: ok %v, %d tuples", ok, len(tv.tupleVars))
	}
	for i := 0; i < 2; i++ {
		v := tv.tupleVars[i]
		if len(v.axisTuples) != 1 || len(v.deltasY) != 0 || len(v.indices) != 65 || len(v.deltasX) != 65 {
			t.Fatalf("tuple %d: %d axes, %d y deltas, %d indices", i, len(v.axisTuples), len(v.deltasY), len(v.indices))
		}
	}
	if tv.tupleVars[0].axisTuples[tagWght] != (triple{-1, -1, 0}) || tv.tupleVars[1].axisTuples[tagWght] != (triple{0, 1, 1}) {
		t.Fatalf("regions %v %v", tv.tupleVars[0].axisTuples, tv.tupleVars[1].axisTuples)
	}
	deltas1 := []float32{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, -1, 0, -3, 1, 0, -1, 0, -3, 1, 0, -37, -37, -26, -26, 0, 0, 0, -3, 0, 0, 0, 0, 0, -3, 0, 2, -29, -29, -20, -20, 0, 0, 0, 1, -29, -29, -20, -20, 0, 0, 0, 1}
	deltas2 := []float32{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 5, -3, 0, 1, 0, 5, -3, 0, 97, 97, 68, 68, 0, 0, 0, 5, 0, 0, 1, -1, 1, 7, -1, -5, 73, 73, 53, 53, 0, 0, 0, -1, 73, 73, 53, 53, 0, 0, 0, -1}
	check := func(v tupleDelta, want []float32, round bool) {
		t.Helper()
		for i := 0; i < 65; i++ {
			if i < 23 {
				if v.indices[i] {
					t.Fatalf("point %d referenced", i)
				}
				continue
			}
			d := v.deltasX[i]
			if round {
				d = roundf32(d)
			}
			if !v.indices[i] || d != want[i] {
				t.Fatalf("point %d: ref %v delta %g, want %g", i, v.indices[i], d, want[i])
			}
		}
	}
	check(tv.tupleVars[0], deltas1, false)
	check(tv.tupleVars[1], deltas2, false)

	// partial instancing wght=300:800
	location := map[ot.Tag]triple{tagWght: {-0.512817, 0, 0.700012}}
	distances := map[ot.Tag]tripleDistances{tagWght: {1, 1}}
	if !tv.instantiateTuples(location, distances, nil, false, nil) {
		t.Fatal("instantiate")
	}
	if len(tv.tupleVars) != 2 || tv.tupleVars[0].axisTuples[tagWght] != (triple{-1, -1, 0}) || tv.tupleVars[1].axisTuples[tagWght] != (triple{0, 1, 1}) {
		t.Fatalf("instanced regions: %d tuples", len(tv.tupleVars))
	}
	rounded1 := []float32{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, -1, 0, -2, 1, 0, -1, 0, -2, 1, 0, -19, -19, -13, -13, 0, 0, 0, -2, 0, 0, 0, 0, 0, -2, 0, 1, -15, -15, -10, -10, 0, 0, 0, 1, -15, -15, -10, -10, 0, 0, 0, 1}
	rounded2 := []float32{0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 1, 0, 4, -2, 0, 1, 0, 4, -2, 0, 68, 68, 48, 48, 0, 0, 0, 4, 0, 0, 1, -1, 1, 5, -1, -4, 51, 51, 37, 37, 0, 0, 0, -1, 51, 51, 37, 37, 0, 0, 0, -1}
	check(tv.tupleVars[0], rounded1, true)
	check(tv.tupleVars[1], rounded2, true)

	if !tv.compileBytes(map[int]int{0: 0}, axisIdxTagMap, false, false, nil) {
		t.Fatal("compile")
	}
	for i, want := range [][]byte{{0x00, 0x51, 0xa0, 0x00, 0xc0, 0x00}, {0x00, 0x54, 0xa0, 0x00, 0x40, 0x00}} {
		if got := tv.tupleVars[i].compiledTupleHeader; !bytes.Equal(got, want) {
			t.Errorf("header %d: % x, want % x", i, got, want)
		}
	}
	deltasBytes := [][]byte{
		{0x0d, 0xff, 0x00, 0xfe, 0x01, 0x00, 0xff, 0x00, 0xfe, 0x01, 0x00, 0xed, 0xed, 0xf3, 0xf3, 0x82, 0x00, 0xfe, 0x84, 0x06, 0xfe, 0x00, 0x01, 0xf1, 0xf1, 0xf6, 0xf6, 0x82, 0x04, 0x01, 0xf1, 0xf1, 0xf6, 0xf6, 0x82, 0x00, 0x01},
		{0x0d, 0x01, 0x00, 0x04, 0xfe, 0x00, 0x01, 0x00, 0x04, 0xfe, 0x00, 0x44, 0x44, 0x30, 0x30, 0x82, 0x00, 0x04, 0x81, 0x09, 0x01, 0xff, 0x01, 0x05, 0xff, 0xfc, 0x33, 0x33, 0x25, 0x25, 0x82, 0x04, 0xff, 0x33, 0x33, 0x25, 0x25, 0x82, 0x00, 0xff},
	}
	for i, want := range deltasBytes {
		if got := tv.tupleVars[i].compiledDeltas; !bytes.Equal(got, want) {
			t.Errorf("deltas %d: % x, want % x", i, got, want)
		}
	}
}
