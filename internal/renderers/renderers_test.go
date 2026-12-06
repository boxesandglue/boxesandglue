package renderers

import "testing"

func TestNewRegistersTheBuiltIns(t *testing.T) {
	reg, err := New()
	if err != nil {
		t.Fatal(err)
	}
	if got := reg.Names(); len(got) == 0 || got[0] != "text" {
		t.Errorf("Names = %v, want text among them", got)
	}
}
