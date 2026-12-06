package subset

import (
	"encoding/binary"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// glyf subsetting, ported from HarfBuzz' OT/glyf (glyf.hh, SubsetGlyph.hh,
// Glyph.hh, SimpleGlyph.hh, CompositeGlyph.hh, glyf-helpers.hh).

// glyphHeaderSize is GlyphHeader::static_size (numberOfContours and the
// bounding box).
const glyphHeaderSize = 10

// Simple glyph flags.
// HarfBuzz equivalent: OT/glyf/SimpleGlyph.hh:14-25 (simple_glyph_flag_t)
const (
	simpleFlagXShort = 0x02
	simpleFlagYShort = 0x04
	simpleFlagRepeat = 0x08
	simpleFlagXSame  = 0x10
	simpleFlagYSame  = 0x20
)

// Composite glyph flags.
// HarfBuzz equivalent: OT/glyf/CompositeGlyph.hh:16-33 (composite_glyph_flag_t)
const (
	compositeArg1And2AreWords = 0x0001
	compositeHaveScale        = 0x0008
	compositeMoreComponents   = 0x0020
	compositeHaveXAndYScale   = 0x0040
	compositeHaveTwoByTwo     = 0x0080
	compositeHaveInstructions = 0x0100
	compositeGIDIs24Bit       = 0x2000
)

// glyphType is Glyph::glyph_type_t.
type glyphType int

const (
	glyphEmpty glyphType = iota
	glyphSimple
	glyphComposite
)

// glyphTypeOf returns the type of the glyph in b. Bytes shorter than the
// glyph header read as a zero header (HarfBuzz' Null object), so they are
// empty.
// HarfBuzz equivalent: OT/glyf/Glyph.hh:558-568 (Glyph::Glyph)
func glyphTypeOf(b []byte) glyphType {
	if len(b) < glyphHeaderSize {
		return glyphEmpty
	}
	n := int16(binary.BigEndian.Uint16(b))
	switch {
	case n == 0:
		return glyphEmpty
	case n > 0:
		return glyphSimple
	default:
		return glyphComposite
	}
}

// simpleInstructionLenOffset is SimpleGlyph::instruction_len_offset.
func simpleInstructionLenOffset(b []byte) int {
	return glyphHeaderSize + 2*int(binary.BigEndian.Uint16(b))
}

// simpleInstructionsLength returns the instruction length of a simple
// glyph, 0 if it is out of bounds.
// HarfBuzz equivalent: OT/glyf/SimpleGlyph.hh:44-52 (instructions_length)
func simpleInstructionsLength(b []byte) int {
	off := simpleInstructionLenOffset(b)
	if off+2 > len(b) {
		return 0
	}
	n := int(binary.BigEndian.Uint16(b[off:]))
	if off+2+n > len(b) {
		return 0
	}
	return n
}

// simpleTrimPadding returns the simple glyph without the padding after
// its coordinates, or nil if the glyph is malformed.
// HarfBuzz equivalent: OT/glyf/SimpleGlyph.hh:53-97 (trim_padding)
func simpleTrimPadding(b []byte) []byte {
	p := simpleInstructionLenOffset(b)
	end := len(b)
	if p+2 >= end {
		return nil
	}
	numCoordinates := int(binary.BigEndian.Uint16(b[p-2:])) + 1
	numInstructions := int(binary.BigEndian.Uint16(b[p:]))
	p += 2 + numInstructions

	coordBytes := 0
	coordsWithFlags := 0
	for p < end {
		flag := b[p]
		p++
		repeat := 1
		if flag&simpleFlagRepeat != 0 {
			if p >= end {
				return nil
			}
			repeat = int(b[p]) + 1
			p++
		}
		xBytes, yBytes := 0, 0
		if flag&simpleFlagXShort != 0 {
			xBytes = 1
		} else if flag&simpleFlagXSame == 0 {
			xBytes = 2
		}
		if flag&simpleFlagYShort != 0 {
			yBytes = 1
		} else if flag&simpleFlagYSame == 0 {
			yBytes = 2
		}
		coordBytes += (xBytes + yBytes) * repeat
		coordsWithFlags += repeat
		if coordsWithFlags >= numCoordinates {
			break
		}
	}
	if coordsWithFlags != numCoordinates {
		return nil
	}
	// end - p <= len(b), so n >= 0; hb_bytes_t::sub_array clamps the
	// length to the array.
	n := len(b) + coordBytes - (end - p)
	if n > len(b) {
		n = len(b)
	}
	return b[:n]
}

// trimGlyphPadding is Glyph::trim_padding: simple glyphs lose the padding
// after their coordinates, composites and empty glyphs stay as they are.
// HarfBuzz equivalent: OT/glyf/Glyph.hh:43-50 (trim_padding)
func trimGlyphPadding(b []byte) []byte {
	if glyphTypeOf(b) == glyphSimple {
		return simpleTrimPadding(b)
	}
	return b
}

// compositeRecordSize is CompositeGlyphRecord::get_size.
// HarfBuzz equivalent: OT/glyf/CompositeGlyph.hh:36-55 (get_size)
func compositeRecordSize(flags uint16) int {
	size := 4 // min_size: flags and a 16-bit glyph index
	if flags&compositeGIDIs24Bit != 0 {
		size++
	}
	if flags&compositeArg1And2AreWords != 0 {
		size += 4
	} else {
		size += 2
	}
	switch {
	case flags&compositeHaveScale != 0:
		size += 2
	case flags&compositeHaveXAndYScale != 0:
		size += 4
	case flags&compositeHaveTwoByTwo != 0:
		size += 8
	}
	return size
}

// compositeRecords returns the offsets of the component records of a
// composite glyph. The iteration stops at a record that does not fit.
// HarfBuzz equivalent: OT/glyf/composite-iter.hh (composite_iter_tmpl)
func compositeRecords(b []byte) []int {
	var offs []int
	off := glyphHeaderSize
	for {
		if off+4 > len(b) {
			return offs
		}
		flags := binary.BigEndian.Uint16(b[off:])
		size := compositeRecordSize(flags)
		if off+size > len(b) {
			return offs
		}
		offs = append(offs, off)
		if flags&compositeMoreComponents == 0 {
			return offs
		}
		off += size
	}
}

// compositeInstructionsLength returns the length of the instructions after
// the last component record.
// HarfBuzz equivalent: OT/glyf/CompositeGlyph.hh:330-344 (instructions_length)
func compositeInstructionsLength(b []byte) int {
	recs := compositeRecords(b)
	if len(recs) == 0 {
		return 0
	}
	last := recs[len(recs)-1]
	flags := binary.BigEndian.Uint16(b[last:])
	start := len(b)
	if flags&compositeHaveInstructions != 0 {
		start = last + compositeRecordSize(flags)
	}
	if start > len(b) {
		return 0
	}
	return len(b) - start
}

// dropHintsBytes returns the regions of a glyph without its instructions:
// for a simple glyph the part before and after the instruction bytes, for
// a composite the part before the instructions at its end.
// HarfBuzz equivalent: OT/glyf/Glyph.hh:71-78 (drop_hints_bytes),
// SimpleGlyph.hh:107-113, CompositeGlyph.hh:357-358
func dropHintsBytes(b []byte) (start, end []byte) {
	switch glyphTypeOf(b) {
	case glyphSimple:
		n := simpleInstructionsLength(b)
		glyphLength := simpleInstructionLenOffset(b) + 2 + n
		return b[:glyphLength-n], b[glyphLength:]
	case glyphComposite:
		return b[:len(b)-compositeInstructionsLength(b)], nil
	}
	return nil, nil
}

// dropHints clears the instructions of a serialized glyph in place: the
// instruction length of a simple glyph, the WE_HAVE_INSTRUCTIONS flag of
// each component of a composite.
// HarfBuzz equivalent: OT/glyf/Glyph.hh:53-60 (drop_hints),
// SimpleGlyph.hh:100-105, CompositeGlyph.hh:350-354
func dropHints(b []byte) {
	switch glyphTypeOf(b) {
	case glyphSimple:
		off := simpleInstructionLenOffset(b)
		if off+2 <= len(b) {
			binary.BigEndian.PutUint16(b[off:], 0)
		}
	case glyphComposite:
		for _, off := range compositeRecords(b) {
			flags := binary.BigEndian.Uint16(b[off:])
			binary.BigEndian.PutUint16(b[off:], flags&^compositeHaveInstructions)
		}
	}
}

// remapCompositeGIDs sets the new glyph IDs of the components of a
// serialized composite glyph in place.
// HarfBuzz equivalent: OT/glyf/SubsetGlyph.hh:47-53 (SubsetGlyph::serialize)
func (p *Plan) remapCompositeGIDs(b []byte) {
	if glyphTypeOf(b) != glyphComposite {
		return
	}
	for _, off := range compositeRecords(b) {
		flags := binary.BigEndian.Uint16(b[off:])
		if flags&compositeGIDIs24Bit != 0 {
			old := ot.GlyphID(uint32(b[off+2])<<16 | uint32(b[off+3])<<8 | uint32(b[off+4]))
			if n, ok := p.glyphMap[old]; ok {
				b[off+2], b[off+3], b[off+4] = byte(uint32(n)>>16), byte(uint32(n)>>8), byte(n)
			}
			continue
		}
		old := ot.GlyphID(binary.BigEndian.Uint16(b[off+2:]))
		if n, ok := p.glyphMap[old]; ok {
			binary.BigEndian.PutUint16(b[off+2:], uint16(n))
		}
	}
}

// subsetGlyph is glyf_impl::SubsetGlyph: the byte regions of a source
// glyph that go into the subset.
type subsetGlyph struct {
	newGID, oldGID     ot.GlyphID
	destStart, destEnd []byte
}

func (g *subsetGlyph) length() int { return len(g.destStart) + len(g.destEnd) }

// padding pads to 2 so that short loca offsets work.
func (g *subsetGlyph) padding() int    { return g.length() % 2 }
func (g *subsetGlyph) paddedSize() int { return g.length() + g.padding() }

// newToOldGIDs returns plan->new_to_old_gid_list as subset glyphs, sorted
// by new glyph ID.
func (p *Plan) newToOldGIDs() []subsetGlyph {
	var list []subsetGlyph
	for newGID := 0; newGID < p.numOutputGlyphs; newGID++ {
		if oldGID, ok := p.reverseMap[ot.GlyphID(newGID)]; ok {
			list = append(list, subsetGlyph{newGID: ot.GlyphID(newGID), oldGID: oldGID})
		}
	}
	return list
}

// populateSubsetGlyphs collects the glyphs of the subset. The .notdef
// glyph is empty unless FlagNotdefOutline is set or the font is
// instanced, simple glyphs lose their trailing padding, and with
// FlagNoHinting the instructions are left out. An instance recompiles
// every glyph with the deltas applied; ok is false if a glyph fails.
// HarfBuzz equivalent: OT/glyf/glyf.hh:688-740 (_populate_subset_glyphs)
func (p *Plan) populateSubsetGlyphs() (glyphs []subsetGlyph, ok bool) {
	glyphs = p.newToOldGIDs()
	var sources [][]byte
	if p.IsInstanced() {
		sources = make([][]byte, len(glyphs))
	}
	for i := range glyphs {
		g := &glyphs[i]
		var src []byte
		if g.oldGID == 0 && g.newGID == 0 && p.input.Flags&FlagNotdefOutline == 0 && !p.IsInstanced() {
			src = nil
		} else {
			src = trimGlyphPadding(p.glyf.GetGlyphBytes(g.oldGID))
		}
		if p.input.Flags&FlagNoHinting != 0 {
			g.destStart, g.destEnd = dropHintsBytes(src)
		} else {
			g.destStart = src
		}
		if sources != nil {
			sources[i] = src
		}
	}
	if sources != nil && !p.instanceGlyphs(glyphs, sources) {
		return nil, false
	}
	return glyphs, true
}

// subsetGlyf writes the glyf and loca tables and returns whether loca is
// short. Short offsets are used when the padded glyphs fit; only then are
// the glyphs padded to an even length.
// HarfBuzz equivalent: OT/glyf/glyf.hh:78-142 (glyf::subset),
// glyf.hh:48-73 (glyf::serialize), SubsetGlyph.hh:22-104 (serialize)
func (p *Plan) subsetGlyf(builder *FontBuilder) (useShortLoca bool, err error) {
	if p.glyf == nil {
		return false, ErrMissingTable
	}
	glyphs, ok := p.populateSubsetGlyphs()
	if !ok {
		// HarfBuzz drops glyf when a glyph cannot be instanced.
		return false, errGlyfInstancing
	}

	maxOffset := 0
	for i := range glyphs {
		maxOffset += glyphs[i].paddedSize()
	}
	useShortLoca = maxOffset < 0x1FFFF

	var glyfData []byte
	sizes := make([]int, len(glyphs))
	for i := range glyphs {
		g := &glyphs[i]
		start := len(glyfData)
		glyfData = append(glyfData, g.destStart...)
		glyfData = append(glyfData, g.destEnd...)
		dest := glyfData[start:]
		if useShortLoca {
			for j := 0; j < g.padding(); j++ {
				glyfData = append(glyfData, 0)
			}
			sizes[i] = g.paddedSize()
		} else {
			sizes[i] = g.length()
		}
		if len(dest) == 0 {
			continue
		}
		// GID24 components are not lowered to GID16 (HarfBuzz:
		// lower_gid_24_to_16); textshape does not write fonts with more
		// than 65535 glyphs.
		p.remapCompositeGIDs(dest)
		if p.input.Flags&FlagNoHinting != 0 {
			dropHints(dest)
		}
	}
	// A glyf table of empty glyphs gets one zero byte, so that OTS
	// accepts it.
	if len(glyfData) == 0 {
		glyfData = append(glyfData, 0)
	}

	builder.AddTable(ot.TagGlyf, glyfData)
	builder.AddTable(ot.TagLoca, p.writeLoca(glyphs, sizes, useShortLoca))
	return useShortLoca, nil
}

// writeLoca writes the loca table: glyph IDs without a glyph (holes with
// FlagRetainGIDs and the glyphs after the last one) repeat the previous
// offset.
// HarfBuzz equivalent: OT/glyf/glyf-helpers.hh:16-52 (_write_loca)
func (p *Plan) writeLoca(glyphs []subsetGlyph, sizes []int, short bool) []byte {
	numOffsets := p.numOutputGlyphs + 1
	entrySize := 4
	if short {
		entrySize = 2
	}
	data := make([]byte, numOffsets*entrySize)
	put := func(i, offset int) {
		if short {
			binary.BigEndian.PutUint16(data[i*2:], uint16(offset>>1))
		} else {
			binary.BigEndian.PutUint32(data[i*4:], uint32(offset))
		}
	}
	offset := 0
	i := 1
	last := 0
	for k, g := range glyphs {
		for ; last < int(g.newGID); last++ {
			put(i, offset)
			i++
		}
		offset += sizes[k]
		put(i, offset)
		i++
		last++
	}
	for ; last < numOffsets-1; last++ {
		put(i, offset)
		i++
	}
	return data
}
