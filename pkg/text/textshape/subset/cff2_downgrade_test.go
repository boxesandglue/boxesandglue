package subset

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"reflect"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// checkCFF2Downgrade compares the CFF table of a downgraded instance with
// the one of hb-subset. The part before the CharStrings INDEX must be
// byte-identical. The CharStrings are compared by what they draw: the
// specializer of HarfBuzz b45e6c7, against which the instances are
// checked, merges hlineto and vlineto wrongly (fixed in HarfBuzz main,
// which textshape follows), and HarfBuzz drops endchar after a final
// byte 0x0b or 0x0e, so the bytes differ. Each CharString must draw the
// outline of the CFF2 instance, carry its advance width and end with
// endchar.
func checkCFF2Downgrade(hbFont, ourFont *ot.Font, instance []byte) string {
	want, err1 := hbFont.TableData(ot.TagCFF)
	got, err2 := ourFont.TableData(ot.TagCFF)
	if err1 != nil || err2 != nil {
		return "missing"
	}
	wantCFF, err1 := ot.ParseCFF(want)
	gotCFF, err2 := ot.ParseCFF(got)
	if err1 != nil || err2 != nil {
		return "unparsable"
	}
	// The CharStrings INDEX comes last; a CharString that HarfBuzz
	// leaves without endchar is one byte longer here, which can change
	// the offset size of the INDEX but nothing before it.
	if off := gotCFF.TopDict.CharStrings; off != wantCFF.TopDict.CharStrings || !bytes.Equal(want[:off], got[:off]) {
		return "before CharStrings"
	}
	instFont, err := ot.ParseFont(instance, 0)
	if err != nil {
		return "instance unparsable"
	}
	ourFace, err1 := ot.NewFace(ourFont)
	instFace, err2 := ot.NewFace(instFont)
	if err1 != nil || err2 != nil {
		return "face"
	}
	hmtxData, _ := ourFont.TableData(ot.TagHmtx)
	hhea, _ := ourFont.TableData(ot.TagHhea)
	if len(hhea) < 36 {
		return "hhea"
	}
	hmtx, err := ot.ParseHmtx(hmtxData, int(binary.BigEndian.Uint16(hhea[34:])), ourFont.NumGlyphs())
	if err != nil {
		return "hmtx"
	}
	dflt, nominal := cffTestWidths(gotCFF)
	for gid := range gotCFF.CharStrings {
		a, _ := ourFace.GlyphOutline(ot.GlyphID(gid))
		b, _ := instFace.GlyphOutline(ot.GlyphID(gid))
		if !reflect.DeepEqual(a.Segments, b.Segments) {
			return fmt.Sprintf("glyph %d draws a different outline", gid)
		}
		// A width delta beyond the CharString integers is clamped.
		adv := int(hmtx.GetAdvanceWidth(ot.GlyphID(gid)))
		if adv != dflt {
			adv = nominal + max(-32768, min(32767, adv-nominal))
		}
		if w := cffTestCharStringWidth(gotCFF.CharStrings[gid], dflt, nominal); w != adv {
			return fmt.Sprintf("glyph %d has width %d, want %d", gid, w, adv)
		}
		if cs := gotCFF.CharStrings[gid]; len(cs) == 0 || cs[len(cs)-1] != csOpEndchar {
			return fmt.Sprintf("glyph %d does not end with endchar", gid)
		}
	}
	return ""
}

// cffTestWidths returns defaultWidthX and nominalWidthX of Font DICT 0;
// the downgrade writes the same into every Private DICT.
func cffTestWidths(c *ot.CFF) (dflt, nominal int) {
	pd := c.FDArray[0].PrivateDict
	return pd.DefaultWidthX, pd.NominalWidthX
}

// cffTestCharStringWidth returns the advance width of a CFF CharString
// without subroutine calls: nominalWidthX plus the extra first operand
// of the first stack-clearing operator, else defaultWidthX.
// HarfBuzz equivalent: cff1_cs_opset_t::check_width in
// hb-cff1-interp-cs.hh:111-139
func cffTestCharStringWidth(cs []byte, dflt, nominal int) int {
	var args []int
	for i := 0; i < len(cs); {
		b := int(cs[i])
		switch {
		case b == csOpShortint && i+2 < len(cs):
			args = append(args, int(int16(binary.BigEndian.Uint16(cs[i+1:]))))
			i += 3
		case b >= 32 && b <= 246:
			args = append(args, b-139)
			i++
		case b >= 247 && b <= 250 && i+1 < len(cs):
			args = append(args, (b-247)*256+int(cs[i+1])+108)
			i += 2
		case b >= 251 && b <= 254 && i+1 < len(cs):
			args = append(args, -(b-251)*256-int(cs[i+1])-108)
			i += 2
		case b == csOpFixed && i+4 < len(cs):
			args = append(args, int(int32(binary.BigEndian.Uint32(cs[i+1:]))>>16))
			i += 5
		default:
			hasWidth := false
			switch b {
			case csOpHstem, csOpVstem, csOpHstemhm, csOpVstemhm, csOpHintmask, csOpCntrmask:
				hasWidth = len(args)&1 != 0
			case csOpHmoveto, csOpVmoveto:
				hasWidth = len(args) > 1
			case csOpRmoveto:
				hasWidth = len(args) > 2
			case csOpEndchar:
				hasWidth = len(args) > 0
			}
			if hasWidth {
				return nominal + args[0]
			}
			return dflt
		}
	}
	return dflt
}

// TestSpecializeCSCommands checks the specializer on the patterns that
// HarfBuzz b45e6c7 got wrong and on the merge order at the stack limit.
// The expected results follow specialize_commands of HarfBuzz main.
func TestSpecializeCSCommands(t *testing.T) {
	cmd := func(op int, args ...float64) csCommand { return csCommand{op: op, args: args} }
	rlinetos := func(n int) []csCommand {
		var c []csCommand
		for i := 0; i < n; i++ {
			c = append(c, cmd(csOpRlineto, float64(i+1), float64(i+2)))
		}
		return c
	}
	for _, tc := range []struct {
		name string
		in   []csCommand
		want []csCommand
	}{
		{
			// v h v followed by a vertical line: the fourth line stays
			// vertical (b45e6c7 appended it to the vlineto, making it
			// horizontal).
			name: "vertical after odd vlineto",
			in:   []csCommand{cmd(csOpVlineto, -292, 113, 404), cmd(csOpRlineto, 0, 1)},
			want: []csCommand{cmd(csOpVlineto, -292, 113, 404), cmd(csOpVlineto, 1)},
		},
		{
			// Two horizontal lines in a row cannot share one hlineto.
			name: "collinear hlineto",
			in:   []csCommand{cmd(csOpRlineto, 30, 0), cmd(csOpRlineto, -124, 0), cmd(csOpRlineto, 0, -20)},
			want: []csCommand{cmd(csOpHlineto, 30), cmd(csOpHlineto, -124, -20)},
		},
		{
			// A fractional displacement is not zero (b45e6c7 truncated it).
			name: "fraction",
			in:   []csCommand{cmd(csOpRlineto, 0.5, 10)},
			want: []csCommand{cmd(csOpRlineto, 0.5, 10)},
		},
		{
			name: "moveto",
			in:   []csCommand{cmd(csOpRmoveto, 0, 5), cmd(csOpHmoveto, 7), cmd(csOpRmoveto, 0, 0)},
			want: []csCommand{cmd(csOpVmoveto, 5), cmd(csOpHmoveto, 7), cmd(csOpRmoveto, 0, 0)},
		},
	} {
		got := specializeCSCommands(tc.in, 48)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}

	// 30 rlinetos merge from the end: the last command collects 23
	// segments (46 operands, one more would reach maxstack 48), the first
	// keeps the remaining 7.
	got := specializeCSCommands(rlinetos(30), 48)
	if len(got) != 2 || len(got[0].args) != 14 || len(got[1].args) != 46 {
		var n []int
		for _, c := range got {
			n = append(n, len(c.args))
		}
		t.Errorf("30 rlinetos: operand counts %v, want [14 46]", n)
	}
	if b := encodeCSCommands(nil, got); !bytes.Equal(b[len(b)-1:], []byte{csOpRlineto}) {
		t.Errorf("30 rlinetos: encoding ends with %x", b[len(b)-1])
	}
}
