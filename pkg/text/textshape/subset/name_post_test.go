package subset

import (
	"encoding/binary"
	"os"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// nameRecordsOf returns the (platformID, languageID, nameID) triples of a
// name table.
func nameRecordsOf(t *testing.T, data []byte) [][3]uint16 {
	t.Helper()
	count := int(binary.BigEndian.Uint16(data[2:]))
	var recs [][3]uint16
	for i := 0; i < count; i++ {
		b := data[6+i*12:]
		recs = append(recs, [3]uint16{
			binary.BigEndian.Uint16(b[0:]),
			binary.BigEndian.Uint16(b[4:]),
			binary.BigEndian.Uint16(b[6:]),
		})
	}
	return recs
}

func subsetTable(t *testing.T, font *ot.Font, input *Input, tag ot.Tag) []byte {
	t.Helper()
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
	data, err := sub.TableData(tag)
	if err != nil {
		return nil
	}
	return data
}

func TestSubsetNameDefaults(t *testing.T) {
	path := findTestFont("Roboto-Regular.ttf")
	if path == "" {
		t.Skip("Roboto-Regular.ttf not found")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	font, err := ot.ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}

	// Default: IDs 0-6, Windows English, Unicode only.
	input := NewInput()
	input.AddString("A")
	recs := nameRecordsOf(t, subsetTable(t, font, input, ot.TagName))
	if len(recs) == 0 {
		t.Fatal("no name records kept")
	}
	for _, r := range recs {
		if r[0] != 3 || r[1] != 0x0409 || r[2] > 6 {
			t.Errorf("unexpected record platform %d language %#x name ID %d", r[0], r[1], r[2])
		}
	}

	// FlagNameLegacy keeps the Macintosh records (language 0 is not
	// 0x0409, so the languages must be widened too).
	input = NewInput()
	input.AddString("A")
	input.Flags |= FlagNameLegacy
	input.KeepAllNameLanguages()
	mac := 0
	for _, r := range nameRecordsOf(t, subsetTable(t, font, input, ot.TagName)) {
		if r[0] == 1 {
			mac++
		}
	}
	if mac == 0 {
		t.Error("FlagNameLegacy: no Macintosh records kept")
	}

	// SetNameIDs restricts the IDs.
	input = NewInput()
	input.AddString("A")
	input.SetNameIDs(1)
	for _, r := range nameRecordsOf(t, subsetTable(t, font, input, ot.TagName)) {
		if r[2] != 1 {
			t.Errorf("SetNameIDs(1): kept name ID %d", r[2])
		}
	}

	// post becomes version 3.0 without glyph names; PassThroughTable and
	// DropTable still win.
	input = NewInput()
	input.AddString("A")
	if v := binary.BigEndian.Uint32(subsetTable(t, font, input, ot.TagPost)); v != 0x00030000 {
		t.Errorf("post version %#x, want 0x00030000", v)
	}
	input.DropTable(ot.TagName)
	if subsetTable(t, font, input, ot.TagName) != nil {
		t.Error("DropTable(name): table still present")
	}
}

// TestSubsetPostV2 checks the glyph name renumbering of a version 2.0
// post table: standard names keep their index, a custom name equal to a
// standard name gets the standard index, and duplicate names are stored
// once.
func TestSubsetPostV2(t *testing.T) {
	// Glyphs: 0 .notdef (0), 1 A (36), 2 "foo" (258), 3 "bar" (259),
	// 4 "foo" (260), 5 "space" (261, a standard name).
	indices := []uint16{0, 36, 258, 259, 260, 261}
	names := []string{"foo", "bar", "foo", "space"}
	data := make([]byte, 32)
	binary.BigEndian.PutUint32(data[0:], 0x00020000)
	data = binary.BigEndian.AppendUint16(data, uint16(len(indices)))
	for _, i := range indices {
		data = binary.BigEndian.AppendUint16(data, i)
	}
	for _, n := range names {
		data = append(data, byte(len(n)))
		data = append(data, n...)
	}
	post, err := ot.ParsePostTable(data)
	if err != nil {
		t.Fatal(err)
	}

	// Keep old glyphs 0, 1, 4, 5, 2 as new 0-4.
	p := &Plan{
		numOutputGlyphs: 5,
		reverseMap:      map[ot.GlyphID]ot.GlyphID{0: 0, 1: 1, 2: 4, 3: 5, 4: 2},
	}
	got := p.subsetPostV2(post)

	want := binary.BigEndian.AppendUint16(nil, 5)
	for _, i := range []uint16{0, 36, 258, 3, 258} {
		want = binary.BigEndian.AppendUint16(want, i)
	}
	want = append(want, 3, 'f', 'o', 'o')
	if string(got) != string(want) {
		t.Errorf("post v2 tail\n got %v\nwant %v", got, want)
	}
}
