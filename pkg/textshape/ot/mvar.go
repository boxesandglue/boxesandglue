package ot

import "encoding/binary"

// Mvar is a parsed MVAR (metrics variations) table.
type Mvar struct {
	varStore   *ItemVariationStore
	recordSize int
	records    []byte // valueRecordCount records of recordSize bytes, sorted by tag
}

// ParseMvar parses an MVAR table.
// HarfBuzz equivalent: MVAR::sanitize in hb-ot-var-mvar-table.hh:74-90
func ParseMvar(data []byte) (*Mvar, error) {
	if len(data) < 12 {
		return nil, ErrInvalidTable
	}
	if binary.BigEndian.Uint16(data) != 1 {
		return nil, ErrInvalidFormat
	}
	recordSize := int(binary.BigEndian.Uint16(data[6:]))
	count := int(binary.BigEndian.Uint16(data[8:]))
	if recordSize < 8 || 12+recordSize*count > len(data) {
		return nil, ErrInvalidTable
	}
	m := &Mvar{recordSize: recordSize, records: data[12 : 12+recordSize*count]}
	if off := int(binary.BigEndian.Uint16(data[10:])); off != 0 && off < len(data) {
		vs, err := parseItemVariationStore(data[off:])
		if err != nil {
			return nil, err
		}
		m.varStore = vs
	}
	return m, nil
}

// GetVar returns the delta of the metric tag (such as 'xhgt') at the
// normalized coordinates, 0 when MVAR has no record for it.
// HarfBuzz equivalent: MVAR::get_var in hb-ot-var-mvar-table.hh:132-145
func (m *Mvar) GetVar(tag Tag, coords []int) float64 {
	if m == nil || m.varStore == nil {
		return 0
	}
	lo, hi := 0, len(m.records)/m.recordSize
	for lo < hi {
		mid := (lo + hi) / 2
		rec := m.records[mid*m.recordSize:]
		t := Tag(binary.BigEndian.Uint32(rec))
		switch {
		case tag < t:
			hi = mid
		case tag > t:
			lo = mid + 1
		default:
			return m.varStore.GetDelta(binary.BigEndian.Uint32(rec[4:]), coords)
		}
	}
	return 0
}
