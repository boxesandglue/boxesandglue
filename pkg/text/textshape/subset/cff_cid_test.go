package subset

import (
	"bytes"
	"os"
	"reflect"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/internal/testutil"
	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// TestSubsetCIDKeyedCFF subsets a CID-keyed font with three Font DICTs
// (.notdef in FD 0, "A" = CID 34 in FD 2, U+4C2E = CID 9407 in FD 1 with
// local subrs) and checks that the subset stays CID-keyed, keeps only the
// Font DICTs its glyphs use, renumbers them in ascending order, keeps the
// CIDs and draws every glyph like the source font (textshape#9).
func TestSubsetCIDKeyedCFF(t *testing.T) {
	path := testutil.FindTestFont("SourceHanSans-Regular.41,4C2E.otf")
	if path == "" {
		t.Skip("SourceHanSans-Regular.41,4C2E.otf not found")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	font, err := ot.ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	srcFace, err := ot.LoadFaceFromData(data, 0)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name    string
		text    string
		flags   Flags
		fds     int          // Font DICTs in the subset
		fdOfGID []int        // FDSelect of the subset
		cids    []ot.GlyphID // charset of the subset
	}{
		{"A", "A", 0, 2, []int{0, 1}, []ot.GlyphID{0, 34}},
		{"U+4C2E", "\u4c2e", 0, 2, []int{0, 1}, []ot.GlyphID{0, 9407}},
		{"both", "A\u4c2e", 0, 3, []int{0, 2, 1}, []ot.GlyphID{0, 34, 9407}},
		// Glyph 1 is a padding slot, which keeps the Font DICT and the CID
		// of the old glyph 1 like HarfBuzz and fontTools do.
		{"U+4C2E retain-gids", "\u4c2e", FlagRetainGIDs, 3, []int{0, 2, 1}, []ot.GlyphID{0, 34, 9407}},
		// FlagCFFIdentityCharset: CID = new GID, the Font DICTs stay.
		{"U+4C2E identity", "\u4c2e", FlagCFFIdentityCharset, 2, []int{0, 1}, []ot.GlyphID{0, 1}},
		{"U+4C2E identity retain-gids", "\u4c2e", FlagCFFIdentityCharset | FlagRetainGIDs, 3, []int{0, 2, 1}, []ot.GlyphID{0, 1, 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			input := NewInput()
			input.Flags |= tc.flags
			input.AddString(tc.text)
			plan, err := CreatePlan(font, input)
			if err != nil {
				t.Fatal(err)
			}
			out, err := plan.Execute()
			if err != nil {
				t.Fatal(err)
			}
			sub, err := ot.ParseFont(out, 0)
			if err != nil {
				t.Fatal(err)
			}
			cffData, err := sub.TableData(ot.TagCFF)
			if err != nil {
				t.Fatal(err)
			}
			cff, err := ot.ParseCFF(cffData)
			if err != nil {
				t.Fatal(err)
			}
			if !cff.IsCID {
				t.Fatal("subset is not CID-keyed")
			}
			if len(cff.FDArray) != tc.fds {
				t.Errorf("%d Font DICTs, want %d", len(cff.FDArray), tc.fds)
			}
			var fds []int
			for gid := range cff.CharStrings {
				fds = append(fds, cff.FDIndex(ot.GlyphID(gid)))
			}
			if !reflect.DeepEqual(fds, tc.fdOfGID) {
				t.Errorf("FDSelect %v, want %v", fds, tc.fdOfGID)
			}
			if !reflect.DeepEqual(cff.Charset, tc.cids) {
				t.Errorf("charset %v, want %v", cff.Charset, tc.cids)
			}

			subFace, err := ot.LoadFaceFromData(out, 0)
			if err != nil {
				t.Fatal(err)
			}
			drawn := 0
			for gid := range cff.CharStrings {
				old, ok := plan.reverseMap[ot.GlyphID(gid)]
				if !ok {
					continue // padding slot
				}
				want, _ := srcFace.GlyphOutline(old)
				got, _ := subFace.GlyphOutline(ot.GlyphID(gid))
				if !reflect.DeepEqual(want, got) {
					t.Errorf("glyph %d (old %d): outline differs (%d segments, want %d)",
						gid, old, len(got.Segments), len(want.Segments))
				}
				drawn += len(want.Segments)
			}
			if drawn == 0 {
				t.Error("no glyph with an outline compared")
			}
		})
	}
}

// TestSubsetFailsOnBrokenCFF checks that a CFF table that cannot be
// parsed fails the subset instead of leaving a font without outlines,
// like hb_subset_plan_execute_or_fail does.
func TestSubsetFailsOnBrokenCFF(t *testing.T) {
	path := testutil.FindTestFont("SourceHanSans-Regular.41,4C2E.otf")
	if path == "" {
		t.Skip("SourceHanSans-Regular.41,4C2E.otf not found")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	font, err := ot.ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	cffData, err := font.TableData(ot.TagCFF)
	if err != nil {
		t.Fatal(err)
	}
	cff, err := ot.ParseCFF(cffData)
	if err != nil {
		t.Fatal(err)
	}
	tableOff := bytes.Index(data, cffData)
	if tableOff < 0 {
		t.Fatal("CFF table not found in the font data")
	}
	// FDSelect format 5 does not exist: the CID-keyed font is invalid.
	broken := append([]byte(nil), data...)
	broken[tableOff+cff.TopDict.FDSelect] = 5

	font, err = ot.ParseFont(broken, 0)
	if err != nil {
		t.Fatal(err)
	}
	input := NewInput()
	input.AddString("A")
	plan, err := CreatePlan(font, input)
	if err != nil {
		t.Fatal(err)
	}
	if out, err := plan.Execute(); err == nil {
		t.Errorf("Execute succeeded with a broken CFF table (%d bytes)", len(out))
	}
}
