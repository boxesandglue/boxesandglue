package renderers

import (
	"slices"
	"testing"
)

func TestNewRegistersTheBuiltIns(t *testing.T) {
	reg, err := New()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"text", "pdf"} {
		if !slices.Contains(reg.Names(), want) {
			t.Errorf("Names = %v, want %s among them", reg.Names(), want)
		}
	}
}
