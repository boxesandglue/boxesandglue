package ot

// GPOS (Glyph Positioning) Table Implementation
//
// This file implements OpenType GPOS table parsing and application.
// HarfBuzz equivalent files:
//   - hb-ot-layout-gpos-table.hh (Table definitions, positioning logic)
//   - hb-ot-layout-gsubgpos.hh (Shared lookup application logic)
//
// GPOS Lookup Types implemented:
//   Type 1: SinglePos (Lines ~50-200)
//   Type 2: PairPos (Lines ~200-600)
//   Type 3: CursivePos (Lines ~600-800)
//   Type 4: MarkBasePos (Lines ~800-1200)
//   Type 5: MarkLigPos (Lines ~1200-1600)
//   Type 6: MarkMarkPos (Lines ~1600-1900)
//
// Key functions:
//   - PropagateAttachmentOffsets: Propagate cursive/mark offsets (Line ~2270)
//   - ApplyGPOS: Main GPOS application (Line ~1950)
//
// Direction types:
//   - Direction, DirectionLTR, DirectionRTL (Lines ~20-40)

import (
	"encoding/binary"
	"math"
	"sort"
)

// roundAnchor rounds an anchor coordinate value.
// HarfBuzz equivalent: roundf() in AnchorFormat*.get_anchor()
func roundAnchor(v float64) float64 {
	return math.Round(v)
}

// GPOS lookup types
const (
	GPOSTypeSingle       = 1
	GPOSTypePair         = 2
	GPOSTypeCursive      = 3
	GPOSTypeMarkBase     = 4
	GPOSTypeMarkLig      = 5
	GPOSTypeMarkMark     = 6
	GPOSTypeContext      = 7
	GPOSTypeChainContext = 8
	GPOSTypeExtension    = 9
)

// ValueFormat flags - determine which values are present in a ValueRecord
const (
	ValueFormatXPlacement = 0x0001 // Horizontal adjustment for placement
	ValueFormatYPlacement = 0x0002 // Vertical adjustment for placement
	ValueFormatXAdvance   = 0x0004 // Horizontal adjustment for advance
	ValueFormatYAdvance   = 0x0008 // Vertical adjustment for advance
	ValueFormatXPlaDevice = 0x0010 // Device table for horizontal placement
	ValueFormatYPlaDevice = 0x0020 // Device table for vertical placement
	ValueFormatXAdvDevice = 0x0040 // Device table for horizontal advance
	ValueFormatYAdvDevice = 0x0080 // Device table for vertical advance
)

// ValueRecord holds positioning values.
type ValueRecord struct {
	XPlacement int16 // Horizontal adjustment for placement
	YPlacement int16 // Vertical adjustment for placement
	XAdvance   int16 // Horizontal adjustment for advance
	YAdvance   int16 // Vertical adjustment for advance
	// Devices holds the Device tables; nil when the value format has no
	// device flags. The shaper does not apply them yet.
	Devices *ValueDevices
}

// ValueDevices holds the Device tables of a ValueRecord. A nil entry is a
// null offset.
type ValueDevices struct {
	XPlacement, YPlacement, XAdvance, YAdvance *Device
}

// Device is a Device table (hinting, DeltaFormat 1-3) or a VariationIndex
// table (DeltaFormat 0x8000).
// HarfBuzz equivalent: hb-ot-layout-common.hh:4887-5170 (HintingDevice,
// VariationDevice, Device)
type Device struct {
	raw    []byte // the table as stored (HintingDevice::get_size bytes, 6 for VariationIndex)
	VarIdx uint32 // VariationIndex: outer<<16 | inner
	Format uint16 // DeltaFormat
}

// Device formats.
const (
	DeviceFormatVariationIndex = 0x8000
)

// Raw returns the table bytes as stored in the font.
func (d *Device) Raw() []byte { return d.raw }

// IsVariationDevice reports whether d is a VariationIndex table.
// HarfBuzz equivalent: hb-ot-layout-common.hh (Device::is_variation_device)
func (d *Device) IsVariationDevice() bool { return d.Format == DeviceFormatVariationIndex }

// deviceCache returns the same *Device for the same offset, so that equal
// offsets compare equal.
type deviceCache map[int]*Device

// newDeviceCache returns a cache for value records of the given format,
// nil when the format has no device flags.
func newDeviceCache(format uint16) deviceCache {
	if format&valueFormatDevices == 0 {
		return nil
	}
	return make(deviceCache)
}

// parseDevice parses the Device table at offset. It returns nil for a
// table that does not sanitize (HarfBuzz neuters the offset).
// HarfBuzz equivalent: hb-ot-layout-common.hh:4901-4912 (HintingDevice::get_size,
// sanitize), :5083-5101 (Device::sanitize)
func parseDevice(data []byte, offset int, dc deviceCache) *Device {
	if d, ok := dc[offset]; ok {
		return d
	}
	if offset+6 > len(data) {
		return nil
	}
	startSize := binary.BigEndian.Uint16(data[offset:])
	endSize := binary.BigEndian.Uint16(data[offset+2:])
	format := binary.BigEndian.Uint16(data[offset+4:])
	d := &Device{Format: format}
	switch format {
	case 1, 2, 3:
		size := 6
		if startSize <= endSize {
			size = 2 * (4 + int((endSize-startSize)>>(4-format)))
		}
		if offset+size > len(data) {
			return nil
		}
		d.raw = data[offset : offset+size]
	case DeviceFormatVariationIndex:
		d.raw = data[offset : offset+6]
		d.VarIdx = uint32(startSize)<<16 | uint32(endSize)
	default:
		d.raw = data[offset : offset+6]
	}
	if dc != nil {
		dc[offset] = d
	}
	return d
}

// valueFormatLen returns the number of int16 values in a ValueRecord with the given format.
func valueFormatLen(format uint16) int {
	count := 0
	for f := format & 0xFF; f != 0; f >>= 1 {
		if f&1 != 0 {
			count++
		}
	}
	return count
}

// valueFormatSize returns the byte size of a ValueRecord with the given format.
func valueFormatSize(format uint16) int {
	return valueFormatLen(format) * 2
}

// parseValueRecord parses a ValueRecord from data. Device offsets are
// relative to base; dc may be nil.
func parseValueRecord(data []byte, offset int, format uint16, base int, dc deviceCache) (ValueRecord, int) {
	var vr ValueRecord
	off := offset

	if format&ValueFormatXPlacement != 0 {
		vr.XPlacement = int16(binary.BigEndian.Uint16(data[off:]))
		off += 2
	}
	if format&ValueFormatYPlacement != 0 {
		vr.YPlacement = int16(binary.BigEndian.Uint16(data[off:]))
		off += 2
	}
	if format&ValueFormatXAdvance != 0 {
		vr.XAdvance = int16(binary.BigEndian.Uint16(data[off:]))
		off += 2
	}
	if format&ValueFormatYAdvance != 0 {
		vr.YAdvance = int16(binary.BigEndian.Uint16(data[off:]))
		off += 2
	}
	if format&valueFormatDevices == 0 {
		return vr, off - offset
	}
	vr.Devices = &ValueDevices{}
	for _, f := range []struct {
		flag uint16
		dev  **Device
	}{
		{ValueFormatXPlaDevice, &vr.Devices.XPlacement},
		{ValueFormatYPlaDevice, &vr.Devices.YPlacement},
		{ValueFormatXAdvDevice, &vr.Devices.XAdvance},
		{ValueFormatYAdvDevice, &vr.Devices.YAdvance},
	} {
		if format&f.flag == 0 {
			continue
		}
		if o := int(binary.BigEndian.Uint16(data[off:])); o != 0 {
			*f.dev = parseDevice(data, base+o, dc)
		}
		off += 2
	}

	return vr, off - offset
}

// valueFormatDevices is the mask of the device flags.
const valueFormatDevices = 0x00F0

// IsZero returns true if all values are zero.
func (vr *ValueRecord) IsZero() bool {
	return vr.XPlacement == 0 && vr.YPlacement == 0 &&
		vr.XAdvance == 0 && vr.YAdvance == 0
}

// GPOS represents the Glyph Positioning table.
type GPOS struct {

	// FeatureVariations (GPOS version 1.1+ only)
	// HarfBuzz: hb-ot-layout-common.hh - struct GSUBGPOS
	featureVariations *FeatureVariations

	// Cached parsed tables
	cachedFeatureList *FeatureList
	cachedScriptList  *ScriptList
	data              []byte

	lookups []*GPOSLookup

	version     uint32
	scriptList  uint16
	featureList uint16
	lookupList  uint16
}

// ParseGPOS parses a GPOS table from data.
func ParseGPOS(data []byte) (*GPOS, error) {
	if len(data) < 10 {
		return nil, ErrInvalidTable
	}

	p := NewParser(data)

	major, _ := p.U16()
	minor, _ := p.U16()
	version := uint32(major)<<16 | uint32(minor)

	if major != 1 || (minor != 0 && minor != 1) {
		return nil, ErrInvalidFormat
	}

	scriptList, _ := p.U16()
	featureList, _ := p.U16()
	lookupList, _ := p.U16()

	gpos := &GPOS{
		data:        data,
		version:     version,
		scriptList:  scriptList,
		featureList: featureList,
		lookupList:  lookupList,
	}

	if err := gpos.parseLookupList(); err != nil {
		return nil, err
	}

	// Parse FeatureVariations for version 1.1+
	// HarfBuzz: hb-ot-layout-common.hh - GSUBGPOS::get_feature_variations()
	if version >= 0x00010001 && len(data) >= 14 {
		fvOffset := binary.BigEndian.Uint32(data[10:])
		if fvOffset != 0 && int(fvOffset) < len(data) {
			gpos.featureVariations, _ = ParseFeatureVariations(data, int(fvOffset))
		}
	}

	return gpos, nil
}

func (g *GPOS) parseLookupList() error {
	off := int(g.lookupList)
	if off+2 > len(g.data) {
		return ErrInvalidOffset
	}

	lookupCount := int(binary.BigEndian.Uint16(g.data[off:]))
	if off+2+lookupCount*2 > len(g.data) {
		return ErrInvalidOffset
	}

	g.lookups = make([]*GPOSLookup, lookupCount)

	for i := 0; i < lookupCount; i++ {
		lookupOff := int(binary.BigEndian.Uint16(g.data[off+2+i*2:]))
		lookup, err := parseGPOSLookup(g.data, off+lookupOff)
		if err != nil {
			continue
		}
		g.lookups[i] = lookup
	}

	return nil
}

// NumLookups returns the number of lookups.
func (g *GPOS) NumLookups() int {
	return len(g.lookups)
}

// GetLookup returns the lookup at the given index.
func (g *GPOS) GetLookup(index int) *GPOSLookup {
	if index < 0 || index >= len(g.lookups) {
		return nil
	}
	return g.lookups[index]
}

// FindVariationsIndex finds the matching FeatureVariations record index for the
// given normalized coordinates (in F2DOT14 format).
// Returns VariationsNotFoundIndex if no record matches or no FeatureVariations table exists.
// HarfBuzz: hb_ot_layout_table_find_feature_variations() in hb-ot-layout.cc
func (g *GPOS) FindVariationsIndex(coords []int) uint32 {
	if g.featureVariations == nil {
		return VariationsNotFoundIndex
	}
	return g.featureVariations.FindIndex(coords)
}

// GetFeatureVariations returns the FeatureVariations table, or nil if not present.
func (g *GPOS) GetFeatureVariations() *FeatureVariations {
	return g.featureVariations
}

// GPOSLookup represents a GPOS lookup table.
type GPOSLookup struct {
	subtables  []GPOSSubtable
	Type       uint16
	Flag       uint16
	MarkFilter uint16
}

// GPOSSubtable is the interface for GPOS lookup subtables.
type GPOSSubtable interface {
	// Apply applies the positioning to the glyphs at the current position.
	// Returns true if positioning was applied.
	Apply(ctx *OTApplyContext) bool
}

// Subtables returns the subtables for this lookup.
func (l *GPOSLookup) Subtables() []GPOSSubtable {
	return l.subtables
}

func parseGPOSLookup(data []byte, offset int) (*GPOSLookup, error) {
	if offset+6 > len(data) {
		return nil, ErrInvalidOffset
	}

	lookupType := binary.BigEndian.Uint16(data[offset:])
	lookupFlag := binary.BigEndian.Uint16(data[offset+2:])
	subtableCount := int(binary.BigEndian.Uint16(data[offset+4:]))

	if offset+6+subtableCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	lookup := &GPOSLookup{
		Type:      lookupType,
		Flag:      lookupFlag,
		subtables: make([]GPOSSubtable, 0, subtableCount),
	}

	// Check for MarkFilteringSet
	markFilterOff := 6 + subtableCount*2
	if lookupFlag&0x0010 != 0 {
		if offset+markFilterOff+2 > len(data) {
			return nil, ErrInvalidOffset
		}
		lookup.MarkFilter = binary.BigEndian.Uint16(data[offset+markFilterOff:])
	}

	for i := 0; i < subtableCount; i++ {
		subtableOff := int(binary.BigEndian.Uint16(data[offset+6+i*2:]))
		actualType := lookupType

		// Handle extension lookups
		if lookupType == GPOSTypeExtension {
			extOff := offset + subtableOff
			if extOff+8 > len(data) {
				continue
			}
			extFormat := binary.BigEndian.Uint16(data[extOff:])
			if extFormat != 1 {
				continue
			}
			actualType = binary.BigEndian.Uint16(data[extOff+2:])
			extOffset := binary.BigEndian.Uint32(data[extOff+4:])
			subtableOff += int(extOffset)
		}

		subtable, err := parseGPOSSubtable(data, offset+subtableOff, actualType)
		if err != nil {
			continue
		}
		if subtable != nil {
			lookup.subtables = append(lookup.subtables, subtable)
		}
	}

	return lookup, nil
}

func parseGPOSSubtable(data []byte, offset int, lookupType uint16) (GPOSSubtable, error) {
	if offset+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	switch lookupType {
	case GPOSTypeSingle:
		return parseSinglePos(data, offset)
	case GPOSTypePair:
		return parsePairPos(data, offset)
	case GPOSTypeCursive:
		return parseCursivePos(data, offset)
	case GPOSTypeMarkBase:
		return parseMarkBasePos(data, offset)
	case GPOSTypeMarkLig:
		return parseMarkLigPos(data, offset)
	case GPOSTypeMarkMark:
		return parseMarkMarkPos(data, offset)
	case GPOSTypeContext:
		return parseContextPos(data, offset)
	case GPOSTypeChainContext:
		return parseChainContextPos(data, offset)
	default:
		return nil, nil
	}
}

// --- Single Positioning ---

// SinglePos represents a Single Positioning subtable.
type SinglePos struct {
	coverage     *Coverage
	valueRecords []ValueRecord // Format 2: per-glyph values
	valueRecord  ValueRecord   // Format 1: single value for all
	format       uint16
	valueFormat  uint16
}

func parseSinglePos(data []byte, offset int) (*SinglePos, error) {
	if offset+6 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])
	coverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	valueFormat := binary.BigEndian.Uint16(data[offset+4:])

	coverage, err := ParseCoverage(data, offset+coverageOff)
	if err != nil {
		return nil, err
	}

	sp := &SinglePos{
		format:      format,
		coverage:    coverage,
		valueFormat: valueFormat,
	}

	switch format {
	case 1:
		// Single ValueRecord for all glyphs
		vr, _ := parseValueRecord(data, offset+6, valueFormat, offset, nil)
		sp.valueRecord = vr
		return sp, nil

	case 2:
		// Per-glyph ValueRecords
		valueCount := int(binary.BigEndian.Uint16(data[offset+6:]))
		vrSize := valueFormatSize(valueFormat)
		if offset+8+valueCount*vrSize > len(data) {
			return nil, ErrInvalidOffset
		}

		sp.valueRecords = make([]ValueRecord, valueCount)
		off := offset + 8
		dc := newDeviceCache(valueFormat)
		for i := 0; i < valueCount; i++ {
			vr, size := parseValueRecord(data, off, valueFormat, offset, dc)
			sp.valueRecords[i] = vr
			off += size
		}
		return sp, nil

	default:
		return nil, ErrInvalidFormat
	}
}

// Apply applies single positioning.
func (sp *SinglePos) Apply(ctx *OTApplyContext) bool {
	glyph := ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID
	coverageIndex := sp.coverage.GetCoverage(glyph)
	if coverageIndex == NotCovered {
		return false
	}

	var vr *ValueRecord
	switch sp.format {
	case 1:
		vr = &sp.valueRecord
	case 2:
		if int(coverageIndex) >= len(sp.valueRecords) {
			return false
		}
		vr = &sp.valueRecords[coverageIndex]
	default:
		return false
	}

	ctx.AdjustPosition(ctx.Buffer.Idx, vr)
	ctx.Buffer.Idx++
	return true
}

// Coverage returns the coverage table for this subtable.
func (sp *SinglePos) Coverage() *Coverage {
	return sp.coverage
}

// Format returns the subtable format (1 or 2).
func (sp *SinglePos) Format() uint16 {
	return sp.format
}

// ValueFormat returns the value format flags.
func (sp *SinglePos) ValueFormat() uint16 {
	return sp.valueFormat
}

// ValueRecord returns the value record (format 1 only).
func (sp *SinglePos) ValueRecord() ValueRecord {
	return sp.valueRecord
}

// ValueRecords returns the per-glyph value records (format 2 only).
func (sp *SinglePos) ValueRecords() []ValueRecord {
	return sp.valueRecords
}

// --- Pair Positioning (Kerning) ---

// PairPos represents a Pair Positioning subtable.
type PairPos struct {
	coverage *Coverage

	// Format 2: class-based
	classDef1 *ClassDef
	classDef2 *ClassDef

	// Format 1: per-glyph pair sets
	pairSets [][]PairValueRecord

	classMatrix  [][]PairClassRecord // [class1][class2]
	format       uint16
	valueFormat1 uint16
	valueFormat2 uint16

	class1Count uint16
	class2Count uint16
}

// PairValueRecord holds a pair of glyphs and their positioning values.
type PairValueRecord struct {
	SecondGlyph GlyphID
	Value1      ValueRecord
	Value2      ValueRecord
}

// PairClassRecord holds positioning values for a class pair.
type PairClassRecord struct {
	Value1 ValueRecord
	Value2 ValueRecord
}

func parsePairPos(data []byte, offset int) (*PairPos, error) {
	if offset+8 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])
	coverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	valueFormat1 := binary.BigEndian.Uint16(data[offset+4:])
	valueFormat2 := binary.BigEndian.Uint16(data[offset+6:])

	coverage, err := ParseCoverage(data, offset+coverageOff)
	if err != nil {
		return nil, err
	}

	pp := &PairPos{
		format:       format,
		coverage:     coverage,
		valueFormat1: valueFormat1,
		valueFormat2: valueFormat2,
	}

	switch format {
	case 1:
		return parsePairPosFormat1(data, offset, pp)
	case 2:
		return parsePairPosFormat2(data, offset, pp)
	default:
		return nil, ErrInvalidFormat
	}
}

func parsePairPosFormat1(data []byte, offset int, pp *PairPos) (*PairPos, error) {
	if offset+10 > len(data) {
		return nil, ErrInvalidOffset
	}

	pairSetCount := int(binary.BigEndian.Uint16(data[offset+8:]))
	if offset+10+pairSetCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	pp.pairSets = make([][]PairValueRecord, pairSetCount)
	dc := newDeviceCache(pp.valueFormat1 | pp.valueFormat2)
	recordSize := 2 + valueFormatSize(pp.valueFormat1) + valueFormatSize(pp.valueFormat2)

	for i := 0; i < pairSetCount; i++ {
		pairSetOff := int(binary.BigEndian.Uint16(data[offset+10+i*2:]))
		absOff := offset + pairSetOff

		if absOff+2 > len(data) {
			continue
		}
		pairCount := int(binary.BigEndian.Uint16(data[absOff:]))
		if absOff+2+pairCount*recordSize > len(data) {
			continue
		}

		records := make([]PairValueRecord, pairCount)
		off := absOff + 2
		for j := 0; j < pairCount; j++ {
			records[j].SecondGlyph = GlyphID(binary.BigEndian.Uint16(data[off:]))
			off += 2
			records[j].Value1, _ = parseValueRecord(data, off, pp.valueFormat1, absOff, dc)
			off += valueFormatSize(pp.valueFormat1)
			records[j].Value2, _ = parseValueRecord(data, off, pp.valueFormat2, absOff, dc)
			off += valueFormatSize(pp.valueFormat2)
		}
		pp.pairSets[i] = records
	}

	return pp, nil
}

func parsePairPosFormat2(data []byte, offset int, pp *PairPos) (*PairPos, error) {
	if offset+16 > len(data) {
		return nil, ErrInvalidOffset
	}

	classDef1Off := int(binary.BigEndian.Uint16(data[offset+8:]))
	classDef2Off := int(binary.BigEndian.Uint16(data[offset+10:]))
	class1Count := binary.BigEndian.Uint16(data[offset+12:])
	class2Count := binary.BigEndian.Uint16(data[offset+14:])

	classDef1, err := ParseClassDef(data, offset+classDef1Off)
	if err != nil {
		return nil, err
	}

	classDef2, err := ParseClassDef(data, offset+classDef2Off)
	if err != nil {
		return nil, err
	}

	pp.classDef1 = classDef1
	pp.classDef2 = classDef2
	pp.class1Count = class1Count
	pp.class2Count = class2Count

	// Parse class matrix
	recordSize := valueFormatSize(pp.valueFormat1) + valueFormatSize(pp.valueFormat2)
	matrixSize := int(class1Count) * int(class2Count) * recordSize
	if offset+16+matrixSize > len(data) {
		return nil, ErrInvalidOffset
	}

	pp.classMatrix = make([][]PairClassRecord, class1Count)
	off := offset + 16
	dc := newDeviceCache(pp.valueFormat1 | pp.valueFormat2)
	for c1 := 0; c1 < int(class1Count); c1++ {
		pp.classMatrix[c1] = make([]PairClassRecord, class2Count)
		for c2 := 0; c2 < int(class2Count); c2++ {
			pp.classMatrix[c1][c2].Value1, _ = parseValueRecord(data, off, pp.valueFormat1, offset, dc)
			off += valueFormatSize(pp.valueFormat1)
			pp.classMatrix[c1][c2].Value2, _ = parseValueRecord(data, off, pp.valueFormat2, offset, dc)
			off += valueFormatSize(pp.valueFormat2)
		}
	}

	return pp, nil
}

// Apply applies pair positioning (kerning).
// HarfBuzz equivalent: OT/Layout/GPOS/PairPosFormat1.hh:145-180,
// OT/Layout/GPOS/PairPosFormat2.hh:236-386 (apply)
func (pp *PairPos) Apply(ctx *OTApplyContext) bool {
	buf := ctx.Buffer
	glyph := buf.Info[buf.Idx].GlyphID
	coverageIndex := pp.coverage.GetCoverage(glyph)
	if coverageIndex == NotCovered {
		return false
	}

	skippyIter := ctx.iterInput()
	skippyIter.resetFast(buf.Idx)
	var unsafeTo int
	if !skippyIter.next(&unsafeTo, 0) {
		buf.unsafeToConcat(buf.Idx, unsafeTo)
		return false
	}

	switch pp.format {
	case 1:
		return pp.applyFormat1(ctx, coverageIndex, skippyIter.idx)
	case 2:
		return pp.applyFormat2(ctx, glyph, skippyIter.idx)
	default:
		return false
	}
}

// applyFormat1 looks up the second glyph in the pair set.
// HarfBuzz equivalent: OT/Layout/GPOS/PairSet.hh:166-224 (PairSet::apply)
func (pp *PairPos) applyFormat1(ctx *OTApplyContext, coverageIndex uint32, pos int) bool {
	buf := ctx.Buffer
	var pairSet []PairValueRecord
	if int(coverageIndex) < len(pp.pairSets) {
		pairSet = pp.pairSets[coverageIndex]
	}

	nextGlyph := buf.Info[pos].GlyphID
	idx := sort.Search(len(pairSet), func(i int) bool {
		return pairSet[i].SecondGlyph >= nextGlyph
	})
	if idx >= len(pairSet) || pairSet[idx].SecondGlyph != nextGlyph {
		buf.unsafeToConcat(buf.Idx, pos+1)
		return false
	}

	record := &pairSet[idx]
	appliedFirst := pp.valueFormat1 != 0 && ctx.applyValue(buf.Idx, &record.Value1)
	appliedSecond := pp.valueFormat2 != 0 && ctx.applyValue(pos, &record.Value2)

	if appliedFirst || appliedSecond {
		buf.unsafeToBreak(buf.Idx, pos+1)
	} else {
		// Even a zero-valued pair record is a concat hazard.
		buf.unsafeToConcat(buf.Idx, pos+1)
	}

	if pp.valueFormat2 != 0 {
		pos++
		// https://github.com/harfbuzz/harfbuzz/issues/3824
		// https://github.com/harfbuzz/harfbuzz/issues/3888#issuecomment-1326781116
		buf.unsafeToBreak(buf.Idx, pos+1)
	}

	buf.Idx = pos
	return true
}

// applyFormat2 applies the class pair value.
// HarfBuzz equivalent: OT/Layout/GPOS/PairPosFormat2.hh:259-386 (apply,
// without HB_SPLIT_KERN)
func (pp *PairPos) applyFormat2(ctx *OTApplyContext, glyph GlyphID, pos int) bool {
	buf := ctx.Buffer
	class1 := pp.classDef1.GetClass(glyph)
	class2 := pp.classDef2.GetClass(buf.Info[pos].GlyphID)
	if class1 >= int(pp.class1Count) || class2 >= int(pp.class2Count) {
		buf.unsafeToConcat(buf.Idx, pos+1)
		return false
	}

	record := &pp.classMatrix[class1][class2]
	appliedFirst := pp.valueFormat1 != 0 && ctx.applyValue(buf.Idx, &record.Value1)
	appliedSecond := pp.valueFormat2 != 0 && ctx.applyValue(pos, &record.Value2)

	if appliedFirst || appliedSecond {
		buf.unsafeToBreak(buf.Idx, pos+1)
	} else {
		buf.unsafeToConcat(buf.Idx, pos+1)
	}

	if pp.valueFormat2 != 0 {
		pos++
		// https://github.com/harfbuzz/harfbuzz/issues/3824
		// https://github.com/harfbuzz/harfbuzz/issues/3888#issuecomment-1326781116
		buf.unsafeToBreak(buf.Idx, pos+1)
	}

	buf.Idx = pos
	return true
}

// Coverage returns the coverage table for this subtable.
func (pp *PairPos) Coverage() *Coverage {
	return pp.coverage
}

// Format returns the subtable format (1 or 2).
func (pp *PairPos) Format() uint16 {
	return pp.format
}

// ValueFormat1 returns the value format for the first glyph.
func (pp *PairPos) ValueFormat1() uint16 {
	return pp.valueFormat1
}

// ValueFormat2 returns the value format for the second glyph.
func (pp *PairPos) ValueFormat2() uint16 {
	return pp.valueFormat2
}

// PairSets returns the pair sets (format 1 only).
func (pp *PairPos) PairSets() [][]PairValueRecord {
	return pp.pairSets
}

// ClassDef1 returns the class definition for first glyphs (format 2 only).
func (pp *PairPos) ClassDef1() *ClassDef {
	return pp.classDef1
}

// ClassDef2 returns the class definition for second glyphs (format 2 only).
func (pp *PairPos) ClassDef2() *ClassDef {
	return pp.classDef2
}

// Class1Count returns the number of classes for first glyphs (format 2 only).
func (pp *PairPos) Class1Count() uint16 {
	return pp.class1Count
}

// Class2Count returns the number of classes for second glyphs (format 2 only).
func (pp *PairPos) Class2Count() uint16 {
	return pp.class2Count
}

// ClassMatrix returns the class matrix (format 2 only).
func (pp *PairPos) ClassMatrix() [][]PairClassRecord {
	return pp.classMatrix
}

// --- Cursive Attachment (Type 3) ---

// LookupFlag bit constants for GSUB/GPOS lookups.
const (
	// LookupFlagRightToLeft indicates right-to-left cursive attachment.
	LookupFlagRightToLeft = 0x0001
	// LookupFlagIgnoreBaseGlyphs causes base glyphs to be skipped.
	LookupFlagIgnoreBaseGlyphs = 0x0002
	// LookupFlagIgnoreLigatures causes ligature glyphs to be skipped.
	LookupFlagIgnoreLigatures = 0x0004
	// LookupFlagIgnoreMarks causes mark glyphs to be skipped.
	LookupFlagIgnoreMarks = 0x0008
	// LookupFlagUseMarkFilteringSet indicates that MarkFilteringSet is used.
	LookupFlagUseMarkFilteringSet = 0x0010
	// LookupFlagMarkAttachTypeMask is the mask for mark attachment type filtering.
	LookupFlagMarkAttachTypeMask = 0xFF00
)

// EntryExitRecord holds entry and exit anchors for cursive attachment.
type EntryExitRecord struct {
	EntryAnchor *Anchor // May be nil
	ExitAnchor  *Anchor // May be nil
}

// CursivePos represents a Cursive Attachment subtable (GPOS Type 3).
// It connects glyphs in cursive scripts (like Arabic) by aligning
// exit anchors with entry anchors of adjacent glyphs.
type CursivePos struct {
	coverage         *Coverage
	entryExitRecords []EntryExitRecord
	format           uint16
}

func parseCursivePos(data []byte, offset int) (*CursivePos, error) {
	if offset+6 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])
	if format != 1 {
		return nil, ErrInvalidFormat
	}

	coverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	entryExitCount := int(binary.BigEndian.Uint16(data[offset+4:]))

	if offset+6+entryExitCount*4 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverage, err := ParseCoverage(data, offset+coverageOff)
	if err != nil {
		return nil, err
	}

	cp := &CursivePos{
		format:           format,
		coverage:         coverage,
		entryExitRecords: make([]EntryExitRecord, entryExitCount),
	}

	for i := 0; i < entryExitCount; i++ {
		recOff := offset + 6 + i*4
		entryOff := int(binary.BigEndian.Uint16(data[recOff:]))
		exitOff := int(binary.BigEndian.Uint16(data[recOff+2:]))

		var entryAnchor, exitAnchor *Anchor
		if entryOff != 0 {
			entryAnchor, _ = parseAnchor(data, offset+entryOff)
		}
		if exitOff != 0 {
			exitAnchor, _ = parseAnchor(data, offset+exitOff)
		}

		cp.entryExitRecords[i] = EntryExitRecord{
			EntryAnchor: entryAnchor,
			ExitAnchor:  exitAnchor,
		}
	}

	return cp, nil
}

// reverseCursiveMinorOffset reverses the attachment chain when a child is
// reconnected to a new parent.
// HarfBuzz equivalent: reverse_cursive_minor_offset() in CursivePosFormat1.hh:53-77
//
// When child was already connected to someone else, this walks through its old
// chain and reverses the link direction, such that the whole tree of its
// previous connection now attaches to new parent.
func reverseCursiveMinorOffset(pos []GlyphPos, i int, direction Direction, newParent int) {
	chain := pos[i].AttachChain
	attachType := pos[i].AttachType
	if chain == 0 || (attachType&AttachTypeCursive) == 0 {
		return
	}

	pos[i].AttachChain = 0

	j := i + int(chain)
	if j < 0 || j >= len(pos) {
		return
	}

	// Stop if we see new parent in the chain
	if j == newParent {
		return
	}

	reverseCursiveMinorOffset(pos, j, direction, newParent)

	// Reverse the offset direction
	if direction.IsHorizontal() {
		pos[j].YOffset = -pos[i].YOffset
	} else {
		pos[j].XOffset = -pos[i].XOffset
	}

	// Reverse the chain direction
	pos[j].AttachChain = -chain
	pos[j].AttachType = attachType
}

// Apply applies cursive positioning.
// It connects the current glyph's entry anchor to the previous glyph's exit anchor.
func (cp *CursivePos) Apply(ctx *OTApplyContext) bool {
	// Check if current glyph is in coverage
	thisIndex := cp.coverage.GetCoverage(ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID)
	if thisIndex == NotCovered {
		return false
	}

	if int(thisIndex) >= len(cp.entryExitRecords) {
		return false
	}

	thisRecord := &cp.entryExitRecords[thisIndex]

	// Current glyph must have an entry anchor
	if thisRecord.EntryAnchor == nil {
		return false
	}

	// Go to the immediately previous glyph (skip according to LookupFlag)
	// HarfBuzz: OT/Layout/GPOS/CursivePosFormat1.hh:283-300
	skippyIter := ctx.iterInput()
	skippyIter.resetFast(ctx.Buffer.Idx)
	var unsafeFrom int
	if !skippyIter.prev(&unsafeFrom, 0) {
		ctx.Buffer.unsafeToConcatFromOutbuffer(unsafeFrom, ctx.Buffer.Idx+1)
		return false
	}
	prevIdx := skippyIter.idx

	// Check if previous glyph is in coverage and has an exit anchor
	prevCovIndex := cp.coverage.GetCoverage(ctx.Buffer.Info[prevIdx].GlyphID)
	if prevCovIndex == NotCovered || int(prevCovIndex) >= len(cp.entryExitRecords) ||
		cp.entryExitRecords[prevCovIndex].ExitAnchor == nil {
		ctx.Buffer.unsafeToConcatFromOutbuffer(prevIdx, ctx.Buffer.Idx+1)
		return false
	}
	prevRecord := &cp.entryExitRecords[prevCovIndex]

	i := prevIdx
	j := ctx.Buffer.Idx

	// HarfBuzz: CursivePosFormat1.hh:119 (apply_cursive_attachment)
	ctx.Buffer.unsafeToBreak(i, j+1)

	// Get anchor coordinates
	entryX := int32(thisRecord.EntryAnchor.X)
	entryY := int32(thisRecord.EntryAnchor.Y)
	exitX := int32(prevRecord.ExitAnchor.X)
	exitY := int32(prevRecord.ExitAnchor.Y)

	// Main-direction adjustment (affects advance widths)
	switch ctx.Buffer.Direction {
	case DirectionLTR:
		// In LTR, previous glyph's advance is set to exit anchor X
		ctx.Buffer.Pos[i].XAdvance = int16(exitX) + ctx.Buffer.Pos[i].XOffset

		// Current glyph's advance and offset are adjusted by entry anchor X
		d := int16(entryX) + ctx.Buffer.Pos[j].XOffset
		ctx.Buffer.Pos[j].XAdvance -= d
		ctx.Buffer.Pos[j].XOffset -= d

	case DirectionRTL:
		// In RTL, previous glyph's advance and offset are adjusted by exit anchor X
		d := int16(exitX) + ctx.Buffer.Pos[i].XOffset
		ctx.Buffer.Pos[i].XAdvance -= d
		ctx.Buffer.Pos[i].XOffset -= d

		// Current glyph's advance is set to entry anchor X
		ctx.Buffer.Pos[j].XAdvance = int16(entryX) + ctx.Buffer.Pos[j].XOffset

	case DirectionTTB:
		// In TTB, previous glyph's advance is set to exit anchor Y
		ctx.Buffer.Pos[i].YAdvance = int16(exitY) + ctx.Buffer.Pos[i].YOffset

		// Current glyph's advance and offset are adjusted by entry anchor Y
		d := int16(entryY) + ctx.Buffer.Pos[j].YOffset
		ctx.Buffer.Pos[j].YAdvance -= d
		ctx.Buffer.Pos[j].YOffset -= d

	case DirectionBTT:
		// In BTT, previous glyph's advance and offset are adjusted by exit anchor Y
		d := int16(exitY) + ctx.Buffer.Pos[i].YOffset
		ctx.Buffer.Pos[i].YAdvance -= d
		ctx.Buffer.Pos[i].YOffset -= d

		// Current glyph's advance is set to entry anchor Y
		ctx.Buffer.Pos[j].YAdvance = int16(entryY)
	}

	// Cross-direction adjustment
	// We attach child to parent (child moves, parent stays on baseline)
	// RightToLeft flag determines which glyph is the child
	child := i
	parent := j
	xOffset := int16(entryX - exitX)
	yOffset := int16(entryY - exitY)

	if ctx.LookupFlag&LookupFlagRightToLeft == 0 {
		// Not RTL: swap child and parent
		child, parent = parent, child
		xOffset = -xOffset
		yOffset = -yOffset
	}

	// If child was already connected to someone else (i.e., it has a prior
	// attachment chain), reverse that chain so the whole tree attaches to
	// the new parent. HarfBuzz: reverse_cursive_minor_offset()
	reverseCursiveMinorOffset(ctx.Buffer.Pos, child, ctx.Buffer.Direction, parent)

	// Set up the attachment chain
	ctx.Buffer.Pos[child].AttachChain = int16(parent - child)
	ctx.Buffer.Pos[child].AttachType = AttachTypeCursive

	// Apply cross-direction offset
	if ctx.Buffer.Direction.IsHorizontal() {
		ctx.Buffer.Pos[child].YOffset = yOffset
	} else {
		ctx.Buffer.Pos[child].XOffset = xOffset
	}

	// If parent was attached to child, break that attachment
	if ctx.Buffer.Pos[parent].AttachChain == -ctx.Buffer.Pos[child].AttachChain {
		ctx.Buffer.Pos[parent].AttachChain = 0
		if ctx.Buffer.Direction.IsHorizontal() {
			ctx.Buffer.Pos[parent].YOffset = 0
		} else {
			ctx.Buffer.Pos[parent].XOffset = 0
		}
	}

	ctx.Buffer.Idx++
	return true
}

// Coverage returns the coverage table for this subtable.
func (cp *CursivePos) Coverage() *Coverage {
	return cp.coverage
}

// EntryExitRecords returns the entry/exit anchor records.
func (cp *CursivePos) EntryExitRecords() []EntryExitRecord {
	return cp.entryExitRecords
}

// --- ClassDef ---

// ClassDef maps glyph IDs to class values.
type ClassDef struct {
	data        []byte
	classValues []uint16

	// Format 2: class ranges
	classRanges []classRange
	offset      int

	format uint16

	// Format 1: range starting at startGlyph
	startGlyph GlyphID
}

type classRange struct {
	startGlyph GlyphID
	endGlyph   GlyphID
	class      uint16
}

// ParseClassDef parses a ClassDef table.
func ParseClassDef(data []byte, offset int) (*ClassDef, error) {
	if offset+4 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])

	cd := &ClassDef{
		format: format,
		data:   data,
		offset: offset,
	}

	switch format {
	case 1:
		startGlyph := binary.BigEndian.Uint16(data[offset+2:])
		glyphCount := int(binary.BigEndian.Uint16(data[offset+4:]))
		if offset+6+glyphCount*2 > len(data) {
			return nil, ErrInvalidOffset
		}

		cd.startGlyph = GlyphID(startGlyph)
		cd.classValues = make([]uint16, glyphCount)
		for i := 0; i < glyphCount; i++ {
			cd.classValues[i] = binary.BigEndian.Uint16(data[offset+6+i*2:])
		}
		return cd, nil

	case 2:
		rangeCount := int(binary.BigEndian.Uint16(data[offset+2:]))
		if offset+4+rangeCount*6 > len(data) {
			return nil, ErrInvalidOffset
		}

		cd.classRanges = make([]classRange, rangeCount)
		for i := 0; i < rangeCount; i++ {
			off := offset + 4 + i*6
			cd.classRanges[i] = classRange{
				startGlyph: GlyphID(binary.BigEndian.Uint16(data[off:])),
				endGlyph:   GlyphID(binary.BigEndian.Uint16(data[off+2:])),
				class:      binary.BigEndian.Uint16(data[off+4:]),
			}
		}
		return cd, nil

	default:
		return nil, ErrInvalidFormat
	}
}

// GetClass returns the class for a glyph ID.
// Returns 0 (default class) if glyph not found.
func (cd *ClassDef) GetClass(glyph GlyphID) int {
	switch cd.format {
	case 1:
		idx := int(glyph) - int(cd.startGlyph)
		if idx >= 0 && idx < len(cd.classValues) {
			return int(cd.classValues[idx])
		}
		return 0

	case 2:
		// Binary search
		idx := sort.Search(len(cd.classRanges), func(i int) bool {
			return cd.classRanges[i].endGlyph >= glyph
		})
		if idx < len(cd.classRanges) {
			r := &cd.classRanges[idx]
			if glyph >= r.startGlyph && glyph <= r.endGlyph {
				return int(r.class)
			}
		}
		return 0

	default:
		return 0
	}
}

// Mapping returns a map from glyph ID to class for all glyphs in this ClassDef.
func (cd *ClassDef) Mapping() map[GlyphID]uint16 {
	result := make(map[GlyphID]uint16)

	switch cd.format {
	case 1:
		for i, class := range cd.classValues {
			if class != 0 { // Skip class 0 (default)
				glyph := GlyphID(int(cd.startGlyph) + i)
				result[glyph] = class
			}
		}
	case 2:
		for _, r := range cd.classRanges {
			for g := r.startGlyph; g <= r.endGlyph; g++ {
				if r.class != 0 { // Skip class 0 (default)
					result[g] = r.class
				}
			}
		}
	}

	return result
}

// --- Direction ---

// Direction represents text direction.
// HarfBuzz: hb_direction_t in hb-common.h:238-242
// Values use bit-encoding for fast checks:
//   - Bit 2 (0x04): always set for valid directions
//   - Bit 1 (0x02): vertical (0=horizontal, 1=vertical)
//   - Bit 0 (0x01): backward (0=forward, 1=backward)
type Direction int

const (
	DirectionInvalid Direction = 0 // HB_DIRECTION_INVALID
	DirectionLTR     Direction = 4 // HB_DIRECTION_LTR (horizontal, forward)
	DirectionRTL     Direction = 5 // HB_DIRECTION_RTL (horizontal, backward)
	DirectionTTB     Direction = 6 // HB_DIRECTION_TTB (vertical, forward)
	DirectionBTT     Direction = 7 // HB_DIRECTION_BTT (vertical, backward)
)

// IsValid returns true if the direction is valid (LTR, RTL, TTB, or BTT).
// HarfBuzz: HB_DIRECTION_IS_VALID(dir) = ((dir & ~3U) == 4)
func (d Direction) IsValid() bool {
	return (int(d) & ^3) == 4
}

// IsHorizontal returns true if the direction is horizontal (LTR or RTL).
// HarfBuzz: HB_DIRECTION_IS_HORIZONTAL(dir) = ((dir & ~1U) == 4)
func (d Direction) IsHorizontal() bool {
	return (int(d) & ^1) == 4
}

// IsVertical returns true if the direction is vertical (TTB or BTT).
// HarfBuzz: HB_DIRECTION_IS_VERTICAL(dir) = ((dir & ~1U) == 6)
func (d Direction) IsVertical() bool {
	return (int(d) & ^1) == 6
}

// IsForward returns true if the direction is forward (LTR or TTB).
// HarfBuzz: HB_DIRECTION_IS_FORWARD(dir) = ((dir & ~2U) == 4)
func (d Direction) IsForward() bool {
	return (int(d) & ^2) == 4
}

// IsBackward returns true if the direction is backward (RTL or BTT).
// HarfBuzz: HB_DIRECTION_IS_BACKWARD(dir) = ((dir & ~2U) == 5)
func (d Direction) IsBackward() bool {
	return (int(d) & ^2) == 5
}

// Reverse returns the opposite direction (LTR↔RTL, TTB↔BTT).
// HarfBuzz: HB_DIRECTION_REVERSE(dir) = (dir ^ 1)
func (d Direction) Reverse() Direction {
	return Direction(int(d) ^ 1)
}

// shouldSkipGlyph is the core logic for determining if a glyph should be skipped.
func shouldSkipGlyph(glyph GlyphID, lookupFlag uint16, gdef *GDEF, markFilteringSet int) bool {
	// If no GDEF, we can only skip based on IgnoreMarks with no filtering
	if gdef == nil {
		return false
	}

	glyphClass := gdef.GetGlyphClass(glyph)

	// Check IgnoreBaseGlyphs
	if lookupFlag&LookupFlagIgnoreBaseGlyphs != 0 && glyphClass == GlyphClassBase {
		return true
	}

	// Check IgnoreLigatures
	if lookupFlag&LookupFlagIgnoreLigatures != 0 && glyphClass == GlyphClassLigature {
		return true
	}

	// Check IgnoreMarks
	if lookupFlag&LookupFlagIgnoreMarks != 0 && glyphClass == GlyphClassMark {
		return true
	}

	// Check mark attachment type filtering (bits 8-15)
	if glyphClass == GlyphClassMark {
		markAttachType := (lookupFlag & LookupFlagMarkAttachTypeMask) >> 8
		if markAttachType != 0 {
			// Only process marks with matching attachment class
			markClass := gdef.GetMarkAttachClass(glyph)
			if markClass != int(markAttachType) {
				return true
			}
		}
	}

	// Check mark filtering set
	if lookupFlag&LookupFlagUseMarkFilteringSet != 0 && glyphClass == GlyphClassMark {
		if markFilteringSet >= 0 && !gdef.IsInMarkGlyphSet(glyph, markFilteringSet) {
			return true
		}
	}

	return false
}

// --- Apply lookup ---

// ApplyLookupToBuffer applies a single lookup directly to a Buffer.
// HarfBuzz equivalent: apply() in hb-ot-layout-gsubgpos.hh
// Uses MaskGlobal so lookup applies to all glyphs (which have MaskGlobal by default).
func (g *GPOS) ApplyLookupToBuffer(lookupIndex int, buf *Buffer, gdef *GDEF, font *Font) {
	g.ApplyLookupToBufferWithMask(lookupIndex, buf, gdef, MaskGlobal, font)
}

// ApplyLookupToBufferWithMask applies a single lookup directly to a Buffer with mask-based filtering.
// HarfBuzz equivalent: apply() in hb-ot-layout-gsubgpos.hh with mask check in may_match()
//
// The featureMask parameter specifies which glyphs this lookup should apply to.
// A glyph is skipped if (glyph.Mask & featureMask) == 0.
// Use MaskGlobal to apply to all glyphs (which have MaskGlobal set by default).
func (g *GPOS) ApplyLookupToBufferWithMask(lookupIndex int, buf *Buffer, gdef *GDEF, featureMask uint32, font *Font) {
	lookup := g.GetLookup(lookupIndex)
	if lookup == nil {
		return
	}

	// Determine mark filtering set index
	markFilteringSet := -1
	if lookup.Flag&LookupFlagUseMarkFilteringSet != 0 {
		markFilteringSet = int(lookup.MarkFilter)
	}

	ctx := &OTApplyContext{
		Buffer:           buf,
		LookupFlag:       lookup.Flag,
		GDEF:             gdef,
		HasGlyphClasses:  gdef != nil && gdef.HasGlyphClasses(),
		MarkFilteringSet: markFilteringSet,
		FeatureMask:      featureMask,
		Font:             font,
	}

	buf.Idx = 0
	for buf.Idx < len(buf.Info) {
		// Skip glyphs that should be ignored based on LookupFlag, GDEF, and FeatureMask
		if ctx.ShouldSkipGlyph(buf.Idx) {
			buf.Idx++
			continue
		}

		applied := false
		for _, subtable := range lookup.subtables {
			if subtable.Apply(ctx) {
				applied = true
				break
			}
		}
		if !applied {
			buf.Idx++
		}
	}
}

// ApplyLookup applies a single lookup to the glyph/position arrays.
// DEPRECATED: Use ApplyLookupToBuffer for new code.
// This version does not use GDEF for glyph filtering.
func (g *GPOS) ApplyLookup(lookupIndex int, glyphs []GlyphID, positions []GlyphPos) {
	g.ApplyLookupWithGDEF(lookupIndex, glyphs, positions, DirectionLTR, nil)
}

// ApplyLookupWithDirection applies a single lookup with the specified direction.
// DEPRECATED: Use ApplyLookupToBuffer for new code.
// This version does not use GDEF for glyph filtering.
func (g *GPOS) ApplyLookupWithDirection(lookupIndex int, glyphs []GlyphID, positions []GlyphPos, direction Direction) {
	g.ApplyLookupWithGDEF(lookupIndex, glyphs, positions, direction, nil)
}

// ApplyLookupWithGDEF applies a single lookup with GDEF-based glyph filtering.
// DEPRECATED: Use ApplyLookupToBuffer for new code.
func (g *GPOS) ApplyLookupWithGDEF(lookupIndex int, glyphs []GlyphID, positions []GlyphPos, direction Direction, gdef *GDEF) {
	// Create a temporary buffer for the operation
	buf := &Buffer{
		Info:      make([]GlyphInfo, len(glyphs)),
		Pos:       positions,
		Direction: direction,
	}
	for i, gid := range glyphs {
		buf.Info[i] = GlyphInfo{
			GlyphID: gid,
			Cluster: i,
			Mask:    MaskGlobal, // HarfBuzz: glyphs have global_mask
		}
	}

	g.ApplyLookupToBuffer(lookupIndex, buf, gdef, nil)
}

// ApplyKerning is a convenience method to apply pair positioning (kerning).
// DEPRECATED: Use ApplyLookupToBuffer for new code.
// This version does not use GDEF for glyph filtering.
func (g *GPOS) ApplyKerning(glyphs []GlyphID) []GlyphPos {
	return g.ApplyKerningWithGDEF(glyphs, nil)
}

// ApplyKerningWithGDEF applies pair positioning with GDEF-based glyph filtering.
// DEPRECATED: Use ApplyLookupToBuffer for new code.
func (g *GPOS) ApplyKerningWithGDEF(glyphs []GlyphID, gdef *GDEF) []GlyphPos {
	positions := make([]GlyphPos, len(glyphs))

	// Find and apply all PairPos lookups
	for i := 0; i < g.NumLookups(); i++ {
		lookup := g.GetLookup(i)
		if lookup != nil && lookup.Type == GPOSTypePair {
			g.ApplyLookupWithGDEF(i, glyphs, positions, DirectionLTR, gdef)
		}
	}

	return positions
}

// ParseFeatureList parses a FeatureList from a GPOS table.
// The result is cached since font data is immutable.
func (g *GPOS) ParseFeatureList() (*FeatureList, error) {
	if g.cachedFeatureList != nil {
		return g.cachedFeatureList, nil
	}

	off := int(g.featureList)
	if off+2 > len(g.data) {
		return nil, ErrInvalidOffset
	}

	count := int(binary.BigEndian.Uint16(g.data[off:]))
	if off+2+count*6 > len(g.data) {
		return nil, ErrInvalidOffset
	}

	g.cachedFeatureList = &FeatureList{
		data:   g.data,
		offset: off,
		count:  count,
	}
	return g.cachedFeatureList, nil
}

// ParseScriptList parses the ScriptList from a GPOS table.
// The result is cached since font data is immutable.
func (g *GPOS) ParseScriptList() (*ScriptList, error) {
	if g.cachedScriptList != nil {
		return g.cachedScriptList, nil
	}

	off := int(g.scriptList)
	if off+2 > len(g.data) {
		return nil, ErrInvalidOffset
	}

	count := int(binary.BigEndian.Uint16(g.data[off:]))
	if off+2+count*6 > len(g.data) {
		return nil, ErrInvalidOffset
	}

	g.cachedScriptList = &ScriptList{
		data:   g.data,
		offset: off,
		count:  count,
	}
	return g.cachedScriptList, nil
}

// Common GPOS feature tags
var (
	TagKern = MakeTag('k', 'e', 'r', 'n') // Kerning
	TagCurs = MakeTag('c', 'u', 'r', 's') // Cursive Positioning
	TagMark = MakeTag('m', 'a', 'r', 'k') // Mark Positioning
	TagMkmk = MakeTag('m', 'k', 'm', 'k') // Mark-to-Mark Positioning
	TagAbvm = MakeTag('a', 'b', 'v', 'm') // Above-base Mark Positioning
	TagBlwm = MakeTag('b', 'l', 'w', 'm') // Below-base Mark Positioning
	TagDist = MakeTag('d', 'i', 's', 't') // Distances
)

// --- Anchor ---

// Anchor represents an anchor point for mark positioning.
// It stores x,y coordinates in design units.
type Anchor struct {
	Format uint16
	X      int16 // X coordinate in design units
	Y      int16 // Y coordinate in design units
	// Format 2 adds: anchorPoint (contour point index)
	AnchorPoint uint16
	// Format 3 adds Device tables (nil for a null offset); the shaper does
	// not apply them yet.
	XDevice, YDevice *Device
}

// nullAnchor is Null(Anchor): a null anchor offset positions at (0,0).
var nullAnchor = Anchor{Format: 1}

// anchorOrNull returns a, or the null anchor when a is nil.
func anchorOrNull(a *Anchor) *Anchor {
	if a == nil {
		return &nullAnchor
	}
	return a
}

// parseAnchor parses an Anchor table from data at the given offset.
// HarfBuzz equivalent: OT/Layout/GPOS/Anchor.hh, AnchorFormat1-3.hh
func parseAnchor(data []byte, offset int) (*Anchor, error) {
	if offset+6 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])
	x := int16(binary.BigEndian.Uint16(data[offset+2:]))
	y := int16(binary.BigEndian.Uint16(data[offset+4:]))

	anchor := &Anchor{
		Format: format,
		X:      x,
		Y:      y,
	}

	switch format {
	case 2:
		if offset+8 > len(data) {
			return nil, ErrInvalidOffset
		}
		anchor.AnchorPoint = binary.BigEndian.Uint16(data[offset+6:])
	case 3:
		if offset+10 > len(data) {
			return nil, ErrInvalidOffset
		}
		if o := int(binary.BigEndian.Uint16(data[offset+6:])); o != 0 {
			anchor.XDevice = parseDevice(data, offset+o, nil)
		}
		if o := int(binary.BigEndian.Uint16(data[offset+8:])); o != 0 {
			anchor.YDevice = parseDevice(data, offset+o, nil)
		}
	}

	return anchor, nil
}

// --- MarkRecord ---

// MarkRecord associates a mark glyph with a class and anchor.
type MarkRecord struct {
	Anchor *Anchor // Anchor for this mark, nil for a null offset
	Class  uint16  // Mark class
}

// --- MarkArray ---

// MarkArray contains an array of MarkRecords.
type MarkArray struct {
	Records []MarkRecord
}

// parseMarkArray parses a MarkArray table from data at the given offset.
func parseMarkArray(data []byte, offset int) (*MarkArray, error) {
	if offset+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	count := int(binary.BigEndian.Uint16(data[offset:]))
	if offset+2+count*4 > len(data) {
		return nil, ErrInvalidOffset
	}

	ma := &MarkArray{
		Records: make([]MarkRecord, count),
	}

	for i := 0; i < count; i++ {
		recOff := offset + 2 + i*4
		class := binary.BigEndian.Uint16(data[recOff:])
		anchorOff := int(binary.BigEndian.Uint16(data[recOff+2:]))

		var anchor *Anchor
		if anchorOff != 0 {
			var err error
			anchor, err = parseAnchor(data, offset+anchorOff)
			if err != nil {
				return nil, err
			}
		}

		ma.Records[i] = MarkRecord{
			Class:  class,
			Anchor: anchor,
		}
	}

	return ma, nil
}

// --- BaseArray (AnchorMatrix) ---

// BaseArray contains anchors for base glyphs, organized as a matrix.
// Rows correspond to base glyphs (in BaseCoverage order).
// Columns correspond to mark classes (0 to classCount-1).
type BaseArray struct {
	Anchors    [][]*Anchor // [row][class] -> Anchor (may be nil)
	Rows       int
	ClassCount int
}

// parseBaseArray parses a BaseArray (AnchorMatrix) from data.
func parseBaseArray(data []byte, offset int, classCount int) (*BaseArray, error) {
	if offset+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	rows := int(binary.BigEndian.Uint16(data[offset:]))
	totalAnchors := rows * classCount

	if offset+2+totalAnchors*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	ba := &BaseArray{
		Rows:       rows,
		ClassCount: classCount,
		Anchors:    make([][]*Anchor, rows),
	}

	for row := 0; row < rows; row++ {
		ba.Anchors[row] = make([]*Anchor, classCount)
		for col := 0; col < classCount; col++ {
			idx := row*classCount + col
			anchorOff := int(binary.BigEndian.Uint16(data[offset+2+idx*2:]))

			if anchorOff == 0 {
				// NULL offset - no anchor for this combination
				continue
			}

			anchor, err := parseAnchor(data, offset+anchorOff)
			if err != nil {
				// Skip invalid anchors
				continue
			}
			ba.Anchors[row][col] = anchor
		}
	}

	return ba, nil
}

// GetAnchor returns the anchor for a given base glyph index and mark class.
func (ba *BaseArray) GetAnchor(baseIndex, markClass int) *Anchor {
	if baseIndex < 0 || baseIndex >= ba.Rows {
		return nil
	}
	if markClass < 0 || markClass >= ba.ClassCount {
		return nil
	}
	return ba.Anchors[baseIndex][markClass]
}

// --- MarkBasePos ---

// MarkBasePos represents a Mark-to-Base Attachment subtable (GPOS Type 4).
// It positions mark glyphs relative to base glyphs using anchor points.
type MarkBasePos struct {
	markCoverage *Coverage
	baseCoverage *Coverage
	markArray    *MarkArray
	baseArray    *BaseArray
	format       uint16
	classCount   uint16
}

func parseMarkBasePos(data []byte, offset int) (*MarkBasePos, error) {
	if offset+12 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])
	if format != 1 {
		return nil, ErrInvalidFormat
	}

	markCoverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	baseCoverageOff := int(binary.BigEndian.Uint16(data[offset+4:]))
	classCount := binary.BigEndian.Uint16(data[offset+6:])
	markArrayOff := int(binary.BigEndian.Uint16(data[offset+8:]))
	baseArrayOff := int(binary.BigEndian.Uint16(data[offset+10:]))

	markCoverage, err := ParseCoverage(data, offset+markCoverageOff)
	if err != nil {
		return nil, err
	}

	baseCoverage, err := ParseCoverage(data, offset+baseCoverageOff)
	if err != nil {
		return nil, err
	}

	markArray, err := parseMarkArray(data, offset+markArrayOff)
	if err != nil {
		return nil, err
	}

	baseArray, err := parseBaseArray(data, offset+baseArrayOff, int(classCount))
	if err != nil {
		return nil, err
	}

	return &MarkBasePos{
		format:       format,
		markCoverage: markCoverage,
		baseCoverage: baseCoverage,
		classCount:   classCount,
		markArray:    markArray,
		baseArray:    baseArray,
	}, nil
}

// Apply applies the mark-to-base positioning.
// It finds the preceding base glyph and positions the current mark relative to it.
// acceptMarkBase checks if a glyph is acceptable as a base for mark attachment.
// HarfBuzz equivalent: MarkBasePosFormat1_2::accept() in OT/Layout/GPOS/MarkBasePosFormat1.hh:93-110
//
// We only want to attach to the first of a MultipleSubst sequence.
// https://github.com/harfbuzz/harfbuzz/issues/740
// Reject others... but stop if we find a mark in the MultipleSubst sequence:
// https://github.com/harfbuzz/harfbuzz/issues/1020
func acceptMarkBase(buf *Buffer, idx int) bool {
	info := &buf.Info[idx]

	// Not multiplied → accept
	if !info.IsMultiplied() {
		return true
	}

	// Multiplied but lig_comp == 0 → accept (first of sequence)
	if info.GetLigComp() == 0 {
		return true
	}

	// Check for sequence break conditions
	if idx == 0 {
		return true
	}

	prevInfo := &buf.Info[idx-1]

	// Previous is a mark → accept (sequence interrupted)
	if prevInfo.IsMark() {
		return true
	}

	// Previous is not multiplied → accept (sequence interrupted)
	if !prevInfo.IsMultiplied() {
		return true
	}

	// Different lig_id → accept (different sequence)
	if info.GetLigID() != prevInfo.GetLigID() {
		return true
	}

	// Not consecutive lig_comp → accept (sequence interrupted)
	if info.GetLigComp() != prevInfo.GetLigComp()+1 {
		return true
	}

	// All checks failed - this is a non-first glyph in an uninterrupted MultipleSubst sequence
	return false
}

// findMarkBase searches backwards for the glyph a mark attaches to,
// using the last_base cache of the context. It reports false, after
// marking the range unsafe to concat, when there is none.
// HarfBuzz equivalent: OT/Layout/GPOS/MarkBasePosFormat1.hh:118-158 and
// OT/Layout/GPOS/MarkLigPosFormat1.hh:94-133 (apply, the search part)
func (ctx *OTApplyContext) findMarkBase(baseCoverage *Coverage) (int, bool) {
	buf := ctx.Buffer
	skippyIter := ctx.iterInput()
	skippyIter.setLookupProps(LookupFlagIgnoreMarks)

	if ctx.LastBaseUntil > buf.Idx {
		ctx.LastBaseUntil = 0
		ctx.LastBase = -1
	}
	for j := buf.Idx; j > ctx.LastBaseUntil; j-- {
		match := skippyIter.match(&buf.Info[j-1], 0)
		if match == skipMatchMatch {
			// https://github.com/harfbuzz/harfbuzz/issues/4124
			if !acceptMarkBase(buf, j-1) &&
				baseCoverage.GetCoverage(buf.Info[j-1].GlyphID) == NotCovered {
				match = skipMatchSkip
			}
		}
		if match != skipMatchSkip {
			if match == skipMatchMatch {
				ctx.LastBase = j - 1
			} else {
				ctx.LastBase = -1
			}
			break
		}
	}
	ctx.LastBaseUntil = buf.Idx
	if ctx.LastBase == -1 {
		buf.unsafeToConcatFromOutbuffer(0, buf.Idx+1)
		return 0, false
	}
	return ctx.LastBase, true
}

// HarfBuzz equivalent: MarkBasePosFormat1_2::apply in OT/Layout/GPOS/MarkBasePosFormat1.hh
func (m *MarkBasePos) Apply(ctx *OTApplyContext) bool {
	glyph := ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID

	// Check if current glyph is a mark
	markIndex := m.markCoverage.GetCoverage(glyph)

	if markIndex == NotCovered {
		return false
	}

	if int(markIndex) >= len(m.markArray.Records) {
		return false
	}

	// Search backwards for a non-mark glyph.
	baseIdx, ok := ctx.findMarkBase(m.baseCoverage)
	if !ok {
		return false
	}

	baseGlyph := ctx.Buffer.Info[baseIdx].GlyphID
	baseIndex := m.baseCoverage.GetCoverage(baseGlyph)
	if baseIndex == NotCovered {
		ctx.Buffer.unsafeToConcatFromOutbuffer(baseIdx, ctx.Buffer.Idx+1)
		return false
	}

	// Get the mark record
	markRecord := m.markArray.Records[markIndex]
	markAnchor := anchorOrNull(markRecord.Anchor)
	markClass := int(markRecord.Class)

	// Get the base anchor for this mark class
	baseAnchor := m.baseArray.GetAnchor(int(baseIndex), markClass)
	if baseAnchor == nil {
		return false
	}

	// HarfBuzz: OT/Layout/GPOS/MarkArray.hh:49 (apply_mark_attachment)
	ctx.Buffer.unsafeToBreak(baseIdx, ctx.Buffer.Idx+1)

	// Calculate position offset: mark should be placed at baseAnchor - markAnchor
	// HarfBuzz: Scales anchor coordinates with em_fscale_x/y then rounds
	// For now, we assume scale = upem (1:1) and just round the coordinates
	// TODO: Implement proper scaling when Font has scale information

	xOffset := int16(roundAnchor(float64(baseAnchor.X) - float64(markAnchor.X)))
	yOffset := int16(roundAnchor(float64(baseAnchor.Y) - float64(markAnchor.Y)))

	// Apply the positioning - use = not += to match HarfBuzz behavior
	// When multiple lookups position the same mark, later lookups override earlier ones
	ctx.Buffer.Pos[ctx.Buffer.Idx].XOffset = xOffset
	ctx.Buffer.Pos[ctx.Buffer.Idx].YOffset = yOffset

	// Store attachment info
	ctx.Buffer.Pos[ctx.Buffer.Idx].AttachType = AttachTypeMark
	ctx.Buffer.Pos[ctx.Buffer.Idx].AttachChain = int16(baseIdx - ctx.Buffer.Idx)

	ctx.Buffer.Idx++
	return true
}

// MarkCoverage returns the mark coverage table.
func (m *MarkBasePos) MarkCoverage() *Coverage {
	return m.markCoverage
}

// BaseCoverage returns the base coverage table.
func (m *MarkBasePos) BaseCoverage() *Coverage {
	return m.baseCoverage
}

// ClassCount returns the number of mark classes.
func (m *MarkBasePos) ClassCount() uint16 {
	return m.classCount
}

// MarkArray returns the mark array.
func (m *MarkBasePos) MarkArray() *MarkArray {
	return m.markArray
}

// BaseArray returns the base array.
func (m *MarkBasePos) BaseArray() *BaseArray {
	return m.baseArray
}

// AttachType constants for glyph attachment
const (
	AttachTypeNone    = 0
	AttachTypeMark    = 1
	AttachTypeCursive = 2
)

// PropagateAttachmentOffsets propagates positioning offsets along the attachment chain.
// This must be called after all GPOS lookups have been applied.
// It handles both mark attachments (marks inherit base offsets) and cursive attachments
// (cursive children inherit parent's cross-direction offset).
func PropagateAttachmentOffsets(positions []GlyphPos, direction Direction) {
	// Process order depends on direction (matches HarfBuzz behavior)
	// See https://github.com/harfbuzz/harfbuzz/issues/5514
	if direction.IsForward() {
		for i := 0; i < len(positions); i++ {
			if positions[i].AttachChain != 0 {
				propagateAttachmentOffsetsRecursive(positions, i, direction)
			}
		}
	} else {
		for i := len(positions) - 1; i >= 0; i-- {
			if positions[i].AttachChain != 0 {
				propagateAttachmentOffsetsRecursive(positions, i, direction)
			}
		}
	}
}

// propagateAttachmentOffsetsRecursive recursively propagates offsets from parent to child.
// This matches HarfBuzz's propagate_attachment_offsets in GPOS.hh
func propagateAttachmentOffsetsRecursive(positions []GlyphPos, i int, direction Direction) {
	chain := positions[i].AttachChain
	attachType := positions[i].AttachType
	if chain == 0 {
		return
	}

	// Clear the chain to mark as processed and prevent infinite loops
	positions[i].AttachChain = 0

	// Find parent index
	j := i + int(chain)
	if j < 0 || j >= len(positions) {
		return
	}

	// First, recursively process the parent
	propagateAttachmentOffsetsRecursive(positions, j, direction)

	// Cursive and mark attachments are handled differently:
	// - Cursive: only cross-direction offset is inherited
	// - Mark: both offsets are inherited, plus advance adjustments
	if attachType == AttachTypeCursive {
		// For cursive, only inherit cross-direction offset
		if direction.IsHorizontal() {
			positions[i].YOffset += positions[j].YOffset
		} else {
			positions[i].XOffset += positions[j].XOffset
		}
	} else {
		// For mark attachments, inherit both offsets
		positions[i].XOffset += positions[j].XOffset
		positions[i].YOffset += positions[j].YOffset

		// Marks also need advance adjustments based on position relative to base.
		// This compensates for cursor movement between mark and base positions.
		// Note: Mark advances are already zeroed by zero_mark_widths_by_gdef()
		// before this function is called, matching HarfBuzz behavior.
		if j < i {
			// Mark follows base (common case in OpenType)
			if direction.IsForward() {
				for k := j; k < i; k++ {
					positions[i].XOffset -= positions[k].XAdvance
					positions[i].YOffset -= positions[k].YAdvance
				}
			} else {
				for k := j + 1; k < i+1; k++ {
					positions[i].XOffset += positions[k].XAdvance
					positions[i].YOffset += positions[k].YAdvance
				}
			}
		} else if j > i {
			// Mark precedes base (rare, can happen with kerx)
			// HarfBuzz: for (unsigned int k = i; k < j; k++)
			if direction.IsForward() {
				for k := i; k < j; k++ {
					positions[i].XOffset += positions[k].XAdvance
					positions[i].YOffset += positions[k].YAdvance
				}
			} else {
				for k := i + 1; k < j+1; k++ {
					positions[i].XOffset -= positions[k].XAdvance
					positions[i].YOffset -= positions[k].YAdvance
				}
			}
		}
	}
}

// --- MarkLigPos ---

// LigatureAttach contains anchors for one ligature glyph.
// It's organized as a matrix where:
// - Rows correspond to ligature components (in writing order)
// - Columns correspond to mark classes
type LigatureAttach struct {
	Anchors        [][]*Anchor // [component][class] -> Anchor (may be nil)
	ComponentCount int         // Number of ligature components
	ClassCount     int         // Number of mark classes
}

// parseLigatureAttach parses a LigatureAttach table (same structure as AnchorMatrix).
func parseLigatureAttach(data []byte, offset int, classCount int) (*LigatureAttach, error) {
	if offset+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	componentCount := int(binary.BigEndian.Uint16(data[offset:]))
	totalAnchors := componentCount * classCount

	if offset+2+totalAnchors*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	la := &LigatureAttach{
		ComponentCount: componentCount,
		ClassCount:     classCount,
		Anchors:        make([][]*Anchor, componentCount),
	}

	for comp := 0; comp < componentCount; comp++ {
		la.Anchors[comp] = make([]*Anchor, classCount)
		for class := 0; class < classCount; class++ {
			idx := comp*classCount + class
			anchorOff := int(binary.BigEndian.Uint16(data[offset+2+idx*2:]))

			if anchorOff == 0 {
				continue
			}

			anchor, err := parseAnchor(data, offset+anchorOff)
			if err != nil {
				continue
			}
			la.Anchors[comp][class] = anchor
		}
	}

	return la, nil
}

// GetAnchor returns the anchor for a given component index and mark class.
func (la *LigatureAttach) GetAnchor(componentIndex, markClass int) *Anchor {
	if componentIndex < 0 || componentIndex >= la.ComponentCount {
		return nil
	}
	if markClass < 0 || markClass >= la.ClassCount {
		return nil
	}
	return la.Anchors[componentIndex][markClass]
}

// LigatureArray contains LigatureAttach tables for multiple ligatures.
type LigatureArray struct {
	Attachments []*LigatureAttach
}

// parseLigatureArray parses a LigatureArray table.
func parseLigatureArray(data []byte, offset int, classCount int) (*LigatureArray, error) {
	if offset+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	ligCount := int(binary.BigEndian.Uint16(data[offset:]))
	if offset+2+ligCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	la := &LigatureArray{
		Attachments: make([]*LigatureAttach, ligCount),
	}

	for i := 0; i < ligCount; i++ {
		attachOff := int(binary.BigEndian.Uint16(data[offset+2+i*2:]))
		if attachOff == 0 {
			continue
		}

		attach, err := parseLigatureAttach(data, offset+attachOff, classCount)
		if err != nil {
			continue
		}
		la.Attachments[i] = attach
	}

	return la, nil
}

// MarkLigPos represents a Mark-to-Ligature Attachment subtable (GPOS Type 5).
// It positions mark glyphs relative to ligature glyphs.
// Each ligature can have multiple components, and each component has its own anchor points.
type MarkLigPos struct {
	markCoverage     *Coverage
	ligatureCoverage *Coverage
	markArray        *MarkArray
	ligatureArray    *LigatureArray
	format           uint16
	classCount       uint16
}

func parseMarkLigPos(data []byte, offset int) (*MarkLigPos, error) {
	if offset+12 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])
	if format != 1 {
		return nil, ErrInvalidFormat
	}

	markCoverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	ligatureCoverageOff := int(binary.BigEndian.Uint16(data[offset+4:]))
	classCount := binary.BigEndian.Uint16(data[offset+6:])
	markArrayOff := int(binary.BigEndian.Uint16(data[offset+8:]))
	ligatureArrayOff := int(binary.BigEndian.Uint16(data[offset+10:]))

	markCoverage, err := ParseCoverage(data, offset+markCoverageOff)
	if err != nil {
		return nil, err
	}

	ligatureCoverage, err := ParseCoverage(data, offset+ligatureCoverageOff)
	if err != nil {
		return nil, err
	}

	markArray, err := parseMarkArray(data, offset+markArrayOff)
	if err != nil {
		return nil, err
	}

	ligatureArray, err := parseLigatureArray(data, offset+ligatureArrayOff, int(classCount))
	if err != nil {
		return nil, err
	}

	return &MarkLigPos{
		format:           format,
		markCoverage:     markCoverage,
		ligatureCoverage: ligatureCoverage,
		classCount:       classCount,
		markArray:        markArray,
		ligatureArray:    ligatureArray,
	}, nil
}

// Apply applies the mark-to-ligature positioning.
// HarfBuzz equivalent: MarkLigPosFormat1_2::apply() in OT/Layout/GPOS/MarkLigPosFormat1.hh:95-166
//
// This searches backwards for a non-mark glyph (the ligature base), determines
// which ligature component the mark belongs to using lig_id/lig_comp, then
// positions the mark at the appropriate component anchor.
func (m *MarkLigPos) Apply(ctx *OTApplyContext) bool {
	glyph := ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID

	// HarfBuzz: markCoverage.get_coverage(buffer->cur().codepoint)
	markIndex := m.markCoverage.GetCoverage(glyph)
	if markIndex == NotCovered {
		return false
	}
	if int(markIndex) >= len(m.markArray.Records) {
		return false
	}

	// Now we search backwards for a non-mark glyph.
	idx, ok := ctx.findMarkBase(m.ligatureCoverage)
	if !ok {
		return false
	}

	// HarfBuzz: "Checking that matched glyph is actually a ligature by GDEF is too strong; disabled"

	// Check ligature coverage
	ligIndex := m.ligatureCoverage.GetCoverage(ctx.Buffer.Info[idx].GlyphID)
	if ligIndex == NotCovered {
		ctx.Buffer.unsafeToConcatFromOutbuffer(idx, ctx.Buffer.Idx+1)
		return false
	}

	if int(ligIndex) >= len(m.ligatureArray.Attachments) {
		return false
	}

	ligAttach := m.ligatureArray.Attachments[ligIndex]
	if ligAttach == nil || ligAttach.ComponentCount == 0 {
		ctx.Buffer.unsafeToConcatFromOutbuffer(idx, ctx.Buffer.Idx+1)
		return false
	}

	// Find component to attach to.
	// HarfBuzz: lines 152-163
	// "We must now check whether the ligature ID of the current mark glyph
	//  is identical to the ligature ID of the found ligature. If yes, we
	//  can directly use the component index. If not, we attach the mark
	//  glyph to the last component of the ligature."
	compCount := ligAttach.ComponentCount
	ligID := ctx.Buffer.Info[idx].GetLigID()
	markID := ctx.Buffer.Info[ctx.Buffer.Idx].GetLigID()
	markComp := ctx.Buffer.Info[ctx.Buffer.Idx].GetLigComp()

	var compIndex int
	if ligID != 0 && ligID == markID && markComp > 0 {
		// Mark belongs to this ligature - use its component
		// HarfBuzz: comp_index = hb_min(comp_count, mark_comp) - 1
		compIndex = int(min(int(compCount), int(markComp))) - 1
	} else {
		// Mark doesn't belong to this ligature - attach to last component
		// HarfBuzz: comp_index = comp_count - 1
		compIndex = compCount - 1
	}

	// Get the mark record
	markRecord := m.markArray.Records[markIndex]
	markAnchor := anchorOrNull(markRecord.Anchor)
	markClass := int(markRecord.Class)

	// Get the ligature anchor for this component and mark class
	ligAnchor := ligAttach.GetAnchor(compIndex, markClass)
	if ligAnchor == nil {
		return false
	}

	// HarfBuzz: OT/Layout/GPOS/MarkArray.hh:49 (apply_mark_attachment)
	ctx.Buffer.unsafeToBreak(idx, ctx.Buffer.Idx+1)

	// Calculate position offset: mark placed at ligAnchor - markAnchor
	// HarfBuzz: markArray.apply() computes baseAnchor - markAnchor
	xOffset := int16(roundAnchor(float64(ligAnchor.X) - float64(markAnchor.X)))
	yOffset := int16(roundAnchor(float64(ligAnchor.Y) - float64(markAnchor.Y)))
	// Apply the positioning - use = not += to match HarfBuzz behavior
	ctx.Buffer.Pos[ctx.Buffer.Idx].XOffset = xOffset
	ctx.Buffer.Pos[ctx.Buffer.Idx].YOffset = yOffset

	// Store attachment info
	ctx.Buffer.Pos[ctx.Buffer.Idx].AttachType = AttachTypeMark
	ctx.Buffer.Pos[ctx.Buffer.Idx].AttachChain = int16(idx - ctx.Buffer.Idx)

	ctx.Buffer.Idx++
	return true
}

// MarkCoverage returns the mark coverage table.
func (m *MarkLigPos) MarkCoverage() *Coverage {
	return m.markCoverage
}

// LigatureCoverage returns the ligature coverage table.
func (m *MarkLigPos) LigatureCoverage() *Coverage {
	return m.ligatureCoverage
}

// ClassCount returns the number of mark classes.
func (m *MarkLigPos) ClassCount() uint16 {
	return m.classCount
}

// MarkArray returns the mark array.
func (m *MarkLigPos) MarkArray() *MarkArray {
	return m.markArray
}

// LigatureArray returns the ligature array.
func (m *MarkLigPos) LigatureArray() *LigatureArray {
	return m.ligatureArray
}

// --- MarkMarkPos ---

// MarkMarkPos represents a Mark-to-Mark Attachment subtable (GPOS Type 6).
// It positions mark glyphs (mark1) relative to preceding mark glyphs (mark2).
// This is used for stacking diacritics, e.g., placing an accent on top of another accent.
type MarkMarkPos struct {
	mark1Coverage *Coverage  // Coverage for the attaching mark (mark1)
	mark2Coverage *Coverage  // Coverage for the base mark (mark2)
	mark1Array    *MarkArray // Anchor information for mark1 glyphs
	mark2Array    *BaseArray // Anchor matrix for mark2 glyphs (same structure as BaseArray)
	format        uint16
	classCount    uint16
}

func parseMarkMarkPos(data []byte, offset int) (*MarkMarkPos, error) {
	if offset+12 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])
	if format != 1 {
		return nil, ErrInvalidFormat
	}

	mark1CoverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	mark2CoverageOff := int(binary.BigEndian.Uint16(data[offset+4:]))
	classCount := binary.BigEndian.Uint16(data[offset+6:])
	mark1ArrayOff := int(binary.BigEndian.Uint16(data[offset+8:]))
	mark2ArrayOff := int(binary.BigEndian.Uint16(data[offset+10:]))

	mark1Coverage, err := ParseCoverage(data, offset+mark1CoverageOff)
	if err != nil {
		return nil, err
	}

	mark2Coverage, err := ParseCoverage(data, offset+mark2CoverageOff)
	if err != nil {
		return nil, err
	}

	mark1Array, err := parseMarkArray(data, offset+mark1ArrayOff)
	if err != nil {
		return nil, err
	}

	mark2Array, err := parseBaseArray(data, offset+mark2ArrayOff, int(classCount))
	if err != nil {
		return nil, err
	}

	return &MarkMarkPos{
		format:        format,
		mark1Coverage: mark1Coverage,
		mark2Coverage: mark2Coverage,
		classCount:    classCount,
		mark1Array:    mark1Array,
		mark2Array:    mark2Array,
	}, nil
}

// Apply applies the mark-to-mark positioning.
// It finds the preceding mark glyph (mark2) and positions the current mark (mark1) relative to it.
func (m *MarkMarkPos) Apply(ctx *OTApplyContext) bool {
	glyph := ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID

	// Check if current glyph is mark1
	mark1Index := m.mark1Coverage.GetCoverage(glyph)
	if mark1Index == NotCovered {
		return false
	}

	if int(mark1Index) >= len(m.mark1Array.Records) {
		return false
	}

	// Now we search backwards for a suitable mark glyph until a non-mark
	// glyph.
	// HarfBuzz: OT/Layout/GPOS/MarkMarkPosFormat1.hh:84-101
	skippyIter := ctx.iterInput()
	skippyIter.resetFast(ctx.Buffer.Idx)
	skippyIter.setLookupProps(ctx.LookupFlag &^ (LookupFlagIgnoreBaseGlyphs | LookupFlagIgnoreLigatures | LookupFlagIgnoreMarks))
	var unsafeFrom int
	if !skippyIter.prev(&unsafeFrom, 0) {
		ctx.Buffer.unsafeToConcatFromOutbuffer(unsafeFrom, ctx.Buffer.Idx+1)
		return false
	}
	if !ctx.Buffer.Info[skippyIter.idx].IsMark() {
		ctx.Buffer.unsafeToConcatFromOutbuffer(skippyIter.idx, ctx.Buffer.Idx+1)
		return false
	}
	mark2Idx := skippyIter.idx

	// Ligature ID/component check: ensure mark1 and mark2 belong together.
	// HarfBuzz: MarkMarkPosFormat1.hh lines 121-143
	// Two marks can attach only if:
	//   - Both have ligID==0 (marks on same non-ligature base), OR
	//   - Both have same ligID and same ligComp (same ligature component), OR
	//   - One of them is itself a ligature (ligID>0 && ligComp==0)
	id1 := ctx.Buffer.Info[ctx.Buffer.Idx].GetLigID()
	id2 := ctx.Buffer.Info[mark2Idx].GetLigID()
	comp1 := ctx.Buffer.Info[ctx.Buffer.Idx].GetLigComp()
	comp2 := ctx.Buffer.Info[mark2Idx].GetLigComp()

	good := false
	if id1 == id2 {
		if id1 == 0 {
			good = true // Marks belonging to the same base
		} else if comp1 == comp2 {
			good = true // Same ligature component
		}
	} else {
		// If ligature IDs don't match, one may be a ligature itself
		if (id1 > 0 && comp1 == 0) || (id2 > 0 && comp2 == 0) {
			good = true
		}
	}
	if !good {
		// Didn't match.
		ctx.Buffer.unsafeToConcatFromOutbuffer(mark2Idx, ctx.Buffer.Idx+1)
		return false
	}

	mark2Glyph := ctx.Buffer.Info[mark2Idx].GlyphID
	mark2Index := m.mark2Coverage.GetCoverage(mark2Glyph)
	if mark2Index == NotCovered {
		ctx.Buffer.unsafeToConcatFromOutbuffer(mark2Idx, ctx.Buffer.Idx+1)
		return false
	}

	// Get the mark1 record
	mark1Record := m.mark1Array.Records[mark1Index]
	mark1Anchor := anchorOrNull(mark1Record.Anchor)
	mark1Class := int(mark1Record.Class)

	// Get the mark2 anchor for this mark1 class
	mark2Anchor := m.mark2Array.GetAnchor(int(mark2Index), mark1Class)
	if mark2Anchor == nil {
		return false
	}

	// HarfBuzz: OT/Layout/GPOS/MarkArray.hh:49 (apply_mark_attachment)
	ctx.Buffer.unsafeToBreak(mark2Idx, ctx.Buffer.Idx+1)

	// Calculate position offset: mark1 should be placed at mark2Anchor - mark1Anchor
	// HarfBuzz: Scales anchor coordinates with em_fscale_x/y then rounds
	xOffset := int16(roundAnchor(float64(mark2Anchor.X) - float64(mark1Anchor.X)))
	yOffset := int16(roundAnchor(float64(mark2Anchor.Y) - float64(mark1Anchor.Y)))

	// Apply the positioning - use = not += to match HarfBuzz behavior
	// When multiple lookups position the same mark, later lookups override earlier ones
	ctx.Buffer.Pos[ctx.Buffer.Idx].XOffset = xOffset
	ctx.Buffer.Pos[ctx.Buffer.Idx].YOffset = yOffset

	// Store attachment info
	ctx.Buffer.Pos[ctx.Buffer.Idx].AttachType = AttachTypeMark
	ctx.Buffer.Pos[ctx.Buffer.Idx].AttachChain = int16(mark2Idx - ctx.Buffer.Idx)

	ctx.Buffer.Idx++
	return true
}

// Mark1Coverage returns the coverage table for the attaching mark (mark1).
func (m *MarkMarkPos) Mark1Coverage() *Coverage {
	return m.mark1Coverage
}

// Mark2Coverage returns the coverage table for the base mark (mark2).
func (m *MarkMarkPos) Mark2Coverage() *Coverage {
	return m.mark2Coverage
}

// ClassCount returns the number of mark classes.
func (m *MarkMarkPos) ClassCount() uint16 {
	return m.classCount
}

// Mark1Array returns the mark array for mark1 glyphs.
func (m *MarkMarkPos) Mark1Array() *MarkArray {
	return m.mark1Array
}

// Mark2Array returns the anchor array for mark2 glyphs.
func (m *MarkMarkPos) Mark2Array() *BaseArray {
	return m.mark2Array
}

// --- Context Positioning (Type 7) ---

// GPOSLookupRecord represents a lookup to apply at a specific position in a context.
type GPOSLookupRecord struct {
	SequenceIndex uint16 // Index into current glyph sequence (0-based)
	LookupIndex   uint16 // Lookup to apply
}

// GPOSContextRule represents a single rule in a context positioning rule set.
type GPOSContextRule struct {
	Input         []GlyphID          // Input sequence (starting from second glyph)
	LookupRecords []GPOSLookupRecord // Lookups to apply
}

// ContextPos represents a Context Positioning subtable (GPOS Type 7).
// It matches input sequences and applies nested positioning lookups.
// HarfBuzz equivalent: ContextPos in OT/Layout/GPOS/ContextPos.hh
type ContextPos struct {

	// Format 1: Simple glyph contexts
	coverage *Coverage

	// Format 2: Class-based contexts
	classDef *ClassDef

	ruleSets [][]GPOSContextRule

	// Format 3: Coverage-based contexts
	inputCoverages []*Coverage
	lookupRecords  []GPOSLookupRecord
	format         uint16
}

func parseContextPos(data []byte, offset int) (*ContextPos, error) {
	if offset+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])

	switch format {
	case 1:
		return parseContextPosFormat1(data, offset)
	case 2:
		return parseContextPosFormat2(data, offset)
	case 3:
		return parseContextPosFormat3(data, offset)
	default:
		return nil, ErrInvalidFormat
	}
}

// parseContextPosFormat1 parses ContextPosFormat1 (simple glyph context).
func parseContextPosFormat1(data []byte, offset int) (*ContextPos, error) {
	if offset+6 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	ruleSetCount := int(binary.BigEndian.Uint16(data[offset+4:]))

	if offset+6+ruleSetCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverage, err := ParseCoverage(data, offset+coverageOff)
	if err != nil {
		return nil, err
	}

	cp := &ContextPos{
		format:   1,
		coverage: coverage,
		ruleSets: make([][]GPOSContextRule, ruleSetCount),
	}

	for i := 0; i < ruleSetCount; i++ {
		ruleSetOff := int(binary.BigEndian.Uint16(data[offset+6+i*2:]))
		if ruleSetOff == 0 {
			continue
		}

		absOff := offset + ruleSetOff
		if absOff+2 > len(data) {
			continue
		}

		ruleCount := int(binary.BigEndian.Uint16(data[absOff:]))
		if absOff+2+ruleCount*2 > len(data) {
			continue
		}

		rules := make([]GPOSContextRule, 0, ruleCount)
		for j := 0; j < ruleCount; j++ {
			ruleOff := int(binary.BigEndian.Uint16(data[absOff+2+j*2:]))
			if ruleOff == 0 {
				continue
			}

			ruleAbsOff := absOff + ruleOff
			if ruleAbsOff+4 > len(data) {
				continue
			}

			glyphCount := int(binary.BigEndian.Uint16(data[ruleAbsOff:]))
			lookupCount := int(binary.BigEndian.Uint16(data[ruleAbsOff+2:]))

			inputCount := glyphCount - 1
			if ruleAbsOff+4+inputCount*2+lookupCount*4 > len(data) {
				continue
			}

			rule := GPOSContextRule{
				Input:         make([]GlyphID, inputCount),
				LookupRecords: make([]GPOSLookupRecord, lookupCount),
			}

			for k := 0; k < inputCount; k++ {
				rule.Input[k] = GlyphID(binary.BigEndian.Uint16(data[ruleAbsOff+4+k*2:]))
			}

			lookupOff := ruleAbsOff + 4 + inputCount*2
			for k := 0; k < lookupCount; k++ {
				rule.LookupRecords[k] = GPOSLookupRecord{
					SequenceIndex: binary.BigEndian.Uint16(data[lookupOff+k*4:]),
					LookupIndex:   binary.BigEndian.Uint16(data[lookupOff+k*4+2:]),
				}
			}

			rules = append(rules, rule)
		}
		cp.ruleSets[i] = rules
	}

	return cp, nil
}

// parseContextPosFormat2 parses ContextPosFormat2 (class-based context).
func parseContextPosFormat2(data []byte, offset int) (*ContextPos, error) {
	if offset+8 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	classDefOff := int(binary.BigEndian.Uint16(data[offset+4:]))
	ruleSetCount := int(binary.BigEndian.Uint16(data[offset+6:]))

	if offset+8+ruleSetCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverage, err := ParseCoverage(data, offset+coverageOff)
	if err != nil {
		return nil, err
	}

	// A null ClassDef offset means all glyphs are class 0, like for
	// ChainContext format 2 (HarfBuzz: Null (ClassDef)).
	classDef := &ClassDef{}
	if classDefOff != 0 {
		var err error
		classDef, err = ParseClassDef(data, offset+classDefOff)
		if err != nil {
			return nil, err
		}
	}

	cp := &ContextPos{
		format:   2,
		coverage: coverage,
		classDef: classDef,
		ruleSets: make([][]GPOSContextRule, ruleSetCount),
	}

	for i := 0; i < ruleSetCount; i++ {
		ruleSetOff := int(binary.BigEndian.Uint16(data[offset+8+i*2:]))
		if ruleSetOff == 0 {
			continue
		}

		absOff := offset + ruleSetOff
		if absOff+2 > len(data) {
			continue
		}

		ruleCount := int(binary.BigEndian.Uint16(data[absOff:]))
		if absOff+2+ruleCount*2 > len(data) {
			continue
		}

		rules := make([]GPOSContextRule, 0, ruleCount)
		for j := 0; j < ruleCount; j++ {
			ruleOff := int(binary.BigEndian.Uint16(data[absOff+2+j*2:]))
			if ruleOff == 0 {
				continue
			}

			ruleAbsOff := absOff + ruleOff
			if ruleAbsOff+4 > len(data) {
				continue
			}

			glyphCount := int(binary.BigEndian.Uint16(data[ruleAbsOff:]))
			lookupCount := int(binary.BigEndian.Uint16(data[ruleAbsOff+2:]))

			inputCount := glyphCount - 1
			if ruleAbsOff+4+inputCount*2+lookupCount*4 > len(data) {
				continue
			}

			rule := GPOSContextRule{
				Input:         make([]GlyphID, inputCount),
				LookupRecords: make([]GPOSLookupRecord, lookupCount),
			}

			// For Format 2, Input contains class values, not glyph IDs
			for k := 0; k < inputCount; k++ {
				rule.Input[k] = GlyphID(binary.BigEndian.Uint16(data[ruleAbsOff+4+k*2:]))
			}

			lookupOff := ruleAbsOff + 4 + inputCount*2
			for k := 0; k < lookupCount; k++ {
				rule.LookupRecords[k] = GPOSLookupRecord{
					SequenceIndex: binary.BigEndian.Uint16(data[lookupOff+k*4:]),
					LookupIndex:   binary.BigEndian.Uint16(data[lookupOff+k*4+2:]),
				}
			}

			rules = append(rules, rule)
		}
		cp.ruleSets[i] = rules
	}

	return cp, nil
}

// parseContextPosFormat3 parses ContextPosFormat3 (coverage-based context).
func parseContextPosFormat3(data []byte, offset int) (*ContextPos, error) {
	if offset+6 > len(data) {
		return nil, ErrInvalidOffset
	}

	glyphCount := int(binary.BigEndian.Uint16(data[offset+2:]))
	lookupCount := int(binary.BigEndian.Uint16(data[offset+4:]))

	if glyphCount == 0 {
		return nil, ErrInvalidFormat
	}

	if offset+6+glyphCount*2+lookupCount*4 > len(data) {
		return nil, ErrInvalidOffset
	}

	inputCoverages := make([]*Coverage, glyphCount)
	for i := 0; i < glyphCount; i++ {
		covOff := int(binary.BigEndian.Uint16(data[offset+6+i*2:]))
		cov, err := ParseCoverage(data, offset+covOff)
		if err != nil {
			return nil, err
		}
		inputCoverages[i] = cov
	}

	lookupRecords := make([]GPOSLookupRecord, lookupCount)
	lookupOff := offset + 6 + glyphCount*2
	for i := 0; i < lookupCount; i++ {
		lookupRecords[i] = GPOSLookupRecord{
			SequenceIndex: binary.BigEndian.Uint16(data[lookupOff+i*4:]),
			LookupIndex:   binary.BigEndian.Uint16(data[lookupOff+i*4+2:]),
		}
	}

	return &ContextPos{
		format:         3,
		inputCoverages: inputCoverages,
		lookupRecords:  lookupRecords,
	}, nil
}

// Apply applies context positioning.
func (cp *ContextPos) Apply(ctx *OTApplyContext) bool {
	switch cp.format {
	case 1:
		return cp.applyFormat1(ctx)
	case 2:
		return cp.applyFormat2(ctx)
	case 3:
		return cp.applyFormat3(ctx)
	default:
		return false
	}
}

// applyFormat1 applies ContextPosFormat1 (simple glyph context).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:3852-3866 (ContextFormat1_4::apply)
func (cp *ContextPos) applyFormat1(ctx *OTApplyContext) bool {
	glyph := ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID
	coverageIndex := cp.coverage.GetCoverage(glyph)
	if coverageIndex == NotCovered {
		return false
	}

	var rules []GPOSContextRule
	if int(coverageIndex) < len(cp.ruleSets) {
		rules = cp.ruleSets[coverageIndex]
	}
	return cp.applyRuleSet(ctx, rules, matchGlyph)
}

// applyFormat2 applies ContextPosFormat2 (class-based context).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:4142-4165 (ContextFormat2_5::_apply)
func (cp *ContextPos) applyFormat2(ctx *OTApplyContext) bool {
	glyph := ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID
	if cp.coverage.GetCoverage(glyph) == NotCovered {
		return false
	}

	var rules []GPOSContextRule
	if inputClass := cp.classDef.GetClass(glyph); inputClass >= 0 && inputClass < len(cp.ruleSets) {
		rules = cp.ruleSets[inputClass]
	}
	return cp.applyRuleSet(ctx, rules, classMatchFunc(cp.classDef))
}

// applyRuleSet applies the first matching rule of a rule set.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:3354-3361 (Rule::apply)
// called from RuleSet::apply
func (cp *ContextPos) applyRuleSet(ctx *OTApplyContext, rules []GPOSContextRule, matchFunc skipMatchFunc) bool {
	return ctx.ruleSetApply(len(rules),
		func(i int) []uint16 { return rules[i].Input },
		func(i int) bool {
			return ctx.contextApplyLookup(rules[i].Input, matchFunc, func(count int) {
				ctx.applyLookupGPOS(rules[i].LookupRecords, count)
			})
		},
		matchFunc)
}

// applyFormat3 applies ContextPosFormat3 (coverage-based context).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:4374-4391 (ContextFormat3::apply)
func (cp *ContextPos) applyFormat3(ctx *OTApplyContext) bool {
	inputLen := len(cp.inputCoverages)
	if inputLen == 0 {
		return false
	}
	if cp.inputCoverages[0].GetCoverage(ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID) == NotCovered {
		return false
	}

	return ctx.contextApplyLookup(coverageIndices(1, inputLen), coverageMatchFunc(cp.inputCoverages), func(count int) {
		ctx.applyLookupGPOS(cp.lookupRecords, count)
	})
}

// applyLookupGPOS applies the lookup records of a matched GPOS context
// at the match positions and moves to the end of the match. GPOS has
// no output buffer and nested lookups do not change the buffer length.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:2885-2990 (apply_lookup)
func (ctx *OTApplyContext) applyLookupGPOS(lookupRecords []GPOSLookupRecord, count int) {
	buf := ctx.Buffer
	// Nested context lookups reuse ctx.MatchPositions.
	positions := append([]int(nil), ctx.MatchPositions[:count]...)
	end := positions[count-1] + 1

	for _, record := range lookupRecords {
		idx := int(record.SequenceIndex)
		if idx >= count {
			continue
		}
		if positions[idx] >= len(buf.Info) {
			continue
		}
		buf.Idx = positions[idx]
		ctx.Recurse(int(record.LookupIndex))
	}

	buf.Idx = end
}

// --- Chaining Context Positioning (Type 8) ---

// GPOSChainRule represents a single chaining context positioning rule.
type GPOSChainRule struct {
	Backtrack     []GlyphID          // Backtrack sequence (in reverse order)
	Input         []GlyphID          // Input sequence (starting from second glyph)
	Lookahead     []GlyphID          // Lookahead sequence
	LookupRecords []GPOSLookupRecord // Lookups to apply
}

// ChainContextPos represents a Chaining Context Positioning subtable (GPOS Type 8).
// It matches backtrack, input, and lookahead sequences, then applies nested lookups.
// HarfBuzz equivalent: ChainContextPos in OT/Layout/GPOS/ChainContextPos.hh
type ChainContextPos struct {

	// Format 1: Simple glyph contexts
	coverage *Coverage

	// Format 2: Class-based contexts
	backtrackClassDef *ClassDef
	inputClassDef     *ClassDef
	lookaheadClassDef *ClassDef
	// chainRuleSets also used for format 2 (indexed by input class)

	chainRuleSets [][]GPOSChainRule // Indexed by coverage index

	// Format 3: Coverage-based contexts
	backtrackCoverages []*Coverage
	inputCoverages     []*Coverage
	lookaheadCoverages []*Coverage
	lookupRecords      []GPOSLookupRecord
	format             uint16
}

func parseChainContextPos(data []byte, offset int) (*ChainContextPos, error) {
	if offset+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	format := binary.BigEndian.Uint16(data[offset:])

	switch format {
	case 1:
		return parseChainContextPosFormat1(data, offset)
	case 2:
		return parseChainContextPosFormat2(data, offset)
	case 3:
		return parseChainContextPosFormat3(data, offset)
	default:
		return nil, ErrInvalidFormat
	}
}

// parseChainContextPosFormat1 parses ChainContextPosFormat1 (simple glyph context).
func parseChainContextPosFormat1(data []byte, offset int) (*ChainContextPos, error) {
	if offset+6 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	chainRuleSetCount := int(binary.BigEndian.Uint16(data[offset+4:]))

	if offset+6+chainRuleSetCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverage, err := ParseCoverage(data, offset+coverageOff)
	if err != nil {
		return nil, err
	}

	ccp := &ChainContextPos{
		format:        1,
		coverage:      coverage,
		chainRuleSets: make([][]GPOSChainRule, chainRuleSetCount),
	}

	for i := 0; i < chainRuleSetCount; i++ {
		chainRuleSetOff := int(binary.BigEndian.Uint16(data[offset+6+i*2:]))
		if chainRuleSetOff == 0 {
			continue
		}

		absOff := offset + chainRuleSetOff
		if absOff+2 > len(data) {
			continue
		}

		chainRuleCount := int(binary.BigEndian.Uint16(data[absOff:]))
		if absOff+2+chainRuleCount*2 > len(data) {
			continue
		}

		rules := make([]GPOSChainRule, 0, chainRuleCount)
		for j := 0; j < chainRuleCount; j++ {
			chainRuleOff := int(binary.BigEndian.Uint16(data[absOff+2+j*2:]))
			if chainRuleOff == 0 {
				continue
			}

			rule, err := parseGPOSChainRule(data, absOff+chainRuleOff)
			if err != nil {
				continue
			}
			rules = append(rules, *rule)
		}
		ccp.chainRuleSets[i] = rules
	}

	return ccp, nil
}

func parseGPOSChainRule(data []byte, offset int) (*GPOSChainRule, error) {
	if offset+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	off := offset

	// Backtrack count and glyphs
	backtrackCount := int(binary.BigEndian.Uint16(data[off:]))
	off += 2
	if off+backtrackCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	backtrack := make([]GlyphID, backtrackCount)
	for i := 0; i < backtrackCount; i++ {
		backtrack[i] = GlyphID(binary.BigEndian.Uint16(data[off+i*2:]))
	}
	off += backtrackCount * 2

	// Input count and glyphs
	if off+2 > len(data) {
		return nil, ErrInvalidOffset
	}
	inputCount := int(binary.BigEndian.Uint16(data[off:]))
	off += 2

	inputGlyphCount := inputCount - 1 // First glyph is matched by coverage
	if off+inputGlyphCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	input := make([]GlyphID, inputGlyphCount)
	for i := 0; i < inputGlyphCount; i++ {
		input[i] = GlyphID(binary.BigEndian.Uint16(data[off+i*2:]))
	}
	off += inputGlyphCount * 2

	// Lookahead count and glyphs
	if off+2 > len(data) {
		return nil, ErrInvalidOffset
	}
	lookaheadCount := int(binary.BigEndian.Uint16(data[off:]))
	off += 2
	if off+lookaheadCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	lookahead := make([]GlyphID, lookaheadCount)
	for i := 0; i < lookaheadCount; i++ {
		lookahead[i] = GlyphID(binary.BigEndian.Uint16(data[off+i*2:]))
	}
	off += lookaheadCount * 2

	// Lookup records
	if off+2 > len(data) {
		return nil, ErrInvalidOffset
	}
	lookupCount := int(binary.BigEndian.Uint16(data[off:]))
	off += 2
	if off+lookupCount*4 > len(data) {
		return nil, ErrInvalidOffset
	}

	lookupRecords := make([]GPOSLookupRecord, lookupCount)
	for i := 0; i < lookupCount; i++ {
		lookupRecords[i] = GPOSLookupRecord{
			SequenceIndex: binary.BigEndian.Uint16(data[off+i*4:]),
			LookupIndex:   binary.BigEndian.Uint16(data[off+i*4+2:]),
		}
	}

	return &GPOSChainRule{
		Backtrack:     backtrack,
		Input:         input,
		Lookahead:     lookahead,
		LookupRecords: lookupRecords,
	}, nil
}

// parseChainContextPosFormat2 parses ChainContextPosFormat2 (class-based context).
func parseChainContextPosFormat2(data []byte, offset int) (*ChainContextPos, error) {
	if offset+12 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverageOff := int(binary.BigEndian.Uint16(data[offset+2:]))
	backtrackClassDefOff := int(binary.BigEndian.Uint16(data[offset+4:]))
	inputClassDefOff := int(binary.BigEndian.Uint16(data[offset+6:]))
	lookaheadClassDefOff := int(binary.BigEndian.Uint16(data[offset+8:]))
	chainRuleSetCount := int(binary.BigEndian.Uint16(data[offset+10:]))

	if offset+12+chainRuleSetCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	coverage, err := ParseCoverage(data, offset+coverageOff)
	if err != nil {
		return nil, err
	}

	// HarfBuzz: NULL offset (0) for ClassDef means all glyphs are class 0.
	var backtrackClassDef *ClassDef
	if backtrackClassDefOff != 0 {
		backtrackClassDef, err = ParseClassDef(data, offset+backtrackClassDefOff)
		if err != nil {
			return nil, err
		}
	} else {
		backtrackClassDef = &ClassDef{}
	}

	var inputClassDef *ClassDef
	if inputClassDefOff != 0 {
		inputClassDef, err = ParseClassDef(data, offset+inputClassDefOff)
		if err != nil {
			return nil, err
		}
	} else {
		inputClassDef = &ClassDef{}
	}

	var lookaheadClassDef *ClassDef
	if lookaheadClassDefOff != 0 {
		lookaheadClassDef, err = ParseClassDef(data, offset+lookaheadClassDefOff)
		if err != nil {
			return nil, err
		}
	} else {
		lookaheadClassDef = &ClassDef{}
	}

	ccp := &ChainContextPos{
		format:            2,
		coverage:          coverage,
		backtrackClassDef: backtrackClassDef,
		inputClassDef:     inputClassDef,
		lookaheadClassDef: lookaheadClassDef,
		chainRuleSets:     make([][]GPOSChainRule, chainRuleSetCount),
	}

	for i := 0; i < chainRuleSetCount; i++ {
		chainRuleSetOff := int(binary.BigEndian.Uint16(data[offset+12+i*2:]))
		if chainRuleSetOff == 0 {
			continue
		}

		absOff := offset + chainRuleSetOff
		if absOff+2 > len(data) {
			continue
		}

		chainRuleCount := int(binary.BigEndian.Uint16(data[absOff:]))
		if absOff+2+chainRuleCount*2 > len(data) {
			continue
		}

		rules := make([]GPOSChainRule, 0, chainRuleCount)
		for j := 0; j < chainRuleCount; j++ {
			chainRuleOff := int(binary.BigEndian.Uint16(data[absOff+2+j*2:]))
			if chainRuleOff == 0 {
				continue
			}

			rule, err := parseGPOSChainRule(data, absOff+chainRuleOff)
			if err != nil {
				continue
			}
			rules = append(rules, *rule)
		}
		ccp.chainRuleSets[i] = rules
	}

	return ccp, nil
}

// parseChainContextPosFormat3 parses ChainContextPosFormat3 (coverage-based context).
func parseChainContextPosFormat3(data []byte, offset int) (*ChainContextPos, error) {
	off := offset + 2 // Skip format

	if off+2 > len(data) {
		return nil, ErrInvalidOffset
	}

	// Backtrack coverages
	backtrackCount := int(binary.BigEndian.Uint16(data[off:]))
	off += 2
	if off+backtrackCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	backtrackCoverages := make([]*Coverage, backtrackCount)
	for i := 0; i < backtrackCount; i++ {
		covOff := int(binary.BigEndian.Uint16(data[off+i*2:]))
		cov, err := ParseCoverage(data, offset+covOff)
		if err != nil {
			return nil, err
		}
		backtrackCoverages[i] = cov
	}
	off += backtrackCount * 2

	// Input coverages
	if off+2 > len(data) {
		return nil, ErrInvalidOffset
	}
	inputCount := int(binary.BigEndian.Uint16(data[off:]))
	off += 2
	if inputCount == 0 {
		return nil, ErrInvalidFormat
	}
	if off+inputCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	inputCoverages := make([]*Coverage, inputCount)
	for i := 0; i < inputCount; i++ {
		covOff := int(binary.BigEndian.Uint16(data[off+i*2:]))
		cov, err := ParseCoverage(data, offset+covOff)
		if err != nil {
			return nil, err
		}
		inputCoverages[i] = cov
	}
	off += inputCount * 2

	// Lookahead coverages
	if off+2 > len(data) {
		return nil, ErrInvalidOffset
	}
	lookaheadCount := int(binary.BigEndian.Uint16(data[off:]))
	off += 2
	if off+lookaheadCount*2 > len(data) {
		return nil, ErrInvalidOffset
	}

	lookaheadCoverages := make([]*Coverage, lookaheadCount)
	for i := 0; i < lookaheadCount; i++ {
		covOff := int(binary.BigEndian.Uint16(data[off+i*2:]))
		cov, err := ParseCoverage(data, offset+covOff)
		if err != nil {
			return nil, err
		}
		lookaheadCoverages[i] = cov
	}
	off += lookaheadCount * 2

	// Lookup records
	if off+2 > len(data) {
		return nil, ErrInvalidOffset
	}
	lookupCount := int(binary.BigEndian.Uint16(data[off:]))
	off += 2
	if off+lookupCount*4 > len(data) {
		return nil, ErrInvalidOffset
	}

	lookupRecords := make([]GPOSLookupRecord, lookupCount)
	for i := 0; i < lookupCount; i++ {
		lookupRecords[i] = GPOSLookupRecord{
			SequenceIndex: binary.BigEndian.Uint16(data[off+i*4:]),
			LookupIndex:   binary.BigEndian.Uint16(data[off+i*4+2:]),
		}
	}

	return &ChainContextPos{
		format:             3,
		backtrackCoverages: backtrackCoverages,
		inputCoverages:     inputCoverages,
		lookaheadCoverages: lookaheadCoverages,
		lookupRecords:      lookupRecords,
	}, nil
}

// Apply applies chaining context positioning.
func (ccp *ChainContextPos) Apply(ctx *OTApplyContext) bool {
	var result bool
	switch ccp.format {
	case 1:
		result = ccp.applyFormat1(ctx)
	case 2:
		result = ccp.applyFormat2(ctx)
	case 3:
		result = ccp.applyFormat3(ctx)
	default:
		result = false
	}
	return result
}

// applyFormat1 applies ChainContextPosFormat1 (simple glyph context).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:5537-5553 (ChainContextFormat1_4::apply)
func (ccp *ChainContextPos) applyFormat1(ctx *OTApplyContext) bool {
	glyph := ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID
	coverageIndex := ccp.coverage.GetCoverage(glyph)
	if coverageIndex == NotCovered {
		return false
	}

	var rules []GPOSChainRule
	if int(coverageIndex) < len(ccp.chainRuleSets) {
		rules = ccp.chainRuleSets[coverageIndex]
	}
	return ccp.applyChainRuleSet(ctx, rules, [3]skipMatchFunc{matchGlyph, matchGlyph, matchGlyph})
}

// applyFormat2 applies ChainContextPosFormat2 (class-based context).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:5872-5900 (ChainContextFormat2_5::_apply)
func (ccp *ChainContextPos) applyFormat2(ctx *OTApplyContext) bool {
	glyph := ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID
	if ccp.coverage.GetCoverage(glyph) == NotCovered {
		return false
	}

	var rules []GPOSChainRule
	if inputClass := ccp.inputClassDef.GetClass(glyph); inputClass >= 0 && inputClass < len(ccp.chainRuleSets) {
		rules = ccp.chainRuleSets[inputClass]
	}
	return ccp.applyChainRuleSet(ctx, rules, [3]skipMatchFunc{
		classMatchFunc(ccp.backtrackClassDef),
		classMatchFunc(ccp.inputClassDef),
		classMatchFunc(ccp.lookaheadClassDef),
	})
}

// applyChainRuleSet applies the first matching rule of a chain rule set.
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:4956-4968 (ChainRule::apply)
// called from ChainRuleSet::apply
func (ccp *ChainContextPos) applyChainRuleSet(ctx *OTApplyContext, rules []GPOSChainRule, matchFuncs [3]skipMatchFunc) bool {
	return ctx.chainRuleSetApply(len(rules),
		func(i int) []uint16 { return rules[i].Input },
		func(i int) []uint16 { return rules[i].Lookahead },
		func(i int) bool {
			r := &rules[i]
			return ctx.chainContextApplyLookup(r.Backtrack, r.Input, r.Lookahead, matchFuncs, func(count int) {
				ctx.applyLookupGPOS(r.LookupRecords, count)
			})
		},
		matchFuncs[1], matchFuncs[2])
}

// applyFormat3 applies ChainContextPosFormat3 (coverage-based context).
// HarfBuzz equivalent: hb-ot-layout-gsubgpos.hh:6228-6252 (ChainContextFormat3::apply)
func (ccp *ChainContextPos) applyFormat3(ctx *OTApplyContext) bool {
	inputLen := len(ccp.inputCoverages)
	if inputLen == 0 {
		return false
	}
	if ccp.inputCoverages[0].GetCoverage(ctx.Buffer.Info[ctx.Buffer.Idx].GlyphID) == NotCovered {
		return false
	}

	return ctx.chainContextApplyLookup(
		coverageIndices(0, len(ccp.backtrackCoverages)),
		coverageIndices(1, inputLen),
		coverageIndices(0, len(ccp.lookaheadCoverages)),
		[3]skipMatchFunc{
			coverageMatchFunc(ccp.backtrackCoverages),
			coverageMatchFunc(ccp.inputCoverages),
			coverageMatchFunc(ccp.lookaheadCoverages),
		},
		func(count int) { ctx.applyLookupGPOS(ccp.lookupRecords, count) })
}
