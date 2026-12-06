package subset

import (
	"math"
	"testing"
)

func TestIsNaN32(t *testing.T) {
	nan := float32(math.NaN())
	for v, want := range map[float32]bool{0: false, -1.5: false, float32(math.Inf(1)): false} {
		if got := isNaN32(v); got != want {
			t.Errorf("isNaN32(%v) = %t, want %t", v, got, want)
		}
	}
	if !isNaN32(nan) {
		t.Error("isNaN32(NaN) = false")
	}
}
