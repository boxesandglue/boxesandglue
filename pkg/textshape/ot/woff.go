package ot

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"sort"

	"github.com/andybalholm/brotli"
)

// WOFF (https://www.w3.org/TR/WOFF/) and WOFF2 (https://www.w3.org/TR/WOFF2/)
// are compressed wrappers around an sfnt font. ParseFont unwraps them into a
// plain sfnt in memory, so everything downstream (shaping, metrics,
// subsetting for the PDF) sees an ordinary TrueType or CFF font.

const (
	tagWOFF  = 0x774F4646 // 'wOFF'
	tagWOFF2 = 0x774F4632 // 'wOF2'

	// maxWOFFSfntSize caps the size of a decoded font. It protects against
	// corrupt or hostile files that declare gigantic tables.
	maxWOFFSfntSize = 1 << 28
)

var errWOFF = errors.New("ot: invalid WOFF data")

// sfntTable is one table of an sfnt that is being assembled.
type sfntTable struct {
	tag  Tag
	data []byte
}

// buildSfnt writes an sfnt with the given flavor and tables. The table
// directory is sorted by tag, checksums are computed and head's
// checkSumAdjustment is set, as the sfnt specification requires.
func buildSfnt(flavor uint32, tables []sfntTable) []byte {
	sort.Slice(tables, func(i, j int) bool { return tables[i].tag < tables[j].tag })
	numTables := len(tables)
	entrySelector := 0
	for (1 << (entrySelector + 1)) <= numTables {
		entrySelector++
	}
	searchRange := (1 << entrySelector) * 16
	rangeShift := numTables*16 - searchRange

	size := 12 + 16*numTables
	for _, t := range tables {
		size += (len(t.data) + 3) &^ 3
	}
	out := make([]byte, size)
	binary.BigEndian.PutUint32(out[0:], flavor)
	binary.BigEndian.PutUint16(out[4:], uint16(numTables))
	binary.BigEndian.PutUint16(out[6:], uint16(searchRange))
	binary.BigEndian.PutUint16(out[8:], uint16(entrySelector))
	binary.BigEndian.PutUint16(out[10:], uint16(rangeShift))

	headOffset := -1
	offset := 12 + 16*numTables
	for i, t := range tables {
		copy(out[offset:], t.data)
		if t.tag == TagHead && len(t.data) >= 12 {
			// The head checksum is computed with checkSumAdjustment zeroed.
			binary.BigEndian.PutUint32(out[offset+8:], 0)
			headOffset = offset
		}
		rec := out[12+16*i:]
		binary.BigEndian.PutUint32(rec[0:], uint32(t.tag))
		binary.BigEndian.PutUint32(rec[4:], sfntChecksum(out[offset:offset+len(t.data)]))
		binary.BigEndian.PutUint32(rec[8:], uint32(offset))
		binary.BigEndian.PutUint32(rec[12:], uint32(len(t.data)))
		offset += (len(t.data) + 3) &^ 3
	}
	if headOffset >= 0 {
		binary.BigEndian.PutUint32(out[headOffset+8:], 0xB1B0AFBA-sfntChecksum(out))
	}
	return out
}

// sfntChecksum sums the data as big-endian uint32 values, the last one padded
// with zeros.
func sfntChecksum(data []byte) uint32 {
	var sum uint32
	for len(data) >= 4 {
		sum += binary.BigEndian.Uint32(data)
		data = data[4:]
	}
	if len(data) > 0 {
		var last [4]byte
		copy(last[:], data)
		sum += binary.BigEndian.Uint32(last[:])
	}
	return sum
}

// decodeWOFF unwraps a WOFF 1.0 file.
func decodeWOFF(data []byte) ([]byte, error) {
	if len(data) < 44 {
		return nil, errWOFF
	}
	flavor := binary.BigEndian.Uint32(data[4:])
	if flavor == 0x74746366 { // 'ttcf'
		return nil, errors.New("ot: WOFF font collections are not supported")
	}
	numTables := int(binary.BigEndian.Uint16(data[12:]))
	if 44+20*numTables > len(data) {
		return nil, errWOFF
	}
	tables := make([]sfntTable, 0, numTables)
	total := 0
	for i := 0; i < numTables; i++ {
		e := data[44+20*i:]
		tag := Tag(binary.BigEndian.Uint32(e[0:]))
		offset := binary.BigEndian.Uint32(e[4:])
		compLength := binary.BigEndian.Uint32(e[8:])
		origLength := binary.BigEndian.Uint32(e[12:])
		if uint64(offset)+uint64(compLength) > uint64(len(data)) || compLength > origLength {
			return nil, fmt.Errorf("ot: WOFF table %s out of bounds", tag)
		}
		total += int(origLength)
		if total > maxWOFFSfntSize {
			return nil, errWOFF
		}
		raw := data[offset : offset+compLength]
		if compLength == origLength {
			tables = append(tables, sfntTable{tag: tag, data: raw})
			continue
		}
		zr, err := zlib.NewReader(bytes.NewReader(raw))
		if err != nil {
			return nil, fmt.Errorf("ot: WOFF table %s: %w", tag, err)
		}
		buf, err := readExactly(zr, int(origLength))
		zr.Close()
		if err != nil {
			return nil, fmt.Errorf("ot: WOFF table %s: %w", tag, err)
		}
		tables = append(tables, sfntTable{tag: tag, data: buf})
	}
	return buildSfnt(flavor, tables), nil
}

// readExactly reads n bytes from r and fails if r has more or fewer.
func readExactly(r io.Reader, n int) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := io.ReadFull(r, buf); err != nil {
		return nil, err
	}
	var extra [1]byte
	if m, _ := r.Read(extra[:]); m != 0 {
		return nil, errors.New("decompressed data longer than declared")
	}
	return buf, nil
}

// woff2KnownTags is the table of tags a WOFF2 directory entry can refer to by
// index (WOFF2 §5.2).
var woff2KnownTags = [63]string{
	"cmap", "head", "hhea", "hmtx", "maxp", "name", "OS/2", "post", "cvt ",
	"fpgm", "glyf", "loca", "prep", "CFF ", "VORG", "EBDT", "EBLC", "gasp",
	"hdmx", "kern", "LTSH", "PCLT", "VDMX", "vhea", "vmtx", "BASE", "GDEF",
	"GPOS", "GSUB", "EBSC", "JSTF", "MATH", "CBDT", "CBLC", "COLR", "CPAL",
	"SVG ", "sbix", "acnt", "avar", "bdat", "bloc", "bsln", "cvar", "fdsc",
	"feat", "fmtx", "fvar", "gvar", "hsty", "just", "lcar", "mort", "morx",
	"opbd", "prop", "trak", "Zapf", "Silf", "Glat", "Gloc", "Feat", "Sill",
}

// woff2Reader reads the WOFF2 variable length integer types.
type woff2Reader struct {
	data []byte
	pos  int
	err  error
}

func (r *woff2Reader) fail() {
	if r.err == nil {
		r.err = errWOFF
	}
}

func (r *woff2Reader) u8() uint8 {
	if r.pos+1 > len(r.data) {
		r.fail()
		return 0
	}
	v := r.data[r.pos]
	r.pos++
	return v
}

func (r *woff2Reader) u16() uint16 {
	if r.pos+2 > len(r.data) {
		r.fail()
		return 0
	}
	v := binary.BigEndian.Uint16(r.data[r.pos:])
	r.pos += 2
	return v
}

func (r *woff2Reader) u32() uint32 {
	if r.pos+4 > len(r.data) {
		r.fail()
		return 0
	}
	v := binary.BigEndian.Uint32(r.data[r.pos:])
	r.pos += 4
	return v
}

func (r *woff2Reader) bytes(n int) []byte {
	if n < 0 || r.pos+n > len(r.data) {
		r.fail()
		return nil
	}
	v := r.data[r.pos : r.pos+n]
	r.pos += n
	return v
}

// base128 reads a UIntBase128 value.
func (r *woff2Reader) base128() uint32 {
	var accum uint32
	for i := 0; i < 5; i++ {
		b := r.u8()
		if r.err != nil {
			return 0
		}
		// Leading zeros and values that overflow 32 bits are invalid.
		if (i == 0 && b == 0x80) || accum&0xFE000000 != 0 {
			r.fail()
			return 0
		}
		accum = accum<<7 | uint32(b&0x7F)
		if b&0x80 == 0 {
			return accum
		}
	}
	r.fail()
	return 0
}

// u255 reads a 255UInt16 value.
func (r *woff2Reader) u255() uint16 {
	switch code := r.u8(); code {
	case 253:
		return r.u16()
	case 254:
		return uint16(r.u8()) + 506
	case 255:
		return uint16(r.u8()) + 253
	default:
		return uint16(code)
	}
}

type woff2Entry struct {
	tag             Tag
	transform       uint8
	origLength      uint32
	transformLength uint32
}

// transformed reports whether the table data is stored in a transformed
// form. glyf and loca use version 0 for the transform and 3 for none, all
// other tables the other way round.
func (e woff2Entry) transformed() bool {
	if e.tag == TagGlyf || e.tag == TagLoca {
		return e.transform != 3
	}
	return e.transform != 0
}

// decodeWOFF2 unwraps a WOFF2 file.
func decodeWOFF2(data []byte) ([]byte, error) {
	flavor, entries, raw, err := readWOFF2(data)
	if err != nil {
		return nil, err
	}
	return assembleWOFF2(flavor, entries, raw)
}

// readWOFF2 reads the table directory of a WOFF2 file and decompresses the
// table data, still in its transformed form.
func readWOFF2(data []byte) (flavor uint32, entries []woff2Entry, raw map[Tag][]byte, err error) {
	r := &woff2Reader{data: data}
	r.u32() // signature
	flavor = r.u32()
	r.u32() // length
	numTables := int(r.u16())
	r.u16() // reserved
	r.u32() // totalSfntSize
	totalCompressedSize := r.u32()
	r.bytes(24) // version, metadata and private block
	if r.err != nil {
		return 0, nil, nil, r.err
	}
	if flavor == 0x74746366 { // 'ttcf'
		return 0, nil, nil, errors.New("ot: WOFF2 font collections are not supported")
	}

	entries = make([]woff2Entry, numTables)
	streamSize := 0
	for i := range entries {
		flags := r.u8()
		e := &entries[i]
		if idx := flags & 0x3F; idx == 0x3F {
			e.tag = Tag(r.u32())
		} else {
			t := woff2KnownTags[idx]
			e.tag = MakeTag(t[0], t[1], t[2], t[3])
		}
		e.transform = flags >> 6
		e.origLength = r.base128()
		length := e.origLength
		if e.transformed() {
			e.transformLength = r.base128()
			length = e.transformLength
		}
		if r.err != nil {
			return 0, nil, nil, r.err
		}
		if e.tag == TagLoca && e.transformed() && length != 0 {
			return 0, nil, nil, errors.New("ot: WOFF2 transformed loca must be empty")
		}
		streamSize += int(length)
		if streamSize > maxWOFFSfntSize || int(e.origLength) > maxWOFFSfntSize {
			return 0, nil, nil, errWOFF
		}
	}

	compressed := r.bytes(int(totalCompressedSize))
	if r.err != nil {
		return 0, nil, nil, r.err
	}
	stream, err := readExactly(brotli.NewReader(bytes.NewReader(compressed)), streamSize)
	if err != nil {
		return 0, nil, nil, fmt.Errorf("ot: WOFF2 data: %w", err)
	}

	raw = make(map[Tag][]byte, numTables)
	pos := 0
	for _, e := range entries {
		if _, dup := raw[e.tag]; dup {
			return 0, nil, nil, fmt.Errorf("ot: WOFF2 table %s appears twice", e.tag)
		}
		length := int(e.origLength)
		if e.transformed() {
			length = int(e.transformLength)
		}
		raw[e.tag] = stream[pos : pos+length]
		pos += length
	}

	return flavor, entries, raw, nil
}

// assembleWOFF2 undoes the table transforms and builds the sfnt.
func assembleWOFF2(flavor uint32, entries []woff2Entry, raw map[Tag][]byte) ([]byte, error) {
	tables := make([]sfntTable, 0, len(entries))
	var glyfXMins []int16
	var glyfEntry, locaEntry *woff2Entry
	for i := range entries {
		switch e := &entries[i]; {
		case e.tag == TagGlyf && e.transformed():
			glyfEntry = e
		case e.tag == TagLoca && e.transformed():
			locaEntry = e
		}
	}
	if (glyfEntry == nil) != (locaEntry == nil) {
		return nil, errors.New("ot: WOFF2 glyf and loca must be transformed together")
	}
	if glyfEntry != nil {
		glyf, loca, xMins, err := reconstructGlyf(raw[TagGlyf])
		if err != nil {
			return nil, err
		}
		if len(loca) != int(locaEntry.origLength) {
			return nil, errors.New("ot: WOFF2 reconstructed loca has the wrong size")
		}
		glyfXMins = xMins
		tables = append(tables, sfntTable{tag: TagGlyf, data: glyf}, sfntTable{tag: TagLoca, data: loca})
	}

	for _, e := range entries {
		if e.tag == TagGlyf && glyfEntry != nil || e.tag == TagLoca && locaEntry != nil {
			continue
		}
		if !e.transformed() {
			tables = append(tables, sfntTable{tag: e.tag, data: raw[e.tag]})
			continue
		}
		if e.tag != TagHmtx || e.transform != 1 {
			return nil, fmt.Errorf("ot: unknown WOFF2 transform %d for table %s", e.transform, e.tag)
		}
		if glyfXMins == nil {
			return nil, errors.New("ot: WOFF2 transformed hmtx requires a transformed glyf table")
		}
		hmtx, err := reconstructHmtx(raw[TagHmtx], raw[TagHhea], glyfXMins, int(e.origLength))
		if err != nil {
			return nil, err
		}
		tables = append(tables, sfntTable{tag: TagHmtx, data: hmtx})
	}
	return buildSfnt(flavor, tables), nil
}

// TrueType glyph flags used when writing reconstructed simple glyphs.
const (
	glyfOnCurve      = 0x01
	glyfXShort       = 0x02
	glyfYShort       = 0x04
	glyfRepeat       = 0x08
	glyfXSame        = 0x10
	glyfYSame        = 0x20
	glyfOverlapSimpl = 0x40
)

// Composite glyph flags (glyf table).
const (
	compArgsAreWords     = 0x0001
	compHaveScale        = 0x0008
	compMoreComponents   = 0x0020
	compHaveXYScale      = 0x0040
	compHaveTwoByTwo     = 0x0080
	compHaveInstructions = 0x0100
)

// reconstructGlyf rebuilds the glyf and loca tables from the transformed
// glyf data (WOFF2 §5.1). It also returns the xMin of every glyph, which a
// transformed hmtx table needs for its left side bearings.
func reconstructGlyf(data []byte) (glyf, loca []byte, xMins []int16, err error) {
	hdr := &woff2Reader{data: data}
	hdr.u16() // reserved
	optionFlags := hdr.u16()
	numGlyphs := int(hdr.u16())
	indexFormat := hdr.u16()
	var sizes [7]uint32
	for i := range sizes {
		sizes[i] = hdr.u32()
	}
	if hdr.err != nil {
		return nil, nil, nil, hdr.err
	}
	var streams [7]*woff2Reader
	for i, size := range sizes {
		streams[i] = &woff2Reader{data: hdr.bytes(int(size))}
	}
	var overlapBitmap []byte
	if optionFlags&1 != 0 {
		overlapBitmap = hdr.bytes((numGlyphs + 7) / 8)
	}
	if hdr.err != nil {
		return nil, nil, nil, hdr.err
	}
	nContourStream, nPointsStream, flagStream, glyphStream := streams[0], streams[1], streams[2], streams[3]
	compositeStream, bboxStream, instructionStream := streams[4], streams[5], streams[6]
	bboxBitmap := bboxStream.bytes(4 * ((numGlyphs + 31) / 32))

	bitSet := func(bitmap []byte, i int) bool {
		return bitmap != nil && bitmap[i>>3]&(0x80>>(i&7)) != 0
	}

	locaOffsets := make([]uint32, numGlyphs+1)
	xMins = make([]int16, numGlyphs)
	var out bytes.Buffer
	align := 4
	if indexFormat == 0 {
		align = 2
	}

	var endPts []uint16
	var xs, ys []int32
	var onCurve []bool

	for g := 0; g < numGlyphs; g++ {
		locaOffsets[g] = uint32(out.Len())
		nContours := int16(nContourStream.u16())
		hasBBox := bitSet(bboxBitmap, g)
		var bbox [4]int16
		if hasBBox {
			for i := range bbox {
				bbox[i] = int16(bboxStream.u16())
			}
		}
		switch {
		case nContours == 0:
			if hasBBox {
				return nil, nil, nil, errors.New("ot: WOFF2 empty glyph with bounding box")
			}
		case nContours == -1:
			if !hasBBox {
				return nil, nil, nil, errors.New("ot: WOFF2 composite glyph without bounding box")
			}
			start := compositeStream.pos
			haveInstructions := false
			for {
				flags := compositeStream.u16()
				compositeStream.u16() // glyph index
				n := 2
				if flags&compArgsAreWords != 0 {
					n = 4
				}
				switch {
				case flags&compHaveScale != 0:
					n += 2
				case flags&compHaveXYScale != 0:
					n += 4
				case flags&compHaveTwoByTwo != 0:
					n += 8
				}
				compositeStream.bytes(n)
				if flags&compHaveInstructions != 0 {
					haveInstructions = true
				}
				if compositeStream.err != nil {
					return nil, nil, nil, compositeStream.err
				}
				if flags&compMoreComponents == 0 {
					break
				}
			}
			writeI16(&out, -1)
			for _, v := range bbox {
				writeI16(&out, v)
			}
			out.Write(compositeStream.data[start:compositeStream.pos])
			if haveInstructions {
				n := int(glyphStream.u255())
				writeI16(&out, int16(n))
				out.Write(instructionStream.bytes(n))
			}
			xMins[g] = bbox[0]
		case nContours > 0:
			endPts = endPts[:0]
			total := 0
			for c := 0; c < int(nContours); c++ {
				total += int(nPointsStream.u255())
				if total > 0xFFFF {
					return nil, nil, nil, errWOFF
				}
				endPts = append(endPts, uint16(total-1))
			}
			if nPointsStream.err != nil {
				return nil, nil, nil, nPointsStream.err
			}
			xs, ys, onCurve = xs[:0], ys[:0], onCurve[:0]
			var x, y int32
			for p := 0; p < total; p++ {
				flag := flagStream.u8()
				dx, dy := decodeTriplet(flag&0x7F, glyphStream)
				x += dx
				y += dy
				xs = append(xs, x)
				ys = append(ys, y)
				onCurve = append(onCurve, flag&0x80 == 0)
			}
			if flagStream.err != nil || glyphStream.err != nil {
				return nil, nil, nil, errWOFF
			}
			if !hasBBox && total > 0 {
				bbox = [4]int16{int16(xs[0]), int16(ys[0]), int16(xs[0]), int16(ys[0])}
				for p := range xs {
					bbox[0] = min(bbox[0], int16(xs[p]))
					bbox[1] = min(bbox[1], int16(ys[p]))
					bbox[2] = max(bbox[2], int16(xs[p]))
					bbox[3] = max(bbox[3], int16(ys[p]))
				}
			}
			instructionLength := int(glyphStream.u255())
			instructions := instructionStream.bytes(instructionLength)
			writeI16(&out, nContours)
			for _, v := range bbox {
				writeI16(&out, v)
			}
			for _, e := range endPts {
				writeI16(&out, int16(e))
			}
			writeI16(&out, int16(instructionLength))
			out.Write(instructions)
			writeSimpleGlyphPoints(&out, xs, ys, onCurve, bitSet(overlapBitmap, g))
			xMins[g] = bbox[0]
		default:
			return nil, nil, nil, errors.New("ot: WOFF2 invalid number of contours")
		}
		for _, s := range streams {
			if s.err != nil {
				return nil, nil, nil, s.err
			}
		}
		for out.Len()%align != 0 {
			out.WriteByte(0)
		}
		if out.Len() > maxWOFFSfntSize {
			return nil, nil, nil, errWOFF
		}
	}
	locaOffsets[numGlyphs] = uint32(out.Len())

	if indexFormat == 0 {
		if out.Len() > 2*0xFFFF {
			return nil, nil, nil, errors.New("ot: WOFF2 glyf too large for short loca")
		}
		loca = make([]byte, 2*(numGlyphs+1))
		for i, o := range locaOffsets {
			binary.BigEndian.PutUint16(loca[2*i:], uint16(o/2))
		}
	} else {
		loca = make([]byte, 4*(numGlyphs+1))
		for i, o := range locaOffsets {
			binary.BigEndian.PutUint32(loca[4*i:], o)
		}
	}
	return out.Bytes(), loca, xMins, nil
}

// decodeTriplet decodes one point delta of the WOFF2 triplet encoding
// (WOFF2 §5.2, table "Triplet encoding"). flag is the point flag without the
// on-curve bit; the coordinate bytes come from the glyph stream.
func decodeTriplet(flag uint8, r *woff2Reader) (dx, dy int32) {
	withSign := func(f uint8, v int32) int32 {
		if f&1 != 0 {
			return v
		}
		return -v
	}
	switch {
	case flag < 10:
		b0 := int32(r.u8())
		return 0, withSign(flag, int32(flag&14)<<7+b0)
	case flag < 20:
		b0 := int32(r.u8())
		return withSign(flag, int32((flag-10)&14)<<7+b0), 0
	case flag < 84:
		f := int32(flag - 20)
		b0 := int32(r.u8())
		return withSign(flag, 1+(f&0x30)+(b0>>4)), withSign(flag>>1, 1+(f&0x0C)<<2+(b0&0x0F))
	case flag < 120:
		f := int32(flag - 84)
		b0, b1 := int32(r.u8()), int32(r.u8())
		return withSign(flag, 1+(f/12)<<8+b0), withSign(flag>>1, 1+((f%12)>>2)<<8+b1)
	case flag < 124:
		b0, b1, b2 := int32(r.u8()), int32(r.u8()), int32(r.u8())
		return withSign(flag, b0<<4+b1>>4), withSign(flag>>1, (b1&0x0F)<<8+b2)
	default:
		b0, b1, b2, b3 := int32(r.u8()), int32(r.u8()), int32(r.u8()), int32(r.u8())
		return withSign(flag, b0<<8+b1), withSign(flag>>1, b2<<8+b3)
	}
}

// writeSimpleGlyphPoints writes the flags and coordinates of a simple glyph
// in the compact glyf encoding.
func writeSimpleGlyphPoints(out *bytes.Buffer, xs, ys []int32, onCurve []bool, overlap bool) {
	n := len(xs)
	flags := make([]byte, n)
	var xb, yb bytes.Buffer
	var lastX, lastY int32
	for i := 0; i < n; i++ {
		var f byte
		if onCurve[i] {
			f = glyfOnCurve
		}
		if i == 0 && overlap {
			f |= glyfOverlapSimpl
		}
		dx, dy := xs[i]-lastX, ys[i]-lastY
		lastX, lastY = xs[i], ys[i]
		switch {
		case dx == 0:
			f |= glyfXSame
		case dx > -256 && dx < 256:
			f |= glyfXShort
			if dx > 0 {
				f |= glyfXSame
			} else {
				dx = -dx
			}
			xb.WriteByte(byte(dx))
		default:
			writeI16(&xb, int16(dx))
		}
		switch {
		case dy == 0:
			f |= glyfYSame
		case dy > -256 && dy < 256:
			f |= glyfYShort
			if dy > 0 {
				f |= glyfYSame
			} else {
				dy = -dy
			}
			yb.WriteByte(byte(dy))
		default:
			writeI16(&yb, int16(dy))
		}
		flags[i] = f
	}
	for i := 0; i < n; {
		f := flags[i]
		run := 0
		for i+1+run < n && flags[i+1+run] == f && run < 255 {
			run++
		}
		if run > 0 {
			out.WriteByte(f | glyfRepeat)
			out.WriteByte(byte(run))
		} else {
			out.WriteByte(f)
		}
		i += 1 + run
	}
	out.Write(xb.Bytes())
	out.Write(yb.Bytes())
}

// reconstructHmtx rebuilds an hmtx table stored with transform version 1
// (WOFF2 §5.4): left side bearings that equal the glyph's xMin are omitted
// and taken from the reconstructed glyf table.
func reconstructHmtx(data, hhea []byte, xMins []int16, origLength int) ([]byte, error) {
	if len(hhea) < 36 {
		return nil, errors.New("ot: WOFF2 transformed hmtx without hhea")
	}
	numHMetrics := int(binary.BigEndian.Uint16(hhea[34:]))
	numGlyphs := len(xMins)
	if numHMetrics < 1 || numHMetrics > numGlyphs {
		return nil, errWOFF
	}
	r := &woff2Reader{data: data}
	flags := r.u8()
	advances := make([]uint16, numHMetrics)
	for i := range advances {
		advances[i] = r.u16()
	}
	lsbs := make([]int16, numGlyphs)
	for i := 0; i < numHMetrics; i++ {
		if flags&1 != 0 {
			lsbs[i] = xMins[i]
		} else {
			lsbs[i] = int16(r.u16())
		}
	}
	for i := numHMetrics; i < numGlyphs; i++ {
		if flags&2 != 0 {
			lsbs[i] = xMins[i]
		} else {
			lsbs[i] = int16(r.u16())
		}
	}
	if r.err != nil {
		return nil, r.err
	}
	var out bytes.Buffer
	for i := 0; i < numGlyphs; i++ {
		if i < numHMetrics {
			binary.Write(&out, binary.BigEndian, advances[i])
		}
		writeI16(&out, lsbs[i])
	}
	if out.Len() != origLength {
		return nil, errors.New("ot: WOFF2 reconstructed hmtx has the wrong size")
	}
	return out.Bytes(), nil
}

func writeI16(out *bytes.Buffer, v int16) {
	out.WriteByte(byte(uint16(v) >> 8))
	out.WriteByte(byte(v))
}
