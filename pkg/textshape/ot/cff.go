package ot

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// TagCFF is the table tag for CFF data.
var TagCFF = MakeTag('C', 'F', 'F', ' ')

// CFF represents a parsed CFF (Compact Font Format) table.
type CFF struct {
	Name        string
	data        []byte
	Strings     []string  // Custom strings (SID 391+)
	GlobalSubrs [][]byte  // Global subroutines
	CharStrings [][]byte  // Per-glyph CharStrings
	LocalSubrs  [][]byte  // Local subroutines
	Charset     []GlyphID // Glyph ID to SID mapping

	// FDArray holds the Font DICTs of a CID-keyed font, each with its own
	// Private DICT and local subroutines. Empty for a name-keyed font,
	// which keeps them in PrivateDict and LocalSubrs.
	FDArray []FontDict
	// FDSelect holds the Font DICT index of every glyph of a CID-keyed
	// font (formats 0 and 3 expanded), nil for a name-keyed font. Use
	// FDIndex and LocalSubrsFor rather than indexing it directly.
	FDSelect    []byte
	PrivateDict PrivateDict
	TopDict     TopDict
	header      cffHeader

	// CID fonts
	IsCID bool
}

type cffHeader struct {
	major   uint8
	minor   uint8
	hdrSize uint8
	offSize uint8
}

// TopDict contains top-level font dictionary data.
type TopDict struct {
	Version    int // SID
	Notice     int // SID
	FullName   int // SID
	FamilyName int // SID
	Weight     int // SID
	FontBBox   [4]int
	// FontMatrix holds the encoded operands of the FontMatrix operator
	// (12 7) as they appear in the font, nil when the font uses the
	// default [0.001 0 0 0.001 0 0]. A font with 2048 or 4000 units per em
	// needs it, and the operands are real numbers the DICT parser does not
	// decode, so the subsetter copies them verbatim.
	FontMatrix  []byte
	CharStrings int    // Offset to CharStrings INDEX
	Private     [2]int // [size, offset]
	Charset     int    // Offset to Charset
	Encoding    int    // Offset to Encoding

	// CID fonts
	ROS      [3]int // Registry, Ordering, Supplement (SIDs)
	FDArray  int
	FDSelect int
	IsCID    bool

	// Ops holds every operator of the DICT in font order, except charset
	// and Encoding with the value 0 (the predefined defaults). The
	// subsetter copies them and rewrites only offsets and SIDs.
	Ops []DictOp
}

// DictOp is one operator of a DICT together with its operands, as the
// bytes appear in the font.
// HarfBuzz equivalent: op_str_t and cff1_top_dict_val_t in
// hb-cff-interp-common.hh and hb-ot-cff1-table.hh
type DictOp struct {
	Op   int    // operator, 12<<8|b for an escaped one
	Data []byte // operands followed by the operator bytes
	// Args holds the integer operands; a real operand reads as 0.
	Args []int
	// LastArg is the offset of the last operand in Data (for the ROS
	// supplement, which is copied as is).
	LastArg int
}

// parseDictOps splits a DICT into its operators.
// HarfBuzz equivalent: dict_interpreter_t with dict_values_t::add_op
func parseDictOps(data []byte) []DictOp {
	var ops []DictOp
	start, lastArg := 0, 0
	var args []int
	for pos := 0; pos < len(data); {
		b := data[pos]
		if b >= 32 && b <= 254 || b == 28 || b == 29 || b == 30 {
			val, consumed := decodeDictOperand(data[pos:])
			if consumed <= 0 {
				break
			}
			lastArg = pos - start
			args = append(args, val)
			pos += consumed
			continue
		}
		op := int(b)
		pos++
		if b == 12 && pos < len(data) {
			op = 12<<8 | int(data[pos])
			pos++
		}
		ops = append(ops, DictOp{Op: op, Data: data[start:pos], Args: args, LastArg: lastArg})
		start, lastArg, args = pos, 0, nil
	}
	return ops
}

// PrivateDict contains private dictionary data.
type PrivateDict struct {
	BlueValues       []int
	OtherBlues       []int
	FamilyBlues      []int
	FamilyOtherBlues []int
	StemSnapH        []int // Stem snap widths (horizontal)
	StemSnapV        []int // Stem snap widths (vertical)
	StdHW            int
	StdVW            int
	Subrs            int // Offset to Local Subrs (relative to Private DICT)
	DefaultWidthX    int
	NominalWidthX    int
	BlueScale        float64
	BlueShift        int
	BlueFuzz         int

	// Ops holds every operator of the DICT in font order.
	Ops []DictOp
}

// FontDict is one Font DICT of a CID-keyed font.
// HarfBuzz equivalent: cff1_font_dict_values_t in hb-ot-cff1-table.hh
type FontDict struct {
	FontName    int    // SID, -1 when the DICT has no FontName
	Private     [2]int // [size, offset]
	PrivateDict PrivateDict
	LocalSubrs  [][]byte // Local subroutines of this Font DICT
	Ops         []DictOp // every operator of the DICT in font order
}

// ParseCFF parses a CFF table from raw data.
func ParseCFF(data []byte) (*CFF, error) {
	if len(data) < 4 {
		return nil, errors.New("CFF: data too short")
	}

	cff := &CFF{data: data}

	// Parse header
	cff.header.major = data[0]
	cff.header.minor = data[1]
	cff.header.hdrSize = data[2]
	cff.header.offSize = data[3]

	if cff.header.major != 1 {
		return nil, fmt.Errorf("CFF: unsupported version %d.%d", cff.header.major, cff.header.minor)
	}

	offset := int(cff.header.hdrSize)

	// Parse Name INDEX
	names, consumed, err := parseINDEX(data[offset:])
	if err != nil {
		return nil, fmt.Errorf("CFF: parsing Name INDEX: %w", err)
	}
	if len(names) > 0 {
		cff.Name = string(names[0])
	}
	offset += consumed

	// Parse Top DICT INDEX
	topDicts, consumed, err := parseINDEX(data[offset:])
	if err != nil {
		return nil, fmt.Errorf("CFF: parsing Top DICT INDEX: %w", err)
	}
	if len(topDicts) == 0 {
		return nil, errors.New("CFF: no Top DICT found")
	}
	cff.TopDict, err = parseTopDict(topDicts[0])
	if err != nil {
		return nil, fmt.Errorf("CFF: parsing Top DICT: %w", err)
	}
	// HarfBuzz equivalent: cff1_top_dict_opset_t::process_op in
	// hb-ot-cff1-table.hh (charset and Encoding 0 are not recorded)
	for _, op := range parseDictOps(topDicts[0]) {
		if (op.Op == dictCharset || op.Op == dictEncoding) && len(op.Args) > 0 && op.Args[len(op.Args)-1] == 0 {
			continue
		}
		cff.TopDict.Ops = append(cff.TopDict.Ops, op)
	}
	offset += consumed

	// Parse String INDEX
	strings, consumed, err := parseINDEX(data[offset:])
	if err != nil {
		return nil, fmt.Errorf("CFF: parsing String INDEX: %w", err)
	}
	cff.Strings = make([]string, len(strings))
	for i, s := range strings {
		cff.Strings[i] = string(s)
	}
	offset += consumed

	// Parse Global Subrs INDEX
	cff.GlobalSubrs, _, err = parseINDEX(data[offset:])
	if err != nil {
		return nil, fmt.Errorf("CFF: parsing Global Subrs INDEX: %w", err)
	}

	// Parse CharStrings INDEX (at offset specified in Top DICT)
	if cff.TopDict.CharStrings > 0 && cff.TopDict.CharStrings < len(data) {
		cff.CharStrings, _, err = parseINDEX(data[cff.TopDict.CharStrings:])
		if err != nil {
			return nil, fmt.Errorf("CFF: parsing CharStrings INDEX: %w", err)
		}
	}

	// Check if CID font
	cff.IsCID = cff.TopDict.IsCID
	cff.TopDict.IsCID = cff.IsCID

	// Parse Private DICT
	cff.PrivateDict, cff.LocalSubrs, err = parsePrivateAt(data, cff.TopDict.Private)
	if err != nil {
		return nil, err
	}

	// A CID-keyed font keeps a Private DICT and local subrs per Font DICT.
	// HarfBuzz equivalent: cff1::accelerator_templ_t in
	// hb-ot-cff1-table.hh:1114-1191 (a CID font without a valid FDArray
	// or FDSelect fails as a whole)
	if cff.IsCID {
		if err := cff.parseFDs(data); err != nil {
			return nil, err
		}
	}

	// Parse Charset
	if cff.TopDict.Charset > 0 && len(cff.CharStrings) > 0 {
		cff.Charset, err = parseCharset(data, cff.TopDict.Charset, len(cff.CharStrings))
		if err != nil {
			// Use default charset (sequential SIDs)
			cff.Charset = make([]GlyphID, len(cff.CharStrings))
			for i := range cff.Charset {
				cff.Charset[i] = GlyphID(i)
			}
		}
	}

	return cff, nil
}

// parsePrivateAt parses the Private DICT at private ([size, offset] from
// a Top DICT or Font DICT) and the local subrs it points to. The Subrs
// offset is relative to the Private DICT. A missing or unreadable Local
// Subrs INDEX is not an error.
func parsePrivateAt(data []byte, private [2]int) (PrivateDict, [][]byte, error) {
	size, off := private[0], private[1]
	if size <= 0 || off <= 0 || off+size > len(data) {
		return PrivateDict{}, nil, nil
	}
	pd, err := parsePrivateDict(data[off : off+size])
	if err != nil {
		return PrivateDict{}, nil, fmt.Errorf("CFF: parsing Private DICT: %w", err)
	}
	pd.Ops = parseDictOps(data[off : off+size])
	var subrs [][]byte
	if pd.Subrs > 0 && off+pd.Subrs < len(data) {
		if subrs, _, err = parseINDEX(data[off+pd.Subrs:]); err != nil {
			subrs = nil
		}
	}
	return pd, subrs, nil
}

// parseFDs reads the FDArray and FDSelect of a CID-keyed font.
// HarfBuzz equivalent: cff1::accelerator_templ_t in hb-ot-cff1-table.hh:1114-1191
func (c *CFF) parseFDs(data []byte) error {
	td := c.TopDict
	if td.FDArray <= 0 || td.FDArray >= len(data) || td.FDSelect <= 0 || td.FDSelect >= len(data) {
		return errors.New("CFF: CID-keyed font without FDArray or FDSelect")
	}
	fontDicts, _, err := parseINDEX(data[td.FDArray:])
	if err != nil {
		return fmt.Errorf("CFF: parsing FDArray: %w", err)
	}
	c.FDArray = make([]FontDict, len(fontDicts))
	for i, fdData := range fontDicts {
		fd := parseFontDict(fdData)
		if fd.PrivateDict, fd.LocalSubrs, err = parsePrivateAt(data, fd.Private); err != nil {
			return fmt.Errorf("CFF: Font DICT %d: %w", i, err)
		}
		c.FDArray[i] = fd
	}
	c.FDSelect, err = parseFDSelect(data[td.FDSelect:], len(c.CharStrings), len(c.FDArray))
	return err
}

// parseFontDict parses a Font DICT of the FDArray.
// HarfBuzz equivalent: cff1_font_dict_opset_t::process_op in hb-ot-cff1-table.hh
func parseFontDict(data []byte) FontDict {
	fd := FontDict{FontName: -1, Ops: parseDictOps(data)}
	operands := make([]int, 0, 4)
	for pos := 0; pos < len(data); {
		b := data[pos]
		if b >= 32 && b <= 254 || b == 28 || b == 29 || b == 30 {
			val, consumed := decodeDictOperand(data[pos:])
			operands = append(operands, val)
			pos += consumed
			continue
		}
		op := int(b)
		pos++
		if b == 12 && pos < len(data) {
			op = 12<<8 | int(data[pos])
			pos++
		}
		switch op {
		case dictFontName:
			if len(operands) > 0 {
				fd.FontName = operands[len(operands)-1]
			}
		case dictPrivate:
			if len(operands) >= 2 {
				fd.Private[0] = operands[len(operands)-2] // size
				fd.Private[1] = operands[len(operands)-1] // offset
			}
		}
		operands = operands[:0]
	}
	return fd
}

// parseFDSelect reads an FDSelect (format 0 or 3) and returns the Font
// DICT index of each of the numGlyphs glyphs.
// HarfBuzz equivalent: FDSelect0, FDSelect3_4::sanitize and get_fd in
// hb-ot-cff-common.hh:184-330
func parseFDSelect(data []byte, numGlyphs, fdCount int) ([]byte, error) {
	if len(data) < 1 {
		return nil, errors.New("CFF: FDSelect truncated")
	}
	fds := make([]byte, numGlyphs)
	switch data[0] {
	case 0:
		if len(data) < 1+numGlyphs {
			return nil, errors.New("CFF: FDSelect format 0 truncated")
		}
		copy(fds, data[1:1+numGlyphs])
	case 3:
		if len(data) < 3 {
			return nil, errors.New("CFF: FDSelect format 3 truncated")
		}
		nRanges := int(binary.BigEndian.Uint16(data[1:]))
		if nRanges == 0 || len(data) < 3+3*nRanges+2 {
			return nil, errors.New("CFF: FDSelect format 3 truncated")
		}
		first := func(i int) int { return int(binary.BigEndian.Uint16(data[3+3*i:])) }
		sentinel := int(binary.BigEndian.Uint16(data[3+3*nRanges:]))
		if first(0) != 0 || sentinel != numGlyphs {
			return nil, errors.New("CFF: invalid FDSelect format 3")
		}
		for i := 0; i < nRanges; i++ {
			fd := data[3+3*i+2]
			end := sentinel
			if i+1 < nRanges {
				end = first(i + 1)
			}
			if first(i) >= numGlyphs || int(fd) >= fdCount || end <= first(i) {
				return nil, errors.New("CFF: invalid FDSelect format 3 range")
			}
			for g := first(i); g < end; g++ {
				fds[g] = fd
			}
		}
	default:
		return nil, fmt.Errorf("CFF: unsupported FDSelect format %d", data[0])
	}
	return fds, nil
}

// FDIndex returns the Font DICT index of glyph gid, 0 for a name-keyed
// font.
// HarfBuzz equivalent: FDSelect::get_fd in hb-ot-cff-common.hh:317
func (c *CFF) FDIndex(gid GlyphID) int {
	if int(gid) >= len(c.FDSelect) {
		return 0
	}
	return int(c.FDSelect[gid])
}

// LocalSubrsFor returns the local subroutines the CharString of glyph
// gid calls: those of its Font DICT in a CID-keyed font, LocalSubrs
// otherwise. A Font DICT index out of range has none.
// HarfBuzz equivalent: cff1_cs_interp_env_t in hb-cff1-interp-cs.hh:43
// (acc.privateDicts[fd].localSubrs)
func (c *CFF) LocalSubrsFor(gid GlyphID) [][]byte {
	if !c.IsCID {
		return c.LocalSubrs
	}
	fd := c.FDIndex(gid)
	if fd >= len(c.FDArray) {
		return nil
	}
	return c.FDArray[fd].LocalSubrs
}

// parseINDEX parses a CFF INDEX structure.
// Returns the data items and bytes consumed.
func parseINDEX(data []byte) ([][]byte, int, error) {
	return parseIndexN(data, 2)
}

// parseIndexN parses an INDEX whose count field has countSize bytes: 2 in
// CFF, 4 in CFF2.
// HarfBuzz equivalent: CFFIndex<COUNT> in hb-ot-cff-common.hh:73-180
func parseIndexN(data []byte, countSize int) ([][]byte, int, error) {
	if len(data) < countSize {
		return nil, 0, errors.New("INDEX: data too short")
	}

	count := readOffset(data, countSize)
	if count == 0 {
		return nil, countSize, nil
	}

	if len(data) < countSize+1 {
		return nil, 0, errors.New("INDEX: data too short for offSize")
	}
	offSize := int(data[countSize])
	if offSize < 1 || offSize > 4 {
		return nil, 0, fmt.Errorf("INDEX: invalid offSize %d", offSize)
	}

	// Header: count, offSize and (count+1) offsets
	if count >= (len(data)-countSize-1)/offSize {
		return nil, 0, errors.New("INDEX: data too short for offsets")
	}
	headerSize := countSize + 1 + (count+1)*offSize

	// Read offsets
	offsets := make([]int, count+1)
	for i := 0; i <= count; i++ {
		off := countSize + 1 + i*offSize
		offsets[i] = readOffset(data[off:], offSize)
	}

	// Calculate total size
	dataStart := headerSize
	dataEnd := dataStart + offsets[count] - 1
	if dataEnd > len(data) {
		return nil, 0, errors.New("INDEX: data extends beyond buffer")
	}

	// Extract items
	items := make([][]byte, count)
	for i := 0; i < count; i++ {
		start := dataStart + offsets[i] - 1
		end := dataStart + offsets[i+1] - 1
		if start < 0 || end > len(data) || start > end {
			return nil, 0, fmt.Errorf("INDEX: invalid item bounds [%d:%d]", start, end)
		}
		items[i] = data[start:end]
	}

	return items, dataEnd, nil
}

func readOffset(data []byte, size int) int {
	switch size {
	case 1:
		return int(data[0])
	case 2:
		return int(binary.BigEndian.Uint16(data))
	case 3:
		return int(data[0])<<16 | int(data[1])<<8 | int(data[2])
	case 4:
		return int(binary.BigEndian.Uint32(data))
	}
	return 0
}

// parseTopDict parses a Top DICT.
func parseTopDict(data []byte) (TopDict, error) {
	dict := TopDict{
		Charset:  0, // Default charset
		Encoding: 0, // Default encoding
	}

	operands := make([]int, 0, 16)
	operandStart := -1
	pos := 0

	for pos < len(data) {
		b := data[pos]

		// Operand
		if b >= 32 && b <= 254 || b == 28 || b == 29 || b == 30 {
			if operandStart < 0 {
				operandStart = pos
			}
			val, consumed := decodeDictOperand(data[pos:])
			operands = append(operands, val)
			pos += consumed
			continue
		}

		// Operator
		operandEnd := pos
		op := int(b)
		pos++
		if b == 12 && pos < len(data) {
			op = 12<<8 | int(data[pos])
			pos++
		}

		switch op {
		case dictFontMatrix:
			if len(operands) == 6 && operandEnd <= len(data) {
				dict.FontMatrix = append([]byte(nil), data[operandStart:operandEnd]...)
			}
		case dictVersion:
			if len(operands) > 0 {
				dict.Version = operands[len(operands)-1]
			}
		case dictNotice:
			if len(operands) > 0 {
				dict.Notice = operands[len(operands)-1]
			}
		case dictFullName:
			if len(operands) > 0 {
				dict.FullName = operands[len(operands)-1]
			}
		case dictFamilyName:
			if len(operands) > 0 {
				dict.FamilyName = operands[len(operands)-1]
			}
		case dictWeight:
			if len(operands) > 0 {
				dict.Weight = operands[len(operands)-1]
			}
		case dictFontBBox:
			if len(operands) >= 4 {
				copy(dict.FontBBox[:], operands[len(operands)-4:])
			}
		case dictCharset:
			if len(operands) > 0 {
				dict.Charset = operands[len(operands)-1]
			}
		case dictEncoding:
			if len(operands) > 0 {
				dict.Encoding = operands[len(operands)-1]
			}
		case dictCharStrings:
			if len(operands) > 0 {
				dict.CharStrings = operands[len(operands)-1]
			}
		case dictPrivate:
			if len(operands) >= 2 {
				dict.Private[0] = operands[len(operands)-2] // size
				dict.Private[1] = operands[len(operands)-1] // offset
			}
		case dictROS:
			if len(operands) >= 3 {
				dict.ROS[0] = operands[len(operands)-3]
				dict.ROS[1] = operands[len(operands)-2]
				dict.ROS[2] = operands[len(operands)-1]
				dict.IsCID = true
			}
		case dictFDArray:
			if len(operands) > 0 {
				dict.FDArray = operands[len(operands)-1]
			}
		case dictFDSelect:
			if len(operands) > 0 {
				dict.FDSelect = operands[len(operands)-1]
			}
		}

		operands = operands[:0]
		operandStart = -1
	}

	return dict, nil
}

// parsePrivateDict parses a Private DICT.
func parsePrivateDict(data []byte) (PrivateDict, error) {
	dict := PrivateDict{
		BlueScale: 0.039625, // Default
		BlueShift: 7,        // Default
		BlueFuzz:  1,        // Default
	}

	operands := make([]int, 0, 16)
	pos := 0

	for pos < len(data) {
		b := data[pos]

		// Operand
		if b >= 32 && b <= 254 || b == 28 || b == 29 || b == 30 {
			val, consumed := decodeDictOperand(data[pos:])
			operands = append(operands, val)
			pos += consumed
			continue
		}

		// Operator
		op := int(b)
		pos++
		if b == 12 && pos < len(data) {
			op = 12<<8 | int(data[pos])
			pos++
		}

		switch op {
		case dictBlueValues:
			dict.BlueValues = append([]int{}, operands...)
		case dictOtherBlues:
			dict.OtherBlues = append([]int{}, operands...)
		case dictFamilyBlues:
			dict.FamilyBlues = append([]int{}, operands...)
		case dictFamilyOtherBlues:
			dict.FamilyOtherBlues = append([]int{}, operands...)
		case dictStdHW:
			if len(operands) > 0 {
				dict.StdHW = operands[len(operands)-1]
			}
		case dictStdVW:
			if len(operands) > 0 {
				dict.StdVW = operands[len(operands)-1]
			}
		case dictSubrs:
			if len(operands) > 0 {
				dict.Subrs = operands[len(operands)-1]
			}
		case dictDefaultWidthX:
			if len(operands) > 0 {
				dict.DefaultWidthX = operands[len(operands)-1]
			}
		case dictNominalWidthX:
			if len(operands) > 0 {
				dict.NominalWidthX = operands[len(operands)-1]
			}
		case dictBlueShift:
			if len(operands) > 0 {
				dict.BlueShift = operands[len(operands)-1]
			}
		case dictBlueFuzz:
			if len(operands) > 0 {
				dict.BlueFuzz = operands[len(operands)-1]
			}
		case dictStemSnapH:
			dict.StemSnapH = append([]int{}, operands...)
		case dictStemSnapV:
			dict.StemSnapV = append([]int{}, operands...)
		}

		operands = operands[:0]
	}

	return dict, nil
}

// decodeDictOperand decodes a single DICT operand.
// Returns the value and bytes consumed.
func decodeDictOperand(data []byte) (int, int) {
	if len(data) == 0 {
		return 0, 0
	}

	b0 := data[0]

	// 1-byte integer
	if b0 >= 32 && b0 <= 246 {
		return int(b0) - 139, 1
	}

	// 2-byte positive integer
	if b0 >= 247 && b0 <= 250 {
		if len(data) < 2 {
			return 0, 1
		}
		return (int(b0)-247)*256 + int(data[1]) + 108, 2
	}

	// 2-byte negative integer
	if b0 >= 251 && b0 <= 254 {
		if len(data) < 2 {
			return 0, 1
		}
		return -(int(b0)-251)*256 - int(data[1]) - 108, 2
	}

	// 3-byte integer (operator 28)
	if b0 == 28 {
		if len(data) < 3 {
			return 0, 1
		}
		v := int(int16(binary.BigEndian.Uint16(data[1:3])))
		return v, 3
	}

	// 5-byte integer (operator 29)
	if b0 == 29 {
		if len(data) < 5 {
			return 0, 1
		}
		v := int(int32(binary.BigEndian.Uint32(data[1:5])))
		return v, 5
	}

	// Real number (operator 30) - skip for simplicity, return 0
	if b0 == 30 {
		// Find end of BCD sequence (nibble 0xf)
		pos := 1
		for pos < len(data) {
			b := data[pos]
			if b&0x0f == 0x0f || b>>4 == 0x0f {
				break
			}
			pos++
		}
		return 0, pos + 1
	}

	return 0, 1
}

// parseCharset parses the charset table.
func parseCharset(data []byte, offset int, numGlyphs int) ([]GlyphID, error) {
	if offset >= len(data) {
		return nil, errors.New("charset offset out of bounds")
	}

	// Predefined charsets
	if offset == 0 {
		// ISOAdobe charset
		charset := make([]GlyphID, numGlyphs)
		for i := range charset {
			charset[i] = GlyphID(i)
		}
		return charset, nil
	}
	if offset == 1 {
		// Expert charset
		charset := make([]GlyphID, numGlyphs)
		for i := range charset {
			charset[i] = GlyphID(i)
		}
		return charset, nil
	}
	if offset == 2 {
		// ExpertSubset charset
		charset := make([]GlyphID, numGlyphs)
		for i := range charset {
			charset[i] = GlyphID(i)
		}
		return charset, nil
	}

	format := data[offset]
	charset := make([]GlyphID, numGlyphs)
	charset[0] = 0 // .notdef

	pos := offset + 1
	gid := 1

	switch format {
	case 0:
		// Format 0: array of SIDs
		for gid < numGlyphs && pos+1 < len(data) {
			sid := binary.BigEndian.Uint16(data[pos:])
			charset[gid] = GlyphID(sid)
			gid++
			pos += 2
		}
	case 1:
		// Format 1: ranges with 1-byte count
		for gid < numGlyphs && pos+2 < len(data) {
			first := int(binary.BigEndian.Uint16(data[pos:]))
			nLeft := int(data[pos+2])
			for i := 0; i <= nLeft && gid < numGlyphs; i++ {
				charset[gid] = GlyphID(first + i)
				gid++
			}
			pos += 3
		}
	case 2:
		// Format 2: ranges with 2-byte count
		for gid < numGlyphs && pos+3 < len(data) {
			first := int(binary.BigEndian.Uint16(data[pos:]))
			nLeft := int(binary.BigEndian.Uint16(data[pos+2:]))
			for i := 0; i <= nLeft && gid < numGlyphs; i++ {
				charset[gid] = GlyphID(first + i)
				gid++
			}
			pos += 4
		}
	}

	return charset, nil
}

// NumGlyphs returns the number of glyphs in the CFF font.
func (c *CFF) NumGlyphs() int {
	return len(c.CharStrings)
}

// GetString returns the string for a given SID.
func (c *CFF) GetString(sid int) string {
	if sid < cffStdStringCount {
		return getStdString(sid)
	}
	idx := sid - cffStdStringCount
	if idx >= 0 && idx < len(c.Strings) {
		return c.Strings[idx]
	}
	return ""
}

// getStdString returns the CFF Standard String for a given SID (0-390).
// HarfBuzz equivalent: cff1_std_strings() in hb-ot-cff1-std-str.hh
func getStdString(sid int) string {
	if sid >= 0 && sid < len(cffStdStrings) {
		return cffStdStrings[sid]
	}
	return fmt.Sprintf("sid%d", sid)
}

// GetGlyphName returns the glyph name for a given glyph ID.
// Returns empty string if the glyph has no name (CID fonts or invalid glyph).
// HarfBuzz equivalent: hb_ot_cff1_table_t::get_glyph_name() in hb-ot-cff1-table.hh:1379-1406
func (c *CFF) GetGlyphName(glyph GlyphID) string {
	// CID fonts have no glyph names
	if c.IsCID {
		return ""
	}

	// Check glyph range
	if int(glyph) >= len(c.Charset) {
		return ""
	}

	// Get SID from charset
	// Note: Charset is typed as []GlyphID but actually contains SIDs
	sid := int(c.Charset[glyph])

	// Get string for SID
	if sid < cffStdStringCount {
		return getStdString(sid)
	}

	idx := sid - cffStdStringCount
	if idx >= 0 && idx < len(c.Strings) {
		return c.Strings[idx]
	}

	return ""
}

// GetGlyphFromName returns the glyph ID for a given glyph name.
// Returns (0, false) if the name cannot be found.
// HarfBuzz equivalent: hb_ot_cff1_table_t::get_glyph_from_name() in hb-ot-cff1-table.hh:1408-1464
func (c *CFF) GetGlyphFromName(name string) (GlyphID, bool) {
	// CID fonts have no glyph names
	if c.IsCID {
		return 0, false
	}

	if name == "" {
		return 0, false
	}

	// Linear search through all glyphs
	// HarfBuzz does binary search on a sorted array, but for simplicity
	// we do linear search. Can be optimized later with caching if needed.
	for gid := 0; gid < len(c.Charset); gid++ {
		sid := int(c.Charset[gid])

		// Get string for this SID
		var str string
		if sid < cffStdStringCount {
			str = getStdString(sid)
		} else {
			idx := sid - cffStdStringCount
			if idx >= 0 && idx < len(c.Strings) {
				str = c.Strings[idx]
			}
		}

		if str == name {
			return GlyphID(gid), true
		}
	}

	return 0, false
}
