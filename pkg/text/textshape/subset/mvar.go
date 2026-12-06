package subset

import (
	"encoding/binary"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// subsetMVAR instances MVAR for a partial instance: the item variation
// store is instanced to the new axis limits and optimized, every value
// record gets its new variation index. The records are written with
// the size of the struct (8 bytes), also when the source pads them. nil
// drops the table: the source is not usable or no variation is left.
// HarfBuzz equivalent: MVAR::subset in hb-ot-var-mvar-table.hh:92-130,
// VariationValueRecord::subset at :43-53
func (p *Plan) subsetMVAR() []byte {
	if p.allAxesPinned {
		return nil
	}
	src, err := p.source.TableData(ot.TagMvar)
	if err != nil || len(src) < 12 || binary.BigEndian.Uint16(src) != 1 {
		return nil
	}
	recordSize := int(binary.BigEndian.Uint16(src[6:]))
	recordCount := int(binary.BigEndian.Uint16(src[8:]))
	storeOff := int(binary.BigEndian.Uint16(src[10:]))
	if recordSize < 8 || 12+recordSize*recordCount > len(src) || storeOff == 0 || storeOff >= len(src) {
		return nil
	}

	var iv itemVariations
	if !iv.instantiate(src[storeOff:], p, true, true, nil) {
		return nil
	}
	store, ok := iv.serializeItemVarStore(p.axisTags)
	if !ok {
		return nil
	}

	out := make([]byte, 12, 12+8*recordCount+len(store))
	copy(out[0:4], src[0:4]) // version
	copy(out[4:6], src[4:6]) // reserved
	binary.BigEndian.PutUint16(out[6:], 8)
	binary.BigEndian.PutUint16(out[8:], uint16(recordCount))
	for i := 0; i < recordCount; i++ {
		rec := src[12+recordSize*i:]
		out = append(out, rec[:4]...) // valueTag
		varIdx := binary.BigEndian.Uint32(rec[4:])
		newIdx, ok := iv.varIdxMap[varIdx]
		if !ok {
			newIdx = noVariationsIndex
		}
		out = binary.BigEndian.AppendUint32(out, newIdx)
	}
	if len(out) > 0xFFFF {
		return nil
	}
	binary.BigEndian.PutUint16(out[10:], uint16(len(out)))
	return append(out, store...)
}
