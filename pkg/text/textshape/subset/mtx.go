package subset

import (
	"encoding/binary"
	"math"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// hmtx/vmtx subsetting, ported from HarfBuzz' hb-ot-hmtx-table.hh
// (hmtxvmtx::subset) and the head, maxp tables.

// mtxMetric returns the advance and side bearing of an old glyph ID.
type mtxMetric func(oldGID ot.GlyphID) (advance uint16, sb int16)

// subsetMtx writes a hmtx or vmtx table and returns it with the number of
// long metrics: trailing glyphs with the advance of the glyph before them
// are written as side bearings only. Glyph IDs without a glyph (holes with
// FlagRetainGIDs) have advance and side bearing 0.
// HarfBuzz equivalent: hb-ot-hmtx-table.hh:173-202 (serialize),
// hb-ot-hmtx-table.hh:204-260 (subset), hb-ot-hmtx-table.hh:396-406
// (get_new_gid_advance_unscaled)
func (p *Plan) subsetMtx(metric mtxMetric) (data []byte, numLongMetrics int) {
	advanceOfNew := func(newGID int) uint16 {
		oldGID, ok := p.reverseMap[ot.GlyphID(newGID)]
		if !ok {
			return 0
		}
		adv, _ := metric(oldGID)
		return adv
	}

	numLongMetrics = min(p.numOutputGlyphs, 0xFFFF)
	if numLongMetrics > 0 {
		lastAdvance := advanceOfNew(numLongMetrics - 1)
		for numLongMetrics > 1 && lastAdvance == advanceOfNew(numLongMetrics-2) {
			numLongMetrics--
		}
	}

	data = make([]byte, numLongMetrics*4+(p.numOutputGlyphs-numLongMetrics)*2)
	for newGID := 0; newGID < p.numOutputGlyphs; newGID++ {
		oldGID, ok := p.reverseMap[ot.GlyphID(newGID)]
		if !ok {
			continue
		}
		adv, sb := metric(oldGID)
		if newGID < numLongMetrics {
			binary.BigEndian.PutUint16(data[newGID*4:], adv)
			binary.BigEndian.PutUint16(data[newGID*4+2:], uint16(sb))
		} else {
			binary.BigEndian.PutUint16(data[numLongMetrics*4+(newGID-numLongMetrics)*2:], uint16(sb))
		}
	}
	return data, numLongMetrics
}

// subsetMtxHeader copies hhea or vhea with the new number of long
// metrics. An instance gets the MVAR deltas of the caret fields and, when
// the instanced metrics are known, the maximum advance, the minimum side
// bearings and the maximum extent of the instanced glyphs.
// HarfBuzz equivalent: hb-ot-hmtx-table.hh:74-138 (subset_update_header);
// for glyf the instanced metrics are not computed yet (textshape#8), the
// extents stay as they are then.
func (p *Plan) subsetMtxHeader(builder *FontBuilder, tag ot.Tag, numLongMetrics int) error {
	data, err := p.source.TableData(tag)
	if err != nil || len(data) < 36 {
		return ErrMissingTable
	}
	out := append([]byte(nil), data...)
	binary.BigEndian.PutUint16(out[34:], uint16(numLongMetrics))

	if p.IsInstanced() {
		horizontal := tag == ot.TagHhea
		fields := []mvarField{
			{ot.MakeTag('h', 'c', 'r', 's'), 18, true}, // caretSlopeRise
			{ot.MakeTag('h', 'c', 'r', 'n'), 20, true}, // caretSlopeRun
			{ot.MakeTag('h', 'c', 'o', 'f'), 22, true}, // caretOffset
		}
		if !horizontal {
			fields = []mvarField{
				{ot.MakeTag('v', 'c', 'r', 's'), 18, true},
				{ot.MakeTag('v', 'c', 'r', 'n'), 20, true},
				{ot.MakeTag('v', 'c', 'o', 'f'), 22, true},
			}
		}
		mvar := p.parseMvar()
		p.applyMvarDeltas(mvar, out, fields)

		// hhea that repeats the typographic metrics of OS/2 gets them
		// with their MVAR deltas at the instance.
		// HarfBuzz equivalent: hb-ot-hmtx-table.hh:143-164
		if horizontal {
			if os2, err := p.source.TableData(ot.TagOS2); err == nil && len(os2) >= 74 &&
				binary.BigEndian.Uint16(out[4:]) == binary.BigEndian.Uint16(os2[68:]) &&
				binary.BigEndian.Uint16(out[6:]) == binary.BigEndian.Uint16(os2[70:]) &&
				binary.BigEndian.Uint16(out[8:]) == binary.BigEndian.Uint16(os2[72:]) {
				for _, f := range []struct {
					tag     ot.Tag
					hhea    int
					os2Base int
				}{
					{ot.MakeTag('h', 'a', 's', 'c'), 4, 68}, // ascender = sTypoAscender
					{ot.MakeTag('h', 'd', 's', 'c'), 6, 70}, // descender = sTypoDescender
					{ot.MakeTag('h', 'l', 'g', 'p'), 8, 72}, // lineGap = sTypoLineGap
				} {
					v := roundf32(float32(int16(binary.BigEndian.Uint16(os2[f.os2Base:]))) + float32(mvar.GetVar(f.tag, p.normalizedCoords)))
					binary.BigEndian.PutUint16(out[f.hhea:], uint16(int16(max(math.MinInt16, min(math.MaxInt16, v)))))
				}
			}
		}

		if m := p.instMetrics; m != nil {
			mtxMap, bounds := m.hmtxMap, m.boundsWidth
			if !horizontal {
				mtxMap, bounds = m.vmtxMap, m.boundsHeight
			}
			empty := true
			minLsb, minRsb, maxExtent := 0x7FFF, 0x7FFF, -0x7FFF
			maxAdv := uint(0)
			for gid, e := range mtxMap {
				maxAdv = max(maxAdv, e.advance)
				if bounds[gid] != noBounds {
					empty = false
					// Unsigned arithmetic in HarfBuzz, converted to int.
					rsb := int(int32(uint32(e.advance) - uint32(e.sb) - bounds[gid]))
					extent := int(int32(uint32(e.sb) + bounds[gid]))
					minLsb = min(minLsb, e.sb)
					minRsb = min(minRsb, rsb)
					maxExtent = max(maxExtent, extent)
				}
			}
			binary.BigEndian.PutUint16(out[10:], uint16(maxAdv))
			if !empty {
				binary.BigEndian.PutUint16(out[12:], uint16(int16(minLsb)))
				binary.BigEndian.PutUint16(out[14:], uint16(int16(minRsb)))
				binary.BigEndian.PutUint16(out[16:], uint16(int16(maxExtent)))
			}
		}
	}
	builder.AddTable(tag, out)
	return nil
}

// instancedMtx returns the metric of an old glyph from the instanced
// metrics: glyphs without an entry keep their metrics without variations.
// HarfBuzz equivalent: hmtxvmtx::subset in hb-ot-hmtx-table.hh:222-235
func (p *Plan) instancedMtx(mtxMap map[ot.GlyphID]mtxEntry, oldGID ot.GlyphID, fallback mtxMetric) (uint16, int16) {
	if e, ok := mtxMap[p.glyphMap[oldGID]]; ok {
		return uint16(e.advance), int16(e.sb)
	}
	return fallback(oldGID)
}

// subsetHmtx writes hmtx and hhea. When axes are pinned, the advances
// come from the instanced advances (HVAR deltas applied).
func (p *Plan) subsetHmtx(builder *FontBuilder) error {
	if p.hmtx == nil {
		return ErrMissingTable
	}
	data, n := p.subsetMtx(func(oldGID ot.GlyphID) (uint16, int16) {
		if p.instMetrics != nil {
			return p.instancedMtx(p.instMetrics.hmtxMap, oldGID, p.hmtx.GetMetrics)
		}
		adv, lsb := p.hmtx.GetMetrics(oldGID)
		if p.IsInstanced() {
			adv = p.GetInstancedAdvance(oldGID)
		}
		return adv, lsb
	})
	builder.AddTable(ot.TagHmtx, data)
	return p.subsetMtxHeader(builder, ot.TagHhea, n)
}

// subsetVmtx writes vmtx and vhea if the font has both.
func (p *Plan) subsetVmtx(builder *FontBuilder) error {
	if p.input.ShouldDropTable(ot.TagVmtx) || !p.source.HasTable(ot.TagVmtx) || !p.source.HasTable(ot.TagVhea) {
		return nil
	}
	vhea, err := p.source.TableData(ot.TagVhea)
	if err != nil || len(vhea) < 36 {
		return nil
	}
	data, err := p.source.TableData(ot.TagVmtx)
	if err != nil {
		return nil
	}
	vmtx, err := ot.ParseVmtx(data, int(binary.BigEndian.Uint16(vhea[34:])), p.source.NumGlyphs())
	if err != nil {
		return nil
	}
	noVar := func(oldGID ot.GlyphID) (uint16, int16) {
		return vmtx.GetAdvanceHeight(oldGID), vmtx.GetTsb(oldGID)
	}
	out, n := p.subsetMtx(func(oldGID ot.GlyphID) (uint16, int16) {
		if p.instMetrics != nil {
			return p.instancedMtx(p.instMetrics.vmtxMap, oldGID, noVar)
		}
		return noVar(oldGID)
	})
	builder.AddTable(ot.TagVmtx, out)
	if p.input.ShouldDropTable(ot.TagVhea) {
		return nil
	}
	return p.subsetMtxHeader(builder, ot.TagVhea, n)
}

// subsetHead copies head. For a font with glyf, indexToLocFormat is set to
// the format of the new loca table.
// An instance without glyf gets the bounding box of the instanced glyphs.
// HarfBuzz equivalent: OT/glyf/glyf-helpers.hh:54-84
// (_add_head_and_set_loca_version), hb-ot-head-table.hh:63-85
// (head::subset); the instancing branch of glyf (bounding box and flags
// from the instanced glyphs) is not ported.
func (p *Plan) subsetHead(builder *FontBuilder, hasGlyf, useShortLoca bool) error {
	data, err := p.source.TableData(ot.TagHead)
	if err != nil || len(data) < 54 {
		return ErrMissingTable
	}
	out := append([]byte(nil), data...)
	if hasGlyf {
		// HarfBuzz equivalent: _add_head_and_set_loca_version in
		// OT/glyf/glyf-helpers.hh:55-82
		var format uint16 = 1
		if useShortLoca {
			format = 0
		}
		binary.BigEndian.PutUint16(out[50:], format)
		if m := p.instMetrics; m != nil {
			binary.BigEndian.PutUint16(out[36:], uint16(int16(m.head.xMin)))
			binary.BigEndian.PutUint16(out[38:], uint16(int16(m.head.yMin)))
			binary.BigEndian.PutUint16(out[40:], uint16(int16(m.head.xMax)))
			binary.BigEndian.PutUint16(out[42:], uint16(int16(m.head.yMax)))
			flags := binary.BigEndian.Uint16(out[16:])
			if m.head.allXMinIsLsb {
				flags |= 1 << 1
			} else {
				flags &^= 1 << 1
			}
			binary.BigEndian.PutUint16(out[16:], flags)
		}
	} else if m := p.instMetrics; m != nil {
		binary.BigEndian.PutUint16(out[36:], uint16(int16(m.head.xMin)))
		binary.BigEndian.PutUint16(out[38:], uint16(int16(m.head.yMin)))
		binary.BigEndian.PutUint16(out[40:], uint16(int16(m.head.xMax)))
		binary.BigEndian.PutUint16(out[42:], uint16(int16(m.head.yMax)))
	}
	builder.AddTable(ot.TagHead, out)
	return nil
}

// subsetMaxp copies maxp with the new number of glyphs. With FlagNoHinting
// the hinting fields of a version 1.0 table are reset.
// An instanced glyf font gets the maxima of the instanced glyphs.
// HarfBuzz equivalent: hb-ot-maxp-table.hh:98-139 (maxp::subset,
// instancing_update_fields, drop_hint_fields)
func (p *Plan) subsetMaxp(builder *FontBuilder) error {
	data, err := p.source.TableData(ot.TagMaxp)
	if err != nil || len(data) < 6 {
		return ErrMissingTable
	}
	out := append([]byte(nil), data...)
	binary.BigEndian.PutUint16(out[4:], uint16(min(p.numOutputGlyphs, 0xFFFF)))
	if binary.BigEndian.Uint16(out) == 1 && len(out) >= 32 && p.input.Flags&FlagNoHinting != 0 {
		binary.BigEndian.PutUint16(out[14:], 1) // maxZones
		for off := 16; off <= 26; off += 2 {
			// maxTwilightPoints, maxStorage, maxFunctionDefs,
			// maxInstructionDefs, maxStackElements, maxSizeOfInstructions
			binary.BigEndian.PutUint16(out[off:], 0)
		}
	}
	if binary.BigEndian.Uint16(out) == 1 && len(out) >= 32 && p.IsInstanced() {
		info := headMaxpInfo{}
		if p.instMetrics != nil {
			info = p.instMetrics.head
		}
		binary.BigEndian.PutUint16(out[6:], uint16(info.maxPoints))
		binary.BigEndian.PutUint16(out[8:], uint16(info.maxContours))
		binary.BigEndian.PutUint16(out[10:], uint16(info.maxCompositePoints))
		binary.BigEndian.PutUint16(out[12:], uint16(info.maxCompositeContours))
		binary.BigEndian.PutUint16(out[28:], uint16(info.maxComponentElements))
		binary.BigEndian.PutUint16(out[30:], uint16(info.maxComponentDepth))
	}
	builder.AddTable(ot.TagMaxp, out)
	return nil
}
