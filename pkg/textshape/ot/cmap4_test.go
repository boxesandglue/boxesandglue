package ot

import (
	"encoding/binary"
	"testing"
)

// A format 4 subtable whose segment arrays do not fit in its length used to
// parse, and Lookup then read outside the table.
func TestCmapFormat4RefusesArraysBeyondItsLength(t *testing.T) {
	data := make([]byte, 40)
	binary.BigEndian.PutUint16(data[0:], 4)      // format
	binary.BigEndian.PutUint16(data[2:], 40)     // length
	binary.BigEndian.PutUint16(data[6:], 0xFFF0) // segCountX2: arrays far past 40 bytes
	if f, err := parseCmapFormat4(data, 0); err == nil {
		t.Fatalf("parsed; Lookup would panic: %v", f)
	}

	ok := make([]byte, 14+2*2+2+2*2*3) // two segments, no glyph array
	binary.BigEndian.PutUint16(ok[0:], 4)
	binary.BigEndian.PutUint16(ok[2:], uint16(len(ok)))
	binary.BigEndian.PutUint16(ok[6:], 4) // 2 segments
	f, err := parseCmapFormat4(ok, 0)
	if err != nil {
		t.Fatalf("well-formed table refused: %v", err)
	}
	_, _ = f.Lookup(65) // must not panic
}
