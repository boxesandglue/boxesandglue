package subset

import (
	"encoding/binary"
	"math"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Metrics of an instanced font: the advances and side bearings of the
// retained glyphs at the instance, their bounds and the font bounding
// box, from which hmtx, vmtx, hhea, vhea, head and OS/2 are written.
// HarfBuzz keeps them in hmtx_map, vmtx_map, bounds_width_vec,
// bounds_height_vec and head_maxp_info of the plan; glyf fills them when
// it instances the glyphs (not ported yet, textshape#8), CFF2 in
// update_instance_metrics_map_from_cff2.

// mtxEntry is an advance and a side bearing.
type mtxEntry struct {
	advance uint
	sb      int
}

// headMaxpInfo is the font bounding box of the instanced glyphs and, for
// glyf, the maxp maxima and whether every left side bearing equals xMin.
// HarfBuzz equivalent: head_maxp_info_t in hb-subset-plan.hh:81-103
type headMaxpInfo struct {
	xMin, xMax, yMin, yMax int

	maxPoints, maxContours                   uint
	maxCompositePoints, maxCompositeContours uint
	maxComponentElements, maxComponentDepth  uint
	allXMinIsLsb                             bool
}

// noBounds marks a glyph whose bounds are unknown.
const noBounds = math.MaxUint32

// instanceMetrics holds the metrics of an instanced font. hmtxMap and
// vmtxMap are keyed by the new glyph ID, the bounds slices are indexed by
// it.
type instanceMetrics struct {
	hmtxMap, vmtxMap          map[ot.GlyphID]mtxEntry
	boundsWidth, boundsHeight []uint32
	head                      headMaxpInfo
}

// saturateAdd and saturateSub add and subtract ints without overflow
// beyond int32.
// HarfBuzz equivalent: hb_saturate_add, hb_saturate_sub in hb-algs.hh
func saturateAdd(a, b int) int {
	return max(math.MinInt32, min(math.MaxInt32, a+b))
}

func saturateSub(a, b int) int {
	return max(math.MinInt32, min(math.MaxInt32, a-b))
}

// updateInstanceMetricsFromCFF2 computes the metrics of the retained
// glyphs of an instanced CFF2 font: the extents of each glyph at the
// instance, the advances with the HVAR and VVAR deltas, the left side
// bearing from the extents and the top side bearing from the vertical
// origin.
// HarfBuzz equivalent: update_instance_metrics_map_from_cff2 in
// hb-subset-plan-var.cc:740-846 (HarfBuzz main: be6b6ab2b, cb56bae96)
func (p *Plan) updateInstanceMetricsFromCFF2() {
	if p.normalizedCoords == nil || p.cff2 == nil {
		return
	}
	coords := p.fontCoords

	m := &instanceMetrics{
		hmtxMap:      make(map[ot.GlyphID]mtxEntry),
		vmtxMap:      make(map[ot.GlyphID]mtxEntry),
		boundsWidth:  make([]uint32, p.numOutputGlyphs),
		boundsHeight: make([]uint32, p.numOutputGlyphs),
		head:         headMaxpInfo{xMin: 0x7FFF, xMax: -0x7FFF, yMin: 0x7FFF, yMax: -0x7FFF},
	}
	for i := range m.boundsWidth {
		m.boundsWidth[i] = noBounds
		m.boundsHeight[i] = noBounds
	}

	vmtx, vvar := p.parseVmtxForInstance()
	vo := p.newVOrigin(coords)

	for oldGID, newGID := range p.glyphMap {
		e, ok := p.cff2.GlyphExtentsAt(oldGID, coords, false)
		if !ok {
			continue
		}
		hasBounds := !(e.XBearing == 0 && e.Width == 0 && e.Height == 0 && e.YBearing == 0)
		if hasBounds {
			m.head.xMin = min(m.head.xMin, e.XBearing)
			m.head.xMax = max(m.head.xMax, saturateAdd(e.XBearing, e.Width))
			m.head.yMax = max(m.head.yMax, e.YBearing)
			m.head.yMin = min(m.head.yMin, saturateAdd(e.YBearing, e.Height))
		}

		if p.hmtx != nil {
			horiAW := float64(p.hmtx.GetAdvanceWidth(oldGID))
			if p.hvar.HasData() {
				horiAW += float64(roundf32(float32(p.hvar.GetAdvanceDelta(oldGID, coords))))
			}
			horiAW = math.Max(0, math.Min(65535, horiAW))
			lsb := e.XBearing
			if !hasBounds {
				lsb = int(p.hmtx.GetLsb(oldGID))
			}
			m.hmtxMap[newGID] = mtxEntry{advance: uint(horiAW), sb: lsb}
			if hasBounds {
				m.boundsWidth[newGID] = uint32(e.Width)
			}
		}

		if vmtx != nil {
			vertAW := float64(vmtx.GetAdvanceHeight(oldGID))
			if vvar.HasData() {
				vertAW += float64(roundf32(float32(vvar.GetAdvanceDelta(oldGID, coords))))
			}
			vertAW = math.Max(0, math.Min(65535, vertAW))
			var tsb int
			if vorgY, ok := vo.y(oldGID); hasBounds && ok {
				tsb = saturateSub(vorgY, e.YBearing)
			} else {
				tsb = int(vmtx.GetTsb(oldGID))
			}
			m.vmtxMap[newGID] = mtxEntry{advance: uint(vertAW), sb: tsb}
			if hasBounds {
				// HarfBuzz: hb_saturate_neg (extents.height)
				m.boundsHeight[newGID] = uint32(saturateSub(0, e.Height))
			}
		}
	}
	// No glyph contributed bounds: the inverted sentinels are not
	// written to head (or the FontBBox of a downgraded CFF).
	if m.head.xMin > m.head.xMax {
		m.head = headMaxpInfo{}
	}
	p.instMetrics = m
}

// parseVmtxForInstance returns the vmtx and VVAR tables of the source
// font, nil when it has none.
func (p *Plan) parseVmtxForInstance() (*ot.Vmtx, *ot.Hvar) {
	data, err := p.source.TableData(ot.TagVmtx)
	if err != nil || len(data) == 0 {
		return nil, nil
	}
	numLong := 0
	if vhea, err := p.source.TableData(ot.TagVhea); err == nil && len(vhea) >= 36 {
		numLong = int(binary.BigEndian.Uint16(vhea[34:]))
	}
	vmtx, err := ot.ParseVmtx(data, numLong, p.source.NumGlyphs())
	if err != nil {
		return nil, nil
	}
	var vvar *ot.Hvar
	if d, err := p.source.TableData(ot.TagVvar); err == nil {
		vvar, _ = ot.ParseVvar(d)
	}
	return vmtx, vvar
}

// vOrigin computes the vertical origin of CFF2 glyphs at the instance.
type vOrigin struct {
	p      *Plan
	coords []int
	vorg   *ot.VORG
	vvar   *ot.Hvar
	// fontAdvance is ascender - descender for the fallback
	fontAdvance, ascender int
}

// newVOrigin prepares the vertical origins of a CFF2 font (no glyf) at
// the font coordinates.
// HarfBuzz equivalent: hb_ot_get_glyph_v_origins in hb-ot-font.cc:633-800
func (p *Plan) newVOrigin(coords []int) *vOrigin {
	vo := &vOrigin{p: p, coords: coords}
	if d, err := p.source.TableData(ot.MakeTag('V', 'O', 'R', 'G')); err == nil {
		vo.vorg, _ = ot.ParseVORG(d)
	}
	if d, err := p.source.TableData(ot.TagVvar); err == nil {
		vo.vvar, _ = ot.ParseVvar(d)
	}
	if vo.vorg == nil {
		asc, desc := p.fontHExtents(coords)
		vo.ascender = asc
		vo.fontAdvance = asc - desc
	}
	return vo
}

// y returns the vertical origin of a glyph: from VORG with the VVAR delta
// at the instance, otherwise the glyph extents centered in the font's
// ascender and descender.
// HarfBuzz equivalent: hb_ot_get_glyph_v_origins in hb-ot-font.cc:664-799
// (the VORG branch and, for a font without glyf, the extents branch)
func (vo *vOrigin) y(gid ot.GlyphID) (int, bool) {
	if vo.vorg != nil {
		v := float32(vo.vorg.GetVertOriginY(gid))
		if hasNonZero(vo.coords) {
			v += float32(vo.vvar.GetVOrgDelta(gid, vo.coords))
		}
		return int(roundf32(v)), true
	}
	if e, ok := vo.p.cff2.GlyphExtentsAt(gid, vo.coords, true); ok {
		return max(math.MinInt32, min(math.MaxInt32, e.YBearing+((vo.fontAdvance+e.Height)>>1))), true
	}
	return vo.ascender, true
}

func hasNonZero(coords []int) bool {
	for _, c := range coords {
		if c != 0 {
			return true
		}
	}
	return false
}

// fontHExtents returns the ascender and descender of the font at coords:
// from OS/2 with USE_TYPO_METRICS, otherwise from hhea, with the MVAR
// deltas; without both 0.8 and -0.2 em.
// HarfBuzz equivalent: hb_ot_get_font_h_extents in hb-ot-font.cc:869-877,
// _hb_ot_metrics_get_position_common in hb-ot-metrics.cc:46-102 and
// get_h_extents_with_fallback in hb-font.hh:783-791 (scale upem)
func (p *Plan) fontHExtents(coords []int) (ascender, descender int) {
	mvar := p.parseMvar()
	metric := func(v int16, tag ot.Tag, asc bool) int {
		f := float64(float32(float64(v) + mvar.GetVar(tag, coords)))
		if asc {
			f = math.Abs(f)
		} else {
			f = -math.Abs(f)
		}
		return int(roundf32(float32(f)))
	}
	os2, _ := p.source.TableData(ot.TagOS2)
	hhea, _ := p.source.TableData(ot.TagHhea)
	useTypo := len(os2) >= 78 && binary.BigEndian.Uint16(os2[62:])&(1<<7) != 0
	switch {
	case useTypo:
		ascender = metric(int16(binary.BigEndian.Uint16(os2[68:])), ot.MakeTag('h', 'a', 's', 'c'), true)
		descender = metric(int16(binary.BigEndian.Uint16(os2[70:])), ot.MakeTag('h', 'd', 's', 'c'), false)
	case len(hhea) >= 36:
		ascender = metric(int16(binary.BigEndian.Uint16(hhea[4:])), ot.MakeTag('h', 'a', 's', 'c'), true)
		descender = metric(int16(binary.BigEndian.Uint16(hhea[6:])), ot.MakeTag('h', 'd', 's', 'c'), false)
	default:
		upem := 1000
		if head, err := p.source.TableData(ot.TagHead); err == nil && len(head) >= 20 {
			upem = int(binary.BigEndian.Uint16(head[18:]))
		}
		ascender = int(float64(upem) * .8)
		descender = ascender - upem
	}
	return ascender, descender
}

// parseMvar returns the MVAR table of the source font, nil without one.
func (p *Plan) parseMvar() *ot.Mvar {
	d, err := p.source.TableData(ot.TagMvar)
	if err != nil {
		return nil
	}
	m, _ := ot.ParseMvar(d)
	return m
}

// mvarField is a field of a table that MVAR varies.
type mvarField struct {
	tag    ot.Tag
	offset int
	signed bool
}

// applyMvarDeltas adds the MVAR deltas at the instance to the fields of
// a table, rounded.
// HarfBuzz equivalent: HB_ADD_MVAR_VAR in hb-ot-var-mvar-table.hh:175-181
func (p *Plan) applyMvarDeltas(mvar *ot.Mvar, out []byte, fields []mvarField) {
	for _, f := range fields {
		if f.offset+2 > len(out) {
			continue
		}
		raw := binary.BigEndian.Uint16(out[f.offset:])
		v := float32(raw)
		if f.signed {
			v = float32(int16(raw))
		}
		v = roundf32(v + float32(mvar.GetVar(f.tag, p.normalizedCoords)))
		if f.signed {
			binary.BigEndian.PutUint16(out[f.offset:], uint16(int16(max(math.MinInt16, min(math.MaxInt16, v)))))
		} else {
			binary.BigEndian.PutUint16(out[f.offset:], uint16(max(0, min(math.MaxUint16, v))))
		}
	}
}

// calcAvgCharWidth is the average of the non-zero advances of hmtxMap.
// HarfBuzz equivalent: OS2::calc_avg_char_width in
// hb-ot-os2-table.hh:212-227
func calcAvgCharWidth(hmtxMap map[ot.GlyphID]mtxEntry) int {
	num, total := 0, uint32(0)
	for _, e := range hmtxMap {
		if e.advance != 0 {
			total += uint32(e.advance)
			num++
		}
	}
	if num == 0 {
		return 0
	}
	return int(roundf64(float64(total) / float64(num)))
}
