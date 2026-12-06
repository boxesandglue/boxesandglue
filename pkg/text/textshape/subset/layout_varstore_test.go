package subset

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// varStoreTestPlan subsets AdobeVFPrototype.otf from the HarfBuzz test
// data to "AVW", optionally pinning both axes.
func varStoreTestPlan(t *testing.T, pin bool) (*Plan, *ot.Font) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(hbSubsetDataDir(t), "fonts", "AdobeVFPrototype.otf"))
	if err != nil {
		t.Skip(err)
	}
	font, err := ot.ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	in := NewInput()
	in.AddString("AVW")
	in.Flags |= FlagNoHinting
	if pin {
		in.PinAxisLocation(font, ot.MakeTag('w', 'g', 'h', 't'), 900)
		in.PinAxisLocation(font, ot.MakeTag('C', 'N', 'T', 'R'), 0)
	}
	plan, err := CreatePlan(font, in)
	if err != nil {
		t.Fatal(err)
	}
	out, err := plan.Execute()
	if err != nil {
		t.Fatal(err)
	}
	subset, err := ot.ParseFont(out, 0)
	if err != nil {
		t.Fatal(err)
	}
	return plan, subset
}

// TestGDEFVarStoreKept checks that without instancing the variation
// indices are renumbered densely and GDEF keeps a version 1.3 store.
func TestGDEFVarStoreKept(t *testing.T) {
	plan, subset := varStoreTestPlan(t, false)
	if len(plan.layoutVariationIdxDeltaMap) == 0 {
		t.Fatal("no variation indices collected")
	}
	// Dense numbering: outer indices 0..n-1, inner indices 0..m-1 each.
	perOuter := make(map[uint32]map[uint32]bool)
	for old, v := range plan.layoutVariationIdxDeltaMap {
		if v.delta != 0 {
			t.Errorf("varIdx %#x: delta %d without instancing", old, v.delta)
		}
		outer := v.varIdx >> 16
		if perOuter[outer] == nil {
			perOuter[outer] = make(map[uint32]bool)
		}
		perOuter[outer][v.varIdx&0xFFFF] = true
	}
	for outer := uint32(0); outer < uint32(len(perOuter)); outer++ {
		inner := perOuter[outer]
		if inner == nil {
			t.Fatalf("outer index %d missing: %v", outer, plan.layoutVariationIdxDeltaMap)
		}
		for i := uint32(0); i < uint32(len(inner)); i++ {
			if !inner[i] {
				t.Errorf("inner index %d of outer %d missing: %v", i, outer, plan.layoutVariationIdxDeltaMap)
			}
		}
	}
	data, err := subset.TableData(ot.TagGDEF)
	if err != nil {
		t.Fatal("GDEF missing")
	}
	gdef, err := ot.ParseGDEF(data)
	if err != nil {
		t.Fatal(err)
	}
	if _, minor := gdef.Version(); minor != 3 || gdef.VarStore() == nil {
		t.Errorf("GDEF version 1.%d, store %v; want 1.3 with store", minor, gdef.VarStore() != nil)
	}
}

// TestGDEFVarStoreInstanced checks that with all axes pinned every index
// maps to "no variations" with the delta at the instance, and that the
// GDEF, which only held the store, is dropped (hb-subset --variations
// gives the same GDEF/GPOS).
func TestGDEFVarStoreInstanced(t *testing.T) {
	plan, subset := varStoreTestPlan(t, true)
	if len(plan.layoutVariationIdxDeltaMap) == 0 {
		t.Fatal("no variation indices collected")
	}
	nonZero := false
	for old, v := range plan.layoutVariationIdxDeltaMap {
		if v.varIdx != noVariationsIndex {
			t.Errorf("varIdx %#x maps to %#x, want no variations", old, v.varIdx)
		}
		nonZero = nonZero || v.delta != 0
	}
	if !nonZero {
		t.Error("all deltas are zero at wght=900")
	}
	if subset.HasTable(ot.TagGDEF) {
		t.Error("GDEF kept, want it dropped")
	}
}
