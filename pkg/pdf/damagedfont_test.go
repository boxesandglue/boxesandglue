package pdf

import (
	"bytes"
	"os"
	"testing"
)

// The font parser slices by table offsets from the file. A font whose table
// directory points outside the file must give an error, not a panic.
func TestNewFaceFromDataDamagedFont(t *testing.T) {
	good, err := os.ReadFile("../typeset/frontend/testdata/ink-space.ttf")
	if err != nil {
		t.Fatal(err)
	}
	pw := NewPDFWriter(&bytes.Buffer{})
	if _, err := pw.NewFaceFromData(good, 0); err != nil {
		t.Fatalf("intact font: %v", err)
	}
	// cut files: the parser may accept them (it reads tables when it needs
	// them), but must not panic; the empty file is an error
	for _, n := range []int{4, 12, 60, len(good) / 2, len(good) - 1} {
		_, _ = pw.NewFaceFromData(good[:n], 0)
	}
	if _, err := pw.NewFaceFromData(nil, 0); err == nil {
		t.Error("empty font: no error")
	}
	bad := bytes.Clone(good)
	for i := 12; i+16 <= 12+16*int(bad[5]) && i+16 <= len(bad); i += 16 {
		copy(bad[i+8:i+12], []byte{0x33, 0x44, 0x55, 0x66}) // table offset
	}
	if _, err := pw.NewFaceFromData(bad, 0); err == nil {
		t.Error("font with wild table offsets: no error")
	}
}
