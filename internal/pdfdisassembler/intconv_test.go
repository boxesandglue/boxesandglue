package pdfdisassembler

import (
	"math"
	"testing"
)

func TestToIntSaturates(t *testing.T) {
	for _, tc := range []struct {
		in   int64
		want int
	}{
		{0, 0}, {-7, -7}, {1 << 20, 1 << 20},
		{math.MaxInt64, math.MaxInt}, {math.MinInt64, math.MinInt},
	} {
		if got := toInt(tc.in); got != tc.want {
			t.Errorf("toInt(%d) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

func TestPermissionsAreTheLow32Bits(t *testing.T) {
	// /P is a 32-bit field that writers give signed (-44) or unsigned (4294967252).
	for _, tc := range []struct {
		in   int64
		want int32
		ok   bool
	}{
		{-44, -44, true}, {4294967252, -44, true}, {0, 0, true},
		{math.MaxUint32 + 1, 0, false}, {math.MinInt32 - 1, 0, false},
	} {
		got, ok := permissions(tc.in)
		if ok != tc.ok || (ok && got != tc.want) {
			t.Errorf("permissions(%d) = %d, %t, want %d, %t", tc.in, got, ok, tc.want, tc.ok)
		}
	}
}
