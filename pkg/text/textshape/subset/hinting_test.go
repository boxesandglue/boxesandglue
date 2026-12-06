package subset

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// hintingTestFont returns Roboto-Regular.abc.ttf of the HarfBuzz API
// tests with the tables in replace substituted or added.
// HarfBuzz equivalent: _face_copy_tables and _face_with_table in
// test/api/test-subset.c
func hintingTestFont(t *testing.T, replace map[ot.Tag][]byte) *ot.Font {
	t.Helper()
	dir := os.Getenv("HB_SUBSET_DATA")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip("HB_SUBSET_DATA not set")
		}
		dir = filepath.Join(home, "tmp", "harfbuzz", "test", "subset", "data")
	}
	path := filepath.Join(filepath.Dir(filepath.Dir(dir)), "api", "fonts", "Roboto-Regular.abc.ttf")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skipf("HarfBuzz test font not found: %v", err)
	}
	b := NewFontBuilder()
	numTables := int(binary.BigEndian.Uint16(data[4:]))
	for i := 0; i < numTables; i++ {
		r := data[12+16*i:]
		tag := ot.Tag(binary.BigEndian.Uint32(r))
		off, length := binary.BigEndian.Uint32(r[8:]), binary.BigEndian.Uint32(r[12:])
		if _, ok := replace[tag]; !ok {
			b.AddTable(tag, data[off:off+length])
		}
	}
	for tag, table := range replace {
		b.AddTable(tag, table)
	}
	out, err := b.Build()
	if err != nil {
		t.Fatal(err)
	}
	font, err := ot.ParseFont(out, 0)
	if err != nil {
		t.Fatal(err)
	}
	return font
}

// hasHintTables subsets 'a' of font with FlagNoHinting and reports for
// each of cvt, fpgm and prep whether the subset has it.
func hasHintTables(t *testing.T, font *ot.Font) [3]bool {
	t.Helper()
	input := NewInput()
	input.AddUnicode('a')
	input.Flags = FlagNoHinting
	plan, err := CreatePlan(font, input)
	if err != nil {
		t.Fatal(err)
	}
	if input.Flags&FlagNoHinting == 0 {
		t.Fatal("CreatePlan changed the flags of the caller's input")
	}
	out, err := plan.Execute()
	if err != nil {
		t.Fatal(err)
	}
	subset, err := ot.ParseFont(out, 0)
	if err != nil {
		t.Fatal(err)
	}
	var has [3]bool
	for i, tag := range []ot.Tag{ot.TagCvt, ot.TagFpgm, ot.TagPrep} {
		data, err := subset.TableData(tag)
		has[i] = err == nil && len(data) > 0
	}
	return has
}

// TestNoHintingIgnoredForHintDependentFont: the family names MingLiU and
// HuaTianKaiTi followed by a non-ASCII character (read as '?') keep the
// hinting.
// HarfBuzz equivalent: test_subset_no_hinting_ignored_for_hint_dependent_font
// in test/api/test-subset.c
func TestNoHintingIgnoredForHintDependentFont(t *testing.T) {
	// Minimal name table with Font Family = "MingLiU".
	name := []byte{
		0x00, 0x00, 0x00, 0x01, 0x00, 0x12,
		0x00, 0x03, 0x00, 0x01, 0x04, 0x09, 0x00, 0x01, 0x00, 0x0E, 0x00, 0x00,
		0x00, 0x4D, 0x00, 0x69, 0x00, 0x6E, 0x00, 0x67,
		0x00, 0x4C, 0x00, 0x69, 0x00, 0x55,
	}
	// "HuaTianKaiTi" followed by U+4F53.
	nameQuestion := []byte{
		0x00, 0x00, 0x00, 0x01, 0x00, 0x12,
		0x00, 0x03, 0x00, 0x01, 0x04, 0x09, 0x00, 0x01, 0x00, 0x1A, 0x00, 0x00,
		0x00, 0x48, 0x00, 0x75, 0x00, 0x61, 0x00, 0x54,
		0x00, 0x69, 0x00, 0x61, 0x00, 0x6E, 0x00, 0x4B,
		0x00, 0x61, 0x00, 0x69, 0x00, 0x54, 0x00, 0x69,
		0x4F, 0x53,
	}
	for _, tc := range []struct {
		name          string
		table         []byte
		hintDependent bool
	}{
		{"source", nil, false},
		{"MingLiU", name, true},
		{"HuaTianKaiTi?", nameQuestion, true},
	} {
		replace := map[ot.Tag][]byte{}
		if tc.table != nil {
			replace[ot.TagName] = tc.table
		}
		has := hasHintTables(t, hintingTestFont(t, replace))
		for i, h := range has {
			if h != tc.hintDependent {
				t.Errorf("%s: hint table %d kept = %v, want %v", tc.name, i, h, tc.hintDependent)
			}
		}
	}
}

// TestNoHintingHintDependentWWSFamily: with the OS/2 WWS bit set the
// typographic family (MingLiU) decides, without it the WWS family
// (NotTricky), and the search does not fall through to the typographic
// one.
// HarfBuzz equivalent: test_subset_no_hinting_hint_dependent_wws_family in
// test/api/test-subset.c
func TestNoHintingHintDependentWWSFamily(t *testing.T) {
	name := []byte{
		0x00, 0x00, 0x00, 0x03, 0x00, 0x2A,
		0x00, 0x03, 0x00, 0x01, 0x04, 0x09, 0x00, 0x01, 0x00, 0x12, 0x00, 0x00,
		0x00, 0x03, 0x00, 0x01, 0x04, 0x09, 0x00, 0x10, 0x00, 0x0E, 0x00, 0x12,
		0x00, 0x03, 0x00, 0x01, 0x04, 0x09, 0x00, 0x15, 0x00, 0x12, 0x00, 0x20,
		0x00, 0x4E, 0x00, 0x6F, 0x00, 0x74, 0x00, 0x54, 0x00, 0x72, 0x00, 0x69,
		0x00, 0x63, 0x00, 0x6B, 0x00, 0x79, 0x00, 0x4D, 0x00, 0x69, 0x00, 0x6E,
		0x00, 0x67, 0x00, 0x4C, 0x00, 0x69, 0x00, 0x55, 0x00, 0x4E, 0x00, 0x6F,
		0x00, 0x74, 0x00, 0x54, 0x00, 0x72, 0x00, 0x69, 0x00, 0x63, 0x00, 0x6B,
		0x00, 0x79,
	}
	source := hintingTestFont(t, nil)
	os2, err := source.TableData(ot.TagOS2)
	if err != nil || len(os2) < 64 {
		t.Fatalf("OS/2: %v", err)
	}
	for _, wws := range []bool{true, false} {
		o := append([]byte(nil), os2...)
		fsSelection := binary.BigEndian.Uint16(o[62:])
		if wws {
			fsSelection |= 1 << 8
		} else {
			fsSelection &^= 1 << 8
		}
		binary.BigEndian.PutUint16(o[62:], fsSelection)
		has := hasHintTables(t, hintingTestFont(t, map[ot.Tag][]byte{ot.TagName: name, ot.TagOS2: o}))
		for i, h := range has {
			if h != wws {
				t.Errorf("WWS %v: hint table %d kept = %v, want %v", wws, i, h, wws)
			}
		}
	}
}

// TestNoHintingIgnoredForHintDependentIDs: cvt, fpgm and prep with the
// checksums and lengths of MingLiU 1995 keep the hinting.
// HarfBuzz equivalent: test_subset_no_hinting_ignored_for_hint_dependent_ids
// in test/api/test-subset.c
func TestNoHintingIgnoredForHintDependentIDs(t *testing.T) {
	table := func(checksum uint32, length int) []byte {
		b := make([]byte, length)
		binary.BigEndian.PutUint32(b, checksum)
		return b
	}
	font := hintingTestFont(t, map[ot.Tag][]byte{
		ot.TagCvt:  table(0x05BCF058, 0x000002E4),
		ot.TagFpgm: table(0x28233BF1, 0x000087C4),
		ot.TagPrep: table(0xA344A1EA, 0x000001E1),
	})
	for i, h := range hasHintTables(t, font) {
		if !h {
			t.Errorf("hint table %d dropped", i)
		}
	}
}

// TestTableChecksum checks the checksum of data whose length is not a
// multiple of four.
// HarfBuzz equivalent: OT::CheckSum::CalcTableChecksum in hb-open-type.hh
func TestTableChecksum(t *testing.T) {
	for _, tc := range []struct {
		data []byte
		want uint32
	}{
		{nil, 0},
		{[]byte{1, 2, 3, 4}, 0x01020304},
		{[]byte{1, 2, 3, 4, 5}, 0x06020304},
		{[]byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 2}, 1},
		{[]byte{1, 2, 3, 4, 5, 6, 7}, 0x01020304 + 0x05060700},
	} {
		if got := tableChecksum(tc.data); got != tc.want {
			t.Errorf("% x: got %#x, want %#x", tc.data, got, tc.want)
		}
	}
}
