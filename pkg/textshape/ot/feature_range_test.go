package ot

import "testing"

// A range index that does not fit is refused, not wrapped to a small one.
func TestFeatureFromStringRangeLimits(t *testing.T) {
	if _, ok := FeatureFromString("liga[18446744073709551615]"); ok {
		t.Error("an index of the largest uint was accepted: its end would wrap to 0")
	}
	if _, ok := FeatureFromString("liga[99999999999999999999]"); ok {
		t.Error("an index beyond uint64 was accepted")
	}
	f, ok := FeatureFromString("liga[2:5]")
	if !ok || f.Start != 2 || f.End != 5 {
		t.Errorf("liga[2:5] = %+v, %t", f, ok)
	}
	if f, ok = FeatureFromString("liga[3]"); !ok || f.Start != 3 || f.End != 4 {
		t.Errorf("liga[3] = %+v, %t", f, ok)
	}
}

func TestClusterIndexSaturates(t *testing.T) {
	for in, want := range map[uint]int{0: 0, 7: 7, ^uint(0): int(^uint(0) >> 1)} {
		if got := clusterIndex(in); got != want {
			t.Errorf("clusterIndex(%d) = %d, want %d", in, got, want)
		}
	}
}
