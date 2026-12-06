package ot

import (
	"errors"
	"testing"
)

// A table record whose offset and length add up past 2^32 wrapped to a small
// number and passed the bounds check; slicing then panicked.
func TestTableDataRefusesWrappingRecords(t *testing.T) {
	f := &Font{data: make([]byte, 48), tables: map[Tag]tableRecord{
		MakeTag('w', 'r', 'a', 'p'): {offset: 0x10, length: 0xFFFFFFF8},
		MakeTag('p', 'a', 's', 't'): {offset: 40, length: 16},
		MakeTag('f', 'i', 't', ' '): {offset: 40, length: 8},
	}}
	for _, tag := range []string{"wrap", "past"} {
		if _, err := f.TableData(MakeTag(tag[0], tag[1], tag[2], tag[3])); !errors.Is(err, ErrInvalidTable) {
			t.Errorf("%s: err = %v, want ErrInvalidTable", tag, err)
		}
	}
	if b, err := f.TableData(MakeTag('f', 'i', 't', ' ')); err != nil || len(b) != 8 {
		t.Errorf("table inside the file: %d bytes, %v", len(b), err)
	}
}
