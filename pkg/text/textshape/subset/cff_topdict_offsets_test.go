package subset

import (
	"bytes"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// TestSerializeCFFTopDictOffsets checks that the offsets in the Top DICT
// point at the charset, the CharStrings INDEX and the Private DICT for
// glyph counts across the 1-, 2- and 3-byte boundaries of a DICT integer.
// The writer uses fixed-width offsets like HarfBuzz, so the Top DICT
// length must not depend on them.
func TestSerializeCFFTopDictOffsets(t *testing.T) {
	original := &ot.CFF{Name: "Test", TopDict: ot.TopDict{Ops: []ot.DictOp{
		{Op: cffOpCharStrings, Data: []byte{139, 17}, Args: []int{0}},
		{Op: cffOpPrivate, Data: []byte{139, 139, 18}, Args: []int{0, 0}},
	}}}
	for n := 1; n < 700; n++ {
		pl := &cff1Plan{sidmap: newSIDRemap()}
		pl.collectSIDs(&original.TopDict)
		pl.fds = []cff1FD{{private: []ot.DictOp{{Op: 20, Data: []byte{139 + 10, 20}, Args: []int{10}}}}}
		pl.charStrings = make([][]byte, n)
		sids := make([]int, 0, n)
		for i := range pl.charStrings {
			pl.charStrings[i] = []byte{14} // endchar
			if i > 0 {
				sids = append(sids, 2*i) // no ranges: format 0
			}
		}
		pl.charset = buildCFF1Charset(sids)
		out := serializeCFF1(original, pl)
		cff, err := ot.ParseCFF(out)
		if err != nil {
			t.Fatalf("%d glyphs: parse: %v", n, err)
		}
		if off := cff.TopDict.Charset; !bytes.HasPrefix(out[off:], pl.charset) {
			t.Fatalf("%d glyphs: charset offset %d does not point at the charset", n, off)
		}
		if off := cff.TopDict.CharStrings; !bytes.HasPrefix(out[off:], buildINDEX(pl.charStrings)) {
			t.Fatalf("%d glyphs: CharStrings offset %d does not point at the CharStrings INDEX", n, off)
		}
		if cff.PrivateDict.DefaultWidthX != 10 {
			t.Fatalf("%d glyphs: defaultWidthX %d, want 10", n, cff.PrivateDict.DefaultWidthX)
		}
	}
}
