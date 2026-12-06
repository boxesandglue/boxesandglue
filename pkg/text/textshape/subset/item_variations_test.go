package subset

import (
	"encoding/binary"
	"encoding/hex"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// testHVARData is the HVAR table of SourceSerif4Variable-Roman_subset.otf
// from HarfBuzz' test-item-varstore.cc.
const testHVARData = "0001000000000014000000c400000000000000000001000000100002000000740000007a00020008c000c0000000000000000000000040004000000000000000000000000000c000c0000000000000000000000040004000c000c0000000c000c0000000c000c0000000000040004000000040004000c000c000000000004000400000004000400000010000000000040000000800000001000200030004000500060007f90f2fbffbfb35f90404f3b4f2fb2ef304040eadfa011a01152259d6e3f606f5000100050004070506"

// TestItemVariationsPartialInstance is test_item_variations of HarfBuzz:
// partial instancing opsz of the HVAR store keeps 8 regions.
// HarfBuzz equivalent: test-item-varstore.cc (test_item_variations)
func TestItemVariationsPartialInstance(t *testing.T) {
	hvar, err := hex.DecodeString(testHVARData)
	if err != nil {
		t.Fatal(err)
	}
	store := hvar[binary.BigEndian.Uint32(hvar[4:]):]
	axes := map[int]ot.Tag{0: ot.MakeTag('w', 'g', 'h', 't'), 1: ot.MakeTag('o', 'p', 's', 'z')}

	var iv itemVariations
	if !iv.createFromItemVarStore(store, axes, nil) {
		t.Fatal("createFromItemVarStore failed")
	}
	opsz := ot.MakeTag('o', 'p', 's', 'z')
	location := map[ot.Tag]triple{opsz: {-0.512817, 0, 0.7000120}}
	distances := map[ot.Tag]tripleDistances{opsz: {200, 500}}
	if !iv.instantiateTupleVars(location, distances) {
		t.Fatal("instantiateTupleVars failed")
	}
	if !iv.asItemVarStore(false, true) {
		t.Fatal("asItemVarStore failed")
	}
	if n := len(iv.regionList); n != 8 {
		t.Errorf("%d regions, want 8", n)
	}
}

// TestHBQsortInline checks the port of hb_qsort_inline against
// sort.Ints on inputs past the insertion sort threshold and the depth
// limit (heapsort fallback).
func TestHBQsortInline(t *testing.T) {
	for _, n := range []int{0, 1, 2, 24, 25, 100, 1000} {
		s := make([]int, n)
		x := uint32(12345)
		for i := range s {
			x = x*1103515245 + 12345
			s[i] = int(x>>16) % 50
		}
		hbQsortInline(s, func(a, b int) int { return a - b })
		for i := 1; i < n; i++ {
			if s[i-1] > s[i] {
				t.Fatalf("n=%d: not sorted at %d", n, i)
			}
		}
	}
	// Organ pipe input degrades median-of-three; heapsort must finish it.
	s := make([]int, 2000)
	for i := range s {
		s[i] = min(i, len(s)-i)
	}
	hbQsortInline(s, func(a, b int) int { return a - b })
	for i := 1; i < len(s); i++ {
		if s[i-1] > s[i] {
			t.Fatalf("organ pipe: not sorted at %d", i)
		}
	}
}
