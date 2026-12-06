package subset

// Building blocks for subsetting GSUB/GPOS leaf subtables: a small object
// packer for tables with 16-bit offsets, Coverage and ClassDef
// serialization and subsetting, Device and Anchor copying, and the
// ValueFormat helpers.
//
// HarfBuzz writes subtables through hb_serialize_context_t and its
// repacker. Only the structure of the result has to match, so the packer
// here lays children out after their parent and shares children with equal
// bytes under the same parent.

import (
	"encoding/binary"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// otObj is a table with Offset16 links to child tables.
type otObj struct {
	data  []byte
	links []otLink
}

// otLink is an Offset16 at pos in the parent's data.
type otLink struct {
	pos   int
	child *otObj
}

func (o *otObj) u16(v uint16) { o.data = binary.BigEndian.AppendUint16(o.data, v) }

// offset appends an Offset16 to child; a nil child writes a null offset.
func (o *otObj) offset(child *otObj) {
	pos := len(o.data)
	o.u16(0)
	if child != nil {
		o.links = append(o.links, otLink{pos: pos, child: child})
	}
}

// setU16 overwrites the uint16 at pos.
func (o *otObj) setU16(pos int, v uint16) { binary.BigEndian.PutUint16(o.data[pos:], v) }

// pack lays out o and its children. ok is false when an offset does not
// fit into 16 bits.
func (o *otObj) pack() (out []byte, ok bool) {
	out = append([]byte(nil), o.data...)
	seen := make(map[string]int)
	for _, l := range o.links {
		b, ok := l.child.pack()
		if !ok {
			return nil, false
		}
		off, found := seen[string(b)]
		if !found {
			off = len(out)
			seen[string(b)] = off
			out = append(out, b...)
		}
		if off > 0xFFFF {
			return nil, false
		}
		binary.BigEndian.PutUint16(out[l.pos:], uint16(off))
	}
	return out, true
}

// sortedGlyphs returns the glyphs of a set in ascending order.
func sortedGlyphs(set map[ot.GlyphID]bool) []ot.GlyphID {
	out := make([]ot.GlyphID, 0, len(set))
	for g := range set {
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// coverageHas reports whether glyph g is in cov.
func coverageHas(cov *ot.Coverage, g ot.GlyphID) bool {
	return cov != nil && cov.GetCoverage(g) != ot.NotCovered
}

// coverageGlyphs returns the glyphs of cov in coverage index order.
func coverageGlyphs(cov *ot.Coverage) []ot.GlyphID {
	if cov == nil {
		return nil
	}
	return cov.Glyphs()
}

// serializeCoverage writes a Coverage table for sorted glyphs, choosing
// the format like HarfBuzz.
// HarfBuzz equivalent: OT/Layout/Common/Coverage.hh:144-187 (Coverage::serialize),
// CoverageFormat1.hh and CoverageFormat2.hh (serialize)
func serializeCoverage(glyphs []ot.GlyphID) *otObj {
	numRanges := 0
	last := -2
	unsorted := false
	for _, g := range glyphs {
		if last != -2 && int(g) < last {
			unsorted = true
		}
		if last+1 != int(g) {
			numRanges++
		}
		last = int(g)
	}
	o := &otObj{}
	if !unsorted && len(glyphs) <= numRanges*3 {
		o.u16(1)
		o.u16(uint16(len(glyphs)))
		for _, g := range glyphs {
			o.u16(uint16(g))
		}
		return o
	}
	o.u16(2)
	countPos := len(o.data)
	o.u16(0)
	n := 0
	for i := 0; i < len(glyphs); {
		j := i
		for j+1 < len(glyphs) && glyphs[j+1] == glyphs[j]+1 {
			j++
		}
		o.u16(uint16(glyphs[i]))
		o.u16(uint16(glyphs[j]))
		o.u16(uint16(i))
		n++
		i = j + 1
	}
	o.setU16(countPos, uint16(n))
	return o
}

// subsetCoverage maps the glyphs of cov through glyphMapGSUB and drops
// the glyphs that are not retained. ok is false when no glyph is left.
// HarfBuzz equivalent: OT/Layout/Common/Coverage.hh:189-204 (Coverage::subset)
func (p *Plan) subsetCoverage(cov *ot.Coverage) (o *otObj, ok bool) {
	var glyphs []ot.GlyphID
	numGlyphs := ot.GlyphID(p.source.NumGlyphs())
	for _, g := range coverageGlyphs(cov) {
		if g >= numGlyphs {
			continue
		}
		if ng, ok := p.glyphMapGSUB[g]; ok {
			glyphs = append(glyphs, ng)
		}
	}
	sort.Slice(glyphs, func(i, j int) bool { return glyphs[i] < glyphs[j] })
	return serializeCoverage(glyphs), len(glyphs) > 0
}

// glyphClass is a (new glyph, class) pair of a ClassDef.
type glyphClass struct {
	glyph ot.GlyphID
	class uint16
}

// serializeClassDef writes a ClassDef table for pairs sorted by glyph,
// leaving out class 0 and choosing the format like HarfBuzz.
// HarfBuzz equivalent: hb-ot-layout-common.hh:2071-2133 (ClassDef::serialize),
// ClassDefFormat1_3::serialize, ClassDefFormat2_4::serialize
func serializeClassDef(withZero []glyphClass) *otObj {
	var it []glyphClass
	for _, e := range withZero {
		if e.class != 0 {
			it = append(it, e)
		}
	}
	format := 2
	if len(it) > 0 {
		glyphMin, glyphMax := it[0].glyph, it[0].glyph
		numRanges := 1
		prevGID, prevClass := glyphMin, it[0].class
		for _, e := range it {
			if e.glyph == glyphMin {
				continue
			}
			if e.glyph > glyphMax {
				glyphMax = e.glyph
			}
			if e.glyph != prevGID+1 || e.class != prevClass {
				numRanges++
			}
			prevGID, prevClass = e.glyph, e.class
		}
		if 1+int(glyphMax-glyphMin+1) <= numRanges*3 {
			format = 1
		}
	}
	o := &otObj{}
	if format == 1 {
		glyphMin, glyphMax := it[0].glyph, it[len(it)-1].glyph
		values := make([]uint16, int(glyphMax-glyphMin)+1)
		for _, e := range it {
			values[e.glyph-glyphMin] = e.class
		}
		o.u16(1)
		o.u16(uint16(glyphMin))
		o.u16(uint16(len(values)))
		for _, v := range values {
			o.u16(v)
		}
		return o
	}
	o.u16(2)
	countPos := len(o.data)
	o.u16(0)
	n := 0
	for i := 0; i < len(it); {
		j := i
		for j+1 < len(it) && it[j+1].glyph == it[j].glyph+1 && it[j+1].class == it[i].class {
			j++
		}
		o.u16(uint16(it[i].glyph))
		o.u16(uint16(it[j].glyph))
		o.u16(it[i].class)
		n++
		i = j + 1
	}
	o.setU16(countPos, uint16(n))
	return o
}

// classMap maps old to new class values.
type classMap map[uint16]uint16

// subsetClassDef subsets cd against glyphSetGSUB, optionally restricted
// to the glyphs of filter, and renumbers the classes into klassMap. With
// useClassZero the lowest class may become class 0 when every retained
// glyph has a class.
// HarfBuzz equivalent: hb-ot-layout-common.hh:1545-1594 (ClassDefFormat1_3::subset),
// :1810-1866 (ClassDefFormat2_4::subset), :1462-1491 (ClassDef_remap_and_serialize)
func (p *Plan) subsetClassDef(cd *ot.ClassDef, useClassZero bool, filter *ot.Coverage) (*otObj, classMap) {
	var pairs []glyphClass
	origClasses := make(map[uint16]bool)
	glyphCount := 0
	for _, g := range sortedGlyphs(p.glyphSetGSUB) {
		inFilter := filter == nil || coverageHas(filter, g)
		if inFilter {
			glyphCount++
		}
		if cd == nil {
			continue
		}
		klass := uint16(cd.GetClass(g))
		if klass == 0 || !inFilter {
			continue
		}
		ng, ok := p.glyphMap[g]
		if !ok {
			continue
		}
		pairs = append(pairs, glyphClass{glyph: ng, class: klass})
		origClasses[klass] = true
	}
	useClassZero = useClassZero && glyphCount <= len(pairs)

	m := make(classMap)
	if !useClassZero {
		m[0] = 0
	}
	idx := uint16(0)
	if _, ok := m[0]; ok {
		idx = 1
	}
	classes := make([]int, 0, len(origClasses))
	for k := range origClasses {
		classes = append(classes, int(k))
	}
	sort.Ints(classes)
	for _, k := range classes {
		if _, ok := m[uint16(k)]; ok {
			continue
		}
		m[uint16(k)] = idx
		idx++
	}
	for i := range pairs {
		pairs[i].class = m[pairs[i].class]
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].glyph < pairs[j].glyph })
	return serializeClassDef(pairs), m
}

// noVariationsIndex is HB_OT_LAYOUT_NO_VARIATIONS_INDEX.
const noVariationsIndex = 0xFFFFFFFF

// varIdxDelta is an entry of layout_variation_idx_delta_map: the new
// variation index and the delta to add to the default value.
type varIdxDelta struct {
	varIdx uint32
	delta  int
}

// copyDevice copies a Device table. nil means HarfBuzz writes a null
// offset: an unknown format, or a VariationIndex that is not retained or
// was mapped to "no variations" by instancing (an instanced row of
// zeros).
// HarfBuzz equivalent: hb-ot-layout-common.hh:6616-6636 (Device::copy),
// HintingDevice::copy, :6464-6486 (VariationDevice::copy)
func (p *Plan) copyDevice(d *ot.Device) *otObj {
	if d == nil {
		return nil
	}
	switch d.Format {
	case 1, 2, 3:
		return &otObj{data: append([]byte(nil), d.Raw()...)}
	case ot.DeviceFormatVariationIndex:
		v, ok := p.layoutVariationIdxDeltaMap[d.VarIdx]
		if !ok || v.varIdx == noVariationsIndex {
			return nil
		}
		o := &otObj{}
		o.u16(uint16(v.varIdx >> 16))
		o.u16(uint16(v.varIdx))
		o.u16(ot.DeviceFormatVariationIndex)
		return o
	}
	return nil
}

// deviceVariationIndex is Device::get_variation_index.
func deviceVariationIndex(d *ot.Device) uint32 {
	if d == nil || !d.IsVariationDevice() {
		return noVariationsIndex
	}
	return d.VarIdx
}

// subsetAnchor subsets an Anchor table; nil means the subset failed and
// the offset is written as null.
// HarfBuzz equivalent: OT/Layout/GPOS/Anchor.hh (Anchor::subset),
// AnchorFormat1.hh (copy), AnchorFormat2.hh, AnchorFormat3.hh (subset)
func (p *Plan) subsetAnchor(a *ot.Anchor) *otObj {
	if a == nil {
		return nil
	}
	format1 := func(x, y int) *otObj {
		o := &otObj{}
		o.u16(1)
		o.u16(uint16(int16(x)))
		o.u16(uint16(int16(y)))
		return o
	}
	switch a.Format {
	case 1:
		return format1(int(a.X), int(a.Y))
	case 2:
		if p.input.Flags&FlagNoHinting != 0 {
			// AnchorFormat 2 just contains extra hinting information,
			// so if hints are being dropped convert to format 1.
			return format1(int(a.X), int(a.Y))
		}
		o := format1(int(a.X), int(a.Y))
		o.setU16(0, 2)
		o.u16(a.AnchorPoint)
		return o
	case 3:
		x, y := int(a.X), int(a.Y)
		xVarIdx := deviceVariationIndex(a.XDevice)
		if xVarIdx != noVariationsIndex {
			v, ok := p.layoutVariationIdxDeltaMap[xVarIdx]
			if !ok {
				return nil
			}
			xVarIdx = v.varIdx
			x += v.delta
		}
		yVarIdx := deviceVariationIndex(a.YDevice)
		if yVarIdx != noVariationsIndex {
			v, ok := p.layoutVariationIdxDeltaMap[yVarIdx]
			if !ok {
				return nil
			}
			yVarIdx = v.varIdx
			y += v.delta
		}
		if x < -0x8000 || x > 0x7FFF || y < -0x8000 || y > 0x7FFF {
			return nil
		}
		noDowngrade := (a.XDevice != nil && !a.XDevice.IsVariationDevice()) ||
			xVarIdx != noVariationsIndex ||
			yVarIdx != noVariationsIndex ||
			(a.YDevice != nil && !a.YDevice.IsVariationDevice())
		if !noDowngrade {
			return format1(x, y)
		}
		o := format1(x, y)
		o.setU16(0, 3)
		o.offset(p.copyDevice(a.XDevice))
		o.offset(p.copyDevice(a.YDevice))
		return o
	}
	return nil
}

// valueFormatFlags are the ValueFormat flags in record order, with the
// accessors for the value and the device of a ValueRecord.
var valueFormatFlags = []uint16{
	ot.ValueFormatXPlacement, ot.ValueFormatYPlacement,
	ot.ValueFormatXAdvance, ot.ValueFormatYAdvance,
	ot.ValueFormatXPlaDevice, ot.ValueFormatYPlaDevice,
	ot.ValueFormatXAdvDevice, ot.ValueFormatYAdvDevice,
}

// valueOf returns the int16 value of a placement or advance flag.
func valueOf(vr *ot.ValueRecord, flag uint16) int16 {
	switch flag {
	case ot.ValueFormatXPlacement:
		return vr.XPlacement
	case ot.ValueFormatYPlacement:
		return vr.YPlacement
	case ot.ValueFormatXAdvance:
		return vr.XAdvance
	case ot.ValueFormatYAdvance:
		return vr.YAdvance
	}
	return 0
}

// deviceOf returns the Device of a device flag, nil for a null offset.
func deviceOf(vr *ot.ValueRecord, flag uint16) *ot.Device {
	if vr.Devices == nil {
		return nil
	}
	switch flag {
	case ot.ValueFormatXPlaDevice:
		return vr.Devices.XPlacement
	case ot.ValueFormatYPlaDevice:
		return vr.Devices.YPlacement
	case ot.ValueFormatXAdvDevice:
		return vr.Devices.XAdvance
	case ot.ValueFormatYAdvDevice:
		return vr.Devices.YAdvance
	}
	return nil
}

// deviceFlagFor returns the device flag that belongs to a value flag.
func deviceFlagFor(flag uint16) uint16 { return flag << 4 }

// sameValues reports whether two value records have the same raw values
// (Device tables compare by offset, which the ot parser keeps as pointer
// identity).
func sameValues(a, b *ot.ValueRecord) bool {
	if a.XPlacement != b.XPlacement || a.YPlacement != b.YPlacement ||
		a.XAdvance != b.XAdvance || a.YAdvance != b.YAdvance {
		return false
	}
	var da, db ot.ValueDevices
	if a.Devices != nil {
		da = *a.Devices
	}
	if b.Devices != nil {
		db = *b.Devices
	}
	return da == db
}

// instancingVarIdxMap is the layout variation index map for the
// instancing branch of effectiveValueFormat; it is never nil, like
// HarfBuzz' &plan->layout_variation_idx_delta_map, also when GDEF has no
// variation store.
func (p *Plan) instancingVarIdxMap() map[uint32]varIdxDelta {
	if p.layoutVariationIdxDeltaMap == nil {
		return map[uint32]varIdxDelta{}
	}
	return p.layoutVariationIdxDeltaMap
}

// effectiveValueFormat drops the flags whose fields are not needed.
// A non-nil varIdxMap selects the instancing branch (update_var_flag):
// a device stays only if its row is still variable, and a device whose
// delta at the instance is not zero needs the base field to carry it.
// HarfBuzz equivalent: OT/Layout/GPOS/ValueFormat.hh:197-224 (ValueFormat::get_effective_format),
// :475-497 (should_drop, update_var_flag)
func effectiveValueFormat(format uint16, vr *ot.ValueRecord, stripHints, stripEmpty bool, varIdxMap map[uint32]varIdxDelta) uint16 {
	for _, flag := range valueFormatFlags {
		if format&flag == 0 {
			continue
		}
		isDevice := flag >= ot.ValueFormatXPlaDevice
		if stripHints && isDevice {
			format &^= flag
			continue
		}
		if varIdxMap != nil && isDevice {
			if d := deviceOf(vr, flag); d != nil {
				if v, ok := varIdxMap[deviceVariationIndex(d)]; ok {
					if v.delta != 0 {
						format |= flag >> 4
					}
					if v.varIdx != noVariationsIndex {
						continue
					}
				}
			}
			format &^= flag
			continue
		}
		if stripEmpty {
			empty := false
			if isDevice {
				empty = deviceOf(vr, flag) == nil
			} else {
				empty = valueOf(vr, flag) == 0
			}
			if empty {
				format &^= flag
			}
		}
	}
	return format
}

// stripHintsForValues returns the strip_hints argument HarfBuzz uses
// with --no-hinting: hints of a variable font stay unless the font has no
// GDEF variation store after subsetting.
// HarfBuzz equivalent: OT/Layout/GPOS/SinglePosFormat1.hh:156-171 (and the
// same code in SinglePosFormat2, PairPosFormat1, PairPosFormat2)
func (p *Plan) stripHintsForValues() bool {
	hasFvar := p.source.HasTable(ot.TagFvar)
	strip := !hasFvar
	if hasFvar && !p.hasGDEFVarStore {
		strip = true
	}
	return strip
}

// copyValues appends the fields of vr that new format keeps; vr has the
// source format. A base field only the new format has (for the delta of
// a device at the instance) starts at 0. Device tables become links of
// o.
// HarfBuzz equivalent: OT/Layout/GPOS/ValueFormat.hh:236-282 (ValueFormat::copy_values),
// copy_value, :370-381 (add_delta_to_value), copy_device
func (p *Plan) copyValues(o *otObj, format, newFormat uint16, vr *ot.ValueRecord) {
	if format == 0 {
		return
	}
	valuePos := map[uint16]int{}
	for _, flag := range valueFormatFlags[:4] {
		if newFormat&flag == 0 {
			continue
		}
		var v int16
		if format&flag != 0 {
			v = valueOf(vr, flag)
		}
		valuePos[flag] = len(o.data)
		o.u16(uint16(v))
	}
	if format&0x00F0 == 0 {
		return
	}
	for _, flag := range valueFormatFlags[:4] {
		dflag := deviceFlagFor(flag)
		if format&dflag == 0 {
			continue
		}
		d := deviceOf(vr, dflag)
		if pos, ok := valuePos[flag]; ok && d != nil {
			if v, ok := p.layoutVariationIdxDeltaMap[deviceVariationIndex(d)]; ok {
				base := 0
				if format&flag != 0 {
					base = int(valueOf(vr, flag))
				}
				o.setU16(pos, uint16(base+v.delta))
			}
		}
		if newFormat&dflag == 0 {
			continue
		}
		o.offset(p.copyDevice(d))
	}
}

// valueRecordLen is ValueFormat::get_len.
func valueRecordLen(format uint16) int {
	n := 0
	for f := format & 0xFF; f != 0; f >>= 1 {
		n += int(f & 1)
	}
	return n
}
