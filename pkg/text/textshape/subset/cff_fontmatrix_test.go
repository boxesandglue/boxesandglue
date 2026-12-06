package subset

import (
	"bytes"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// TestSubsetCopiesTopDictOps checks that the Top DICT of the subset
// carries the operators of the original as they are, here a FontMatrix
// with real operands (without it a CFF font with 4000 units per em is
// drawn four times too large) and UnderlinePosition, and that name
// operators get their new SIDs.
func TestSubsetCopiesTopDictOps(t *testing.T) {
	matrix := []byte{
		30, 0x0a, 0x00, 0x02, 0x5f, 139, 139,
		30, 0x0a, 0x00, 0x02, 0x5f, 139, 139,
		12, 7,
	}
	underline := []byte{139 - 75, 12, 3} // -75 UnderlinePosition
	top := ot.TopDict{Ops: []ot.DictOp{
		{Op: cffOpFullName, Data: []byte{28, 0x01, 0x90, 2}, Args: []int{400}, LastArg: 0},
		{Op: 12<<8 | 7, Data: matrix},
		{Op: 12<<8 | 3, Data: underline, Args: []int{-75}},
	}}
	pl := &cff1Plan{sidmap: newSIDRemap()}
	pl.sidmap.orig = make([]string, 10)
	pl.collectSIDs(&top)
	got := pl.topDictBytes(&top, &cff1Links{})
	for _, want := range [][]byte{matrix, underline, {28, 0x01, 0x87, 2}} {
		if !bytes.Contains(got, want) {
			t.Errorf("Top DICT % x does not contain % x", got, want)
		}
	}
}
