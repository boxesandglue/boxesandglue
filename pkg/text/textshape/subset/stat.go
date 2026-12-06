package subset

import (
	"encoding/binary"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// statTable is a sanitized STAT table.
type statTable struct {
	data             []byte
	designAxisCount  int
	designAxesOffset int
	axisValueCount   int
	axisValuesOffset int
}

// statAxisValue is an AxisValue table of STAT: its position and size in
// the table, its format, and whether it is kept for the axis ranges.
type statAxisValue struct {
	off, size int
	format    uint16
	keep      bool
	nameID    uint16
}

// parseSTAT returns the STAT table of the plan's font, nil if it is
// missing or does not sanitize.
// HarfBuzz equivalent: STAT::sanitize in hb-ot-stat-table.hh:580-589
func (p *Plan) parseSTAT() *statTable {
	data, err := p.source.TableData(ot.TagSTAT)
	if err != nil || len(data) < 20 {
		return nil
	}
	t := &statTable{data: data}
	if t.u16(0) != 1 || t.u16(2) == 0 {
		return nil
	}
	t.designAxisCount = int(t.u16(6))
	t.designAxesOffset = int(t.u32(8))
	t.axisValueCount = int(t.u16(12))
	t.axisValuesOffset = int(t.u32(14))
	// get_design_axes uses a record size of 8 regardless of designAxisSize.
	if t.designAxesOffset+t.designAxisCount*8 > len(data) || t.axisValuesOffset+t.axisValueCount*2 > len(data) {
		return nil
	}
	return t
}

func (t *statTable) u16(off int) uint16 { return binary.BigEndian.Uint16(t.data[off:]) }
func (t *statTable) u32(off int) uint32 { return binary.BigEndian.Uint32(t.data[off:]) }

// fixed reads a Fixed (16.16) as float, F16DOT16::to_float.
func (t *statTable) fixed(off int) float32 { return float32(int32(t.u32(off))) / 65536 }

// axisTag returns the tag of design axis i, 0 (Null StatAxisRecord) out of
// range.
func (t *statTable) axisTag(i int) ot.Tag {
	if i >= t.designAxisCount {
		return 0
	}
	return ot.Tag(t.u32(t.designAxesOffset + i*8))
}

// axisValues returns the AxisValue tables in offset array order, without
// null offsets and without those that sanitize neuters.
// HarfBuzz equivalent: AxisValue::sanitize and the formats' sanitize and
// keep_axis_value in hb-ot-stat-table.hh:60-456
func (p *Plan) statAxisValues(t *statTable) []statAxisValue {
	// HarfBuzz equivalent: axis_value_is_outside_axis_range in
	// hb-ot-stat-table.hh:60-68
	outside := func(tag ot.Tag, value float32) bool {
		r, ok := p.userAxesLocation[tag]
		if !ok {
			return false
		}
		return value < r.Min || value > r.Max
	}
	var values []statAxisValue
	for i := 0; i < t.axisValueCount; i++ {
		rel := int(t.u16(t.axisValuesOffset + i*2))
		if rel == 0 {
			continue
		}
		off := t.axisValuesOffset + rel
		if off+2 > len(t.data) {
			continue // neutered by sanitize
		}
		v := statAxisValue{off: off, format: t.u16(off)}
		switch v.format {
		case 1, 2, 3:
			// AxisValueFormat1-3: axisIndex at 2, valueNameID at 6,
			// value (F1, F3) or nominalValue (F2) at 8.
			v.size = map[uint16]int{1: 12, 2: 20, 3: 16}[v.format]
			if off+v.size > len(t.data) {
				continue
			}
			v.keep = !outside(t.axisTag(int(t.u16(off+2))), t.fixed(off+8))
		case 4:
			if off+8 > len(t.data) {
				continue
			}
			axisCount := int(t.u16(off + 2))
			v.size = 8 + axisCount*6
			if off+v.size > len(t.data) {
				continue
			}
			v.keep = true
			for j := 0; j < axisCount; j++ {
				rec := off + 8 + j*6
				if outside(t.axisTag(int(t.u16(rec))), t.fixed(rec+2)) {
					v.keep = false
					break
				}
			}
		default:
			// Unknown formats sanitize but are never kept.
			v.size = 2
		}
		if v.format >= 1 && v.format <= 4 {
			v.nameID = t.u16(off + 6)
		}
		values = append(values, v)
	}
	return values
}

// subsetSTAT writes STAT for an instance: the header and design axes are
// copied, the axis values outside the axis ranges are dropped. The layout
// is the one of HarfBuzz' serializer: the root object (header and design
// axes), the offset array, then the axis values in reverse order, equal
// ones shared.
// HarfBuzz equivalent: STAT::subset in hb-ot-stat-table.hh:559-578,
// AxisValueOffsetArray::subset in :470-494, AxisValueFormat1-4::subset
func (p *Plan) subsetSTAT() []byte {
	t := p.parseSTAT()
	if t == nil {
		return nil
	}
	root := append([]byte(nil), t.data[:20]...)
	for i := 0; i < t.designAxisCount; i++ {
		root = append(root, t.data[t.designAxesOffset+i*8:t.designAxesOffset+i*8+8]...)
	}
	if t.designAxisCount > 0 {
		binary.BigEndian.PutUint32(root[8:], 20)
	}

	var kept [][]byte
	for _, v := range p.statAxisValues(t) {
		if v.keep {
			kept = append(kept, t.data[v.off:v.off+v.size])
		}
	}
	binary.BigEndian.PutUint16(root[12:], uint16(len(kept)))
	// An empty offset array packs to nothing; the NN offset stays 0.
	binary.BigEndian.PutUint32(root[14:], 0)
	if len(kept) == 0 {
		return root
	}

	// pop_pack places each object before the ones packed earlier and
	// shares equal objects: the first of equal values is packed, the
	// values first to last, then the array, then the root.
	arrayLen := len(kept) * 2
	var unique [][]byte
	pos := make(map[string]int)
	for _, v := range kept {
		if _, ok := pos[string(v)]; !ok {
			pos[string(v)] = 0
			unique = append(unique, v)
		}
	}
	var values []byte
	for i := len(unique) - 1; i >= 0; i-- {
		pos[string(unique[i])] = arrayLen + len(values)
		values = append(values, unique[i]...)
	}
	array := make([]byte, arrayLen)
	for i, v := range kept {
		binary.BigEndian.PutUint16(array[i*2:], uint16(pos[string(v)]))
	}
	binary.BigEndian.PutUint32(root[14:], uint32(len(root)))
	out := append(root, array...)
	return append(out, values...)
}
