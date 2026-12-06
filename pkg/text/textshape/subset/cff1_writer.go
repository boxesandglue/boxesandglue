package subset

import (
	"bytes"
	"fmt"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// DICT operators the CFF writer rewrites. Escaped operators are 12<<8|b.
const (
	cffOpVersion      = 0
	cffOpNotice       = 1
	cffOpFullName     = 2
	cffOpFamilyName   = 3
	cffOpWeight       = 4
	cffOpCharset      = 15
	cffOpEncoding     = 16
	cffOpCharStrings  = 17
	cffOpPrivate      = 18
	cffOpSubrs        = 19
	cffOpCopyright    = 12<<8 | 0
	cffOpPostScript   = 12<<8 | 21
	cffOpBaseFontName = 12<<8 | 22
	cffOpROS          = 12<<8 | 30
	cffOpFDArray      = 12<<8 | 36
	cffOpFDSelect     = 12<<8 | 37
	cffOpFontName     = 12<<8 | 38
)

// Indexes into cff1Plan.topSIDs.
// HarfBuzz equivalent: name_dict_values_t::name_dict_val_index_t in
// hb-ot-cff1-table.hh
const (
	cffNameRegistry = 9
	cffNameOrdering = 10
	cffNameCount    = 11
)

// cffNameIndex returns the index of a name operator (a DICT operator
// whose operand is a SID) in cff1Plan.topSIDs, -1 for other operators.
// HarfBuzz equivalent: name_dict_values_t::name_op_to_index
func cffNameIndex(op int) int {
	switch op {
	case cffOpVersion:
		return 0
	case cffOpNotice:
		return 1
	case cffOpCopyright:
		return 2
	case cffOpFullName:
		return 3
	case cffOpFamilyName:
		return 4
	case cffOpWeight:
		return 5
	case cffOpPostScript:
		return 6
	case cffOpFontName:
		return 7
	case cffOpBaseFontName:
		return 8
	}
	return -1
}

// cff1FD is one Font DICT of the subset, in the order of the new FDArray.
// A name-keyed font has exactly one, made from its top-level Private
// DICT.
// HarfBuzz equivalent: cff1_font_dict_values_mod_t and the entries of
// subset_localsubrs in hb-subset-cff1.cc
type cff1FD struct {
	fontDict   *ot.FontDict // nil for a name-keyed font
	fontName   int          // new SID of FontName, -1 for none
	private    []ot.DictOp  // operators of the Private DICT
	localSubrs [][]byte     // subset local subrs
}

// cff1Plan holds everything the CFF writer needs.
// HarfBuzz equivalent: cff1_subset_plan in hb-subset-cff1.cc
type cff1Plan struct {
	sidmap  *sidRemap
	topSIDs [cffNameCount]int // new SIDs of the Top DICT names, -1 for none

	// charset is the subset charset, nil when the font keeps its
	// predefined one.
	charset []byte

	charStrings [][]byte
	globalSubrs [][]byte
	fds         []cff1FD
	fdSelect    []byte // serialized FDSelect, nil for a name-keyed font
}

// collectSIDs adds the SIDs of the name strings of the Top DICT and of
// the Font DICTs to the SID map, before any glyph name.
// HarfBuzz equivalent: cff1_subset_plan::collect_sids_in_dicts in
// hb-subset-cff1.cc
func (pl *cff1Plan) collectSIDs(top *ot.TopDict) {
	var orig [cffNameCount]int
	for i := range orig {
		orig[i] = -1
	}
	for _, op := range top.Ops {
		n := len(op.Args)
		if i := cffNameIndex(op.Op); i >= 0 && n > 0 {
			orig[i] = op.Args[n-1]
		} else if op.Op == cffOpROS && n >= 3 {
			orig[cffNameRegistry] = op.Args[n-3]
			orig[cffNameOrdering] = op.Args[n-2]
		}
	}
	for i, sid := range orig {
		pl.topSIDs[i] = -1
		if sid >= 0 {
			pl.topSIDs[i] = pl.sidmap.addSID(sid)
		}
	}
	for i := range pl.fds {
		fd := &pl.fds[i]
		fd.fontName = -1
		if fd.fontDict != nil && fd.fontDict.FontName >= 0 {
			fd.fontName = pl.sidmap.addSID(fd.fontDict.FontName)
		}
	}
}

// buildCFF1Charset builds a charset from the SIDs (or CIDs) of glyphs 1
// to numGlyphs-1 and chooses the smallest format like HarfBuzz: format 0
// only when it is smaller than both range formats, format 1 (with runs
// longer than 256 glyphs split into chunks) when it is not larger than
// format 2.
// HarfBuzz equivalent: cff1_subset_plan::plan_subset_charset in
// hb-subset-cff1.cc:594-606, Charset::get_size_for_format1 and
// Charset::serialize in hb-ot-cff1-table.hh:498-566 (HarfBuzz d58303f50)
func buildCFF1Charset(sids []int) []byte {
	var ranges []charsetRange
	for i, sid := range sids {
		if i == 0 || sid != sids[i-1]+1 {
			ranges = append(ranges, charsetRange{first: sid})
		} else {
			ranges[len(ranges)-1].nLeft++
		}
	}
	// Charset::get_format1_range_count
	format1Count := 0
	for _, r := range ranges {
		format1Count += r.nLeft/0x100 + 1
	}
	size0 := 1 + 2*len(sids)
	size1 := 1 + 3*format1Count
	size2 := 1 + 4*len(ranges)
	switch {
	case size0 < min(size1, size2):
		return buildCharsetFormat0(sids)
	case size1 <= size2:
		// Charset::serialize, case 1: split runs into chunks of at
		// most 256 glyphs
		chunks := make([]charsetRange, 0, format1Count)
		for _, r := range ranges {
			sid, left := r.first, r.nLeft
			for {
				chunks = append(chunks, charsetRange{first: sid, nLeft: min(left, 0xFF)})
				if left <= 0xFF {
					break
				}
				sid += 0x100
				left -= 0x100
			}
		}
		return buildCharsetFormat1(chunks)
	default:
		return buildCharsetFormat2(ranges)
	}
}

// appendCFFOp appends a DICT operator.
func appendCFFOp(b []byte, op int) []byte {
	if op > 0xff {
		return append(b, 12, byte(op))
	}
	return append(b, byte(op))
}

// appendCFFInt2 appends v as a 3-byte DICT integer (28 hi lo).
// HarfBuzz equivalent: UnsizedByteStr::serialize_int2
func appendCFFInt2(b []byte, v int) []byte {
	return append(b, 28, byte(v>>8), byte(v))
}

// appendCFFInt4 appends v as a 5-byte DICT integer (29 b3 b2 b1 b0), the
// fixed width HarfBuzz uses for offsets.
// HarfBuzz equivalent: Dict::serialize_link4_op
func appendCFFInt4(b []byte, v int) []byte {
	return append(b, 29, byte(v>>24), byte(v>>16), byte(v>>8), byte(v))
}

// cff1Links holds the offsets the Top DICT and the Font DICTs point to.
// HarfBuzz equivalent: cff1_sub_table_info_t in hb-subset-cff1.cc
type cff1Links struct {
	charset, fdSelect, fdArray, charStrings int
	privateSize, privateOff                 []int // per Font DICT
}

// topDictBytes writes the Top DICT: every operator of the font is copied,
// offsets and SIDs are rewritten with fixed widths, and a charset
// operator is added when the font had none but the subset needs one.
// HarfBuzz equivalent: cff1_top_dict_op_serializer_t and
// cff_top_dict_op_serializer_t in hb-subset-cff1.cc and
// hb-subset-cff-common.hh
func (pl *cff1Plan) topDictBytes(top *ot.TopDict, l *cff1Links) []byte {
	var b []byte
	hasCharset := false
	for _, op := range top.Ops {
		switch op.Op {
		case cffOpCharset:
			hasCharset = true
			if pl.charset == nil {
				b = append(b, op.Data...)
				continue
			}
			b = appendCFFOp(appendCFFInt4(b, l.charset), op.Op)
		case cffOpEncoding:
			// The predefined encodings are copied. A custom Encoding is
			// not subset (HarfBuzz' plan_subset_encoding is not ported)
			// and dropped, which leaves the Standard Encoding.
			if len(op.Args) > 0 && op.Args[len(op.Args)-1] > 1 {
				continue
			}
			b = append(b, op.Data...)
		case cffOpPrivate:
			// A CID-keyed font has no top-level Private DICT; HarfBuzz
			// writes size and offset 0 for a stray one.
			size, off := 0, 0
			if pl.fdSelect == nil && len(l.privateSize) > 0 {
				size, off = l.privateSize[0], l.privateOff[0]
			}
			b = appendCFFOp(appendCFFInt4(appendCFFInt2(b, size), off), op.Op)
		case cffOpROS:
			// Registry and ordering get their new SIDs, the supplement
			// is copied with the operator.
			if len(op.Args) < 3 {
				continue
			}
			b = appendCFFInt2(b, pl.topSIDs[cffNameRegistry])
			b = appendCFFInt2(b, pl.topSIDs[cffNameOrdering])
			b = append(b, op.Data[op.LastArg:]...)
		case cffOpCharStrings:
			b = appendCFFOp(appendCFFInt4(b, l.charStrings), op.Op)
		case cffOpFDArray:
			b = appendCFFOp(appendCFFInt4(b, l.fdArray), op.Op)
		case cffOpFDSelect:
			b = appendCFFOp(appendCFFInt4(b, l.fdSelect), op.Op)
		default:
			if i := cffNameIndex(op.Op); i >= 0 {
				b = appendCFFOp(appendCFFInt2(b, pl.topSIDs[i]), op.Op)
				continue
			}
			b = append(b, op.Data...)
		}
	}
	if pl.charset != nil && !hasCharset {
		b = appendCFFOp(appendCFFInt4(b, l.charset), cffOpCharset)
	}
	return b
}

// fontDictBytes writes Font DICT i of the subset.
// HarfBuzz equivalent: cff1_font_dict_op_serializer_t and
// cff_font_dict_op_serializer_t
func (pl *cff1Plan) fontDictBytes(i int, l *cff1Links) []byte {
	fd := &pl.fds[i]
	var b []byte
	for _, op := range fd.fontDict.Ops {
		switch op.Op {
		case cffOpFontName:
			b = appendCFFOp(appendCFFInt2(b, fd.fontName), op.Op)
		case cffOpPrivate:
			b = appendCFFOp(appendCFFInt4(appendCFFInt2(b, l.privateSize[i]), l.privateOff[i]), op.Op)
		default:
			b = append(b, op.Data...)
		}
	}
	return b
}

// privateDictBytes writes the Private DICT of Font DICT i. Its local
// subrs follow it directly, so the Subrs offset is the DICT's own size.
// HarfBuzz equivalent: cff1_private_dict_op_serializer_t in
// hb-subset-cff1.cc (desubroutinize and drop_hints are not supported)
func (pl *cff1Plan) privateDictBytes(i int) []byte {
	fd := &pl.fds[i]
	hasSubrs := len(fd.localSubrs) > 0
	size := 0
	for _, op := range fd.private {
		if op.Op == cffOpSubrs {
			if hasSubrs {
				size += 4 // 28 hi lo 19
			}
			continue
		}
		size += len(op.Data)
	}
	b := make([]byte, 0, size)
	for _, op := range fd.private {
		if op.Op == cffOpSubrs {
			if hasSubrs {
				b = appendCFFOp(appendCFFInt2(b, size), op.Op)
			}
			continue
		}
		b = append(b, op.Data...)
	}
	return b
}

// serializeCFF1 writes the subset CFF table. The objects are laid out as
// HarfBuzz' serializer packs them: header, Name INDEX, Top DICT INDEX,
// String INDEX, Global Subrs, charset, FDSelect, FDArray, the Private
// DICT of each Font DICT followed by its local subrs, CharStrings. Offsets
// in DICTs have fixed widths, so the DICT sizes do not depend on them.
// HarfBuzz equivalent: OT::cff1::accelerator_subset_t::serialize in
// hb-subset-cff1.cc
func serializeCFF1(original *ot.CFF, pl *cff1Plan) []byte {
	nameINDEX := buildINDEX([][]byte{[]byte(original.Name)})
	stringData := make([][]byte, len(pl.sidmap.strings))
	for i, s := range pl.sidmap.strings {
		stringData[i] = []byte(s)
	}
	stringINDEX := buildINDEX(stringData)
	globalSubrsINDEX := buildINDEX(pl.globalSubrs)
	charStringsINDEX := buildINDEX(pl.charStrings)

	privates := make([][]byte, len(pl.fds))
	localSubrs := make([][]byte, len(pl.fds))
	l := &cff1Links{
		privateSize: make([]int, len(pl.fds)),
		privateOff:  make([]int, len(pl.fds)),
	}
	for i := range pl.fds {
		privates[i] = pl.privateDictBytes(i)
		l.privateSize[i] = len(privates[i])
		if len(pl.fds[i].localSubrs) > 0 {
			localSubrs[i] = buildINDEX(pl.fds[i].localSubrs)
		}
	}
	cid := pl.fdSelect != nil

	// The sizes of the DICTs do not depend on the offsets in them.
	topDictINDEX := buildINDEX([][]byte{pl.topDictBytes(&original.TopDict, l)})
	var fdArrayINDEX []byte
	if cid {
		fontDicts := make([][]byte, len(pl.fds))
		for i := range pl.fds {
			fontDicts[i] = pl.fontDictBytes(i, l)
		}
		fdArrayINDEX = buildINDEX(fontDicts)
	}

	off := 4 + len(nameINDEX) + len(topDictINDEX) + len(stringINDEX) + len(globalSubrsINDEX)
	if pl.charset != nil {
		l.charset = off
		off += len(pl.charset)
	}
	if cid {
		l.fdSelect = off
		off += len(pl.fdSelect)
		l.fdArray = off
		off += len(fdArrayINDEX)
	}
	for i := range pl.fds {
		l.privateOff[i] = off
		off += len(privates[i]) + len(localSubrs[i])
	}
	l.charStrings = off

	var buf bytes.Buffer
	buf.Grow(off + len(charStringsINDEX))
	buf.Write([]byte{1, 0, 4, 4}) // version 1.0, hdrSize 4, offSize 4 (like HarfBuzz)
	buf.Write(nameINDEX)
	buf.Write(buildINDEX([][]byte{pl.topDictBytes(&original.TopDict, l)}))
	buf.Write(stringINDEX)
	buf.Write(globalSubrsINDEX)
	if pl.charset != nil {
		buf.Write(pl.charset)
	}
	if cid {
		buf.Write(pl.fdSelect)
		fontDicts := make([][]byte, len(pl.fds))
		for i := range pl.fds {
			fontDicts[i] = pl.fontDictBytes(i, l)
		}
		buf.Write(buildINDEX(fontDicts))
	}
	for i := range pl.fds {
		buf.Write(privates[i])
		buf.Write(localSubrs[i])
	}
	buf.Write(charStringsINDEX)
	return buf.Bytes()
}

// planCFF1FDSelect returns the FDSelect of the subset in format 3 and
// the old index of each Font DICT it keeps, in ascending order. A
// padding slot of FlagRetainGIDs keeps the Font DICT of the old glyph
// with its number, like fontTools does. HarfBuzz never writes format 0
// for CFF1 (CFF_SERIALIZE_FDSELECT_0 is not set), and more than 255 Font
// DICTs would need format 4, which CFF1 does not have.
// HarfBuzz equivalent: hb_plan_subset_cff_fdselect and
// hb_serialize_cff_fdselect in hb-subset-cff-common.cc
func planCFF1FDSelect(cff *ot.CFF, numGlyphs int, oldGID func(int) ot.GlyphID) ([]byte, []int, error) {
	type fdRange struct{ first, fd int }
	var ranges []fdRange
	used := make(map[int]bool)
	for gid := 0; gid < numGlyphs; gid++ {
		fd := cff.FDIndex(oldGID(gid))
		if len(ranges) == 0 || ranges[len(ranges)-1].fd != fd {
			ranges = append(ranges, fdRange{gid, fd})
			used[fd] = true
		}
	}
	if len(used) > 0xff {
		return nil, nil, fmt.Errorf("CFF: subset needs %d Font DICTs, FDSelect format 3 holds 255", len(used))
	}
	fdmap := make([]int, 0, len(used))
	for fd := range used {
		if fd >= len(cff.FDArray) {
			return nil, nil, fmt.Errorf("CFF: Font DICT %d of %d", fd, len(cff.FDArray))
		}
		fdmap = append(fdmap, fd)
	}
	sort.Ints(fdmap)
	newFD := make(map[int]int, len(fdmap))
	for i, fd := range fdmap {
		newFD[fd] = i
	}

	b := make([]byte, 0, 1+2+3*len(ranges)+2)
	b = append(b, 3, byte(len(ranges)>>8), byte(len(ranges)))
	for _, r := range ranges {
		b = append(b, byte(r.first>>8), byte(r.first), byte(newFD[r.fd]))
	}
	b = append(b, byte(numGlyphs>>8), byte(numGlyphs))
	return b, fdmap, nil
}

// cffGlyphSID returns the SID (the CID in a CID-keyed font) of glyph gid
// of the original font. A font without a charset uses the predefined
// ISOAdobe charset, where SID equals GID up to 228.
// HarfBuzz equivalent: cff1::accelerator_templ_t::glyph_to_sid
// (the Expert charsets are not ported)
func cffGlyphSID(cff *ot.CFF, gid ot.GlyphID) int {
	if cff.Charset != nil {
		if int(gid) < len(cff.Charset) {
			return int(cff.Charset[gid])
		}
		return 0
	}
	if cff.TopDict.Charset == 0 && gid <= 228 {
		return int(gid)
	}
	return 0
}
