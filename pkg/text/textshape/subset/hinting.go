package subset

import (
	"encoding/binary"
	"strings"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Some legacy fonts have hinting programs that are required for correct
// rendering; dropping them changes glyph advances and outlines. FreeType
// refuses to load these fonts without hinting, and the subsetter keeps
// their hinting even with FlagNoHinting. The lists are from
// src/truetype/ttobjs.c in FreeType.
// HarfBuzz equivalent: hb-subset-hinting.hh (HarfBuzz e4802120b)

// hintDependentFontFamilies are family names (substrings) of fonts that
// need their hinting. A '?' stands for a non-ASCII character.
// HarfBuzz equivalent: hint_dependent_font_families in hb-subset-hinting.hh
var hintDependentFontFamilies = []string{
	"cpop",
	"DFGirl-W6-WIN-BF",
	"DFGothic-EB",
	"DFGyoSho-Lt",
	"DFHei",
	"DFHSGothic-W5",
	"DFHSMincho-W3",
	"DFHSMincho-W7",
	"DFKaiSho-SB",
	"DFKaiShu",
	"DFKai-SB",
	"DFMing",
	"DLC",
	"HuaTianKaiTi?",
	"HuaTianSongTi?",
	"Ming(for ISO10646)",
	"MingLiU",
	"MingMedium",
	"PMingLiU",
	"MingLi43",
}

// hintDependentTableID is the checksum and length of a cvt, fpgm or prep
// table; zero when the font has no such table.
// HarfBuzz equivalent: hint_dependent_table_id_t in hb-subset-hinting.hh
type hintDependentTableID struct {
	checksum, length uint32
}

// hintDependentFontID identifies a font by its cvt, fpgm and prep tables.
// HarfBuzz equivalent: hint_dependent_font_id_t in hb-subset-hinting.hh
type hintDependentFontID struct {
	cvt, fpgm, prep hintDependentTableID
}

// hintDependentFontIDs are the cvt/fpgm/prep identities of fonts that
// FreeType recognizes even without a usable name table.
// HarfBuzz equivalent: hint_dependent_font_ids in hb-subset-hinting.hh
var hintDependentFontIDs = []hintDependentFontID{
	// MingLiU 1995
	{hintDependentTableID{0x05BCF058, 0x000002E4}, hintDependentTableID{0x28233BF1, 0x000087C4}, hintDependentTableID{0xA344A1EA, 0x000001E1}},
	// MingLiU 1996-
	{hintDependentTableID{0x05BCF058, 0x000002E4}, hintDependentTableID{0x28233BF1, 0x000087C4}, hintDependentTableID{0xA344A1EB, 0x000001E1}},
	// DFGothic-EB
	{hintDependentTableID{0x12C3EBB2, 0x00000350}, hintDependentTableID{0xB680EE64, 0x000087A7}, hintDependentTableID{0xCE939563, 0x00000758}},
	// DFGyoSho-Lt
	{hintDependentTableID{0x11E5EAD4, 0x00000350}, hintDependentTableID{0xCE5956E9, 0x0000BC85}, hintDependentTableID{0x8272F416, 0x00000045}},
	// DFHei-Md-HK-BF
	{hintDependentTableID{0x1257EB46, 0x00000350}, hintDependentTableID{0xF699D160, 0x0000715F}, hintDependentTableID{0xD222F568, 0x000003BC}},
	// DFHSGothic-W5
	{hintDependentTableID{0x1262EB4E, 0x00000350}, hintDependentTableID{0xE86A5D64, 0x00007940}, hintDependentTableID{0x7850F729, 0x000005FF}},
	// DFHSMincho-W3
	{hintDependentTableID{0x122DEB0A, 0x00000350}, hintDependentTableID{0x3D16328A, 0x0000859B}, hintDependentTableID{0xA93FC33B, 0x000002CB}},
	// DFHSMincho-W7
	{hintDependentTableID{0x125FEB26, 0x00000350}, hintDependentTableID{0xA5ACC982, 0x00007EE1}, hintDependentTableID{0x90999196, 0x0000041F}},
	// DFKaiShu
	{hintDependentTableID{0x11E5EAD4, 0x00000350}, hintDependentTableID{0x5A30CA3B, 0x00009063}, hintDependentTableID{0x13A42602, 0x0000007E}},
	// DFKaiShu, variant
	{hintDependentTableID{0x11E5EAD4, 0x00000350}, hintDependentTableID{0xA6E78C01, 0x00008998}, hintDependentTableID{0x13A42602, 0x0000007E}},
	// DFKaiShu-Md-HK-BF
	{hintDependentTableID{0x11E5EAD4, 0x00000360}, hintDependentTableID{0x9DB282B2, 0x0000C06E}, hintDependentTableID{0x53E6D7CA, 0x00000082}},
	// DFMing-Bd-HK-BF
	{hintDependentTableID{0x1243EB18, 0x00000350}, hintDependentTableID{0xBA0A8C30, 0x000074AD}, hintDependentTableID{0xF3D83409, 0x0000037B}},
	// DLCLiShu
	{hintDependentTableID{0x07DCF546, 0x00000308}, hintDependentTableID{0x40FE7C90, 0x00008E2A}, hintDependentTableID{0x608174B5, 0x0000007A}},
	// DLCHayBold
	{hintDependentTableID{0xEB891238, 0x00000308}, hintDependentTableID{0xD2E4DCD4, 0x0000676F}, hintDependentTableID{0x8EA5F293, 0x000003B8}},
	// HuaTianKaiTi
	{hintDependentTableID{0xFFFBFFFC, 0x00000008}, hintDependentTableID{0x9C9E48B8, 0x0000BEA2}, hintDependentTableID{0x70020112, 0x00000008}},
	// HuaTianSongTi
	{hintDependentTableID{0xFFFBFFFC, 0x00000008}, hintDependentTableID{0x0A5A0483, 0x00017C39}, hintDependentTableID{0x70020112, 0x00000008}},
	// NEC fadpop7.ttf
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x40C92555, 0x000000E5}, hintDependentTableID{0xA39B58E3, 0x0000117C}},
	// NEC fadrei5.ttf
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x33C41652, 0x000000E5}, hintDependentTableID{0x26D6C52A, 0x00000F6A}},
	// NEC fangot7.ttf
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x6DB1651D, 0x0000019D}, hintDependentTableID{0x6C6E4B03, 0x00002492}},
	// NEC fangyo5.ttf
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x40C92555, 0x000000E5}, hintDependentTableID{0xDE51FAD0, 0x0000117C}},
	// NEC fankyo5.ttf
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x85E47664, 0x000000E5}, hintDependentTableID{0xA6C62831, 0x00001CAA}},
	// NEC fanrgo5.ttf
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x2D891CFD, 0x0000019D}, hintDependentTableID{0xA0604633, 0x00001DE8}},
	// NEC fangot5.ttc
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x40AA774C, 0x000001CB}, hintDependentTableID{0x9B5CAA96, 0x00001F9A}},
	// NEC fanmin3.ttc
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x0D3DE9CB, 0x00000141}, hintDependentTableID{0xD4127766, 0x00002280}},
	// NEC FA-Gothic, 1996
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x4A692698, 0x000001F0}, hintDependentTableID{0x340D4346, 0x00001FCA}},
	// NEC FA-Minchou, 1996
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0xCD34C604, 0x00000166}, hintDependentTableID{0x6CF31046, 0x000022B0}},
	// NEC FA-RoundGothicB, 1996
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0x5DA75315, 0x0000019D}, hintDependentTableID{0x40745A5F, 0x000022E0}},
	// NEC FA-RoundGothicM, 1996
	{hintDependentTableID{0x00000000, 0x00000000}, hintDependentTableID{0xF055FC48, 0x000001C2}, hintDependentTableID{0x3900DED3, 0x00001E18}},
	// MINGLI.TTF, 1992
	{hintDependentTableID{0x00170003, 0x00000060}, hintDependentTableID{0xDBB4306E, 0x000058AA}, hintDependentTableID{0xD643482A, 0x00000035}},
	// DFHei-Bd-WIN-HK-BF
	{hintDependentTableID{0x1269EB58, 0x00000350}, hintDependentTableID{0x5CD5957A, 0x00006A4E}, hintDependentTableID{0xF758323A, 0x00000380}},
	// DFMing-Md-WIN-HK-BF
	{hintDependentTableID{0x122FEB0B, 0x00000350}, hintDependentTableID{0x7F10919A, 0x000070A9}, hintDependentTableID{0x7CD7E7B7, 0x0000025C}},
}

// hintDependentNameRecord returns the offset, length and encoding of the
// name record for nameID that FreeType would use: Windows English, then
// Macintosh English or Roman, then Unicode. ok is false when the font has
// no non-empty record with that name ID. table is the name table, count
// its number of records (checked by the caller).
// HarfBuzz equivalent: _find_hint_dependent_name_record in
// hb-subset-hinting.hh
func hintDependentNameRecord(table []byte, count int, nameID uint16) (offset, length int, utf16, ok bool) {
	const none = -1
	windows, appleEnglish, appleRoman, unicode := none, none, none, none
	windowsIsEnglish := false
	for i := 0; i < count; i++ {
		r := table[6+12*i:]
		platformID := binary.BigEndian.Uint16(r[0:])
		encodingID := binary.BigEndian.Uint16(r[2:])
		languageID := binary.BigEndian.Uint16(r[4:])
		if binary.BigEndian.Uint16(r[6:]) != nameID || binary.BigEndian.Uint16(r[8:]) == 0 {
			continue
		}
		switch platformID {
		case 0, 2:
			unicode = i
		case 1:
			if languageID == 0 {
				appleEnglish = i
			}
			if encodingID == 0 {
				appleRoman = i
			}
		case 3:
			english := languageID&0x3ff == 0x009
			if (windows == none || english) && (encodingID == 0 || encodingID == 1 || encodingID == 10) {
				windows = i
				windowsIsEnglish = english
			}
		}
	}
	apple := appleEnglish
	if apple == none {
		apple = appleRoman
	}
	pick := none
	switch {
	case windows != none && (apple == none || windowsIsEnglish):
		pick, utf16 = windows, true
	case apple != none:
		pick, utf16 = apple, false
	case unicode != none:
		pick, utf16 = unicode, true
	default:
		return 0, 0, false, false
	}
	r := table[6+12*pick:]
	return int(binary.BigEndian.Uint16(r[10:])), int(binary.BigEndian.Uint16(r[8:])), utf16, true
}

// nameMatchesHintDependentFamily reports whether the family name with
// nameID contains one of hintDependentFontFamilies; found is whether the
// font has a record for nameID at all. The name is reduced to ASCII
// (other characters become '?'), and a PDF subset tag (six uppercase
// letters and '+') is skipped.
// HarfBuzz equivalent: _name_matches_hint_dependent_family in
// hb-subset-hinting.hh
func nameMatchesHintDependentFamily(table []byte, nameID uint16) (match, found bool) {
	// HarfBuzz reads the sanitized table: a header or record array that
	// does not fit leaves it empty.
	if len(table) < 6 {
		return false, false
	}
	count := int(binary.BigEndian.Uint16(table[2:]))
	if 6+12*count > len(table) {
		return false, false
	}
	offset, length, utf16, ok := hintDependentNameRecord(table, count, nameID)
	if !ok {
		return false, false
	}
	found = true
	stringOffset := int(binary.BigEndian.Uint16(table[4:]))
	if stringOffset >= len(table) {
		return false, found
	}
	pool := table[stringOffset:]
	if offset >= len(pool) {
		return false, found
	}
	data := pool[offset : offset+min(length, len(pool)-offset)]
	var name []byte
	ascii := func(cp uint32) byte {
		if cp >= 32 && cp <= 127 {
			return byte(cp)
		}
		return '?'
	}
	if utf16 {
		for i := 0; i+1 < len(data); i += 2 {
			cp := uint32(data[i])<<8 | uint32(data[i+1])
			if cp == 0 {
				break
			}
			name = append(name, ascii(cp))
		}
	} else {
		for _, c := range data {
			if c == 0 {
				break
			}
			name = append(name, ascii(uint32(c)))
		}
	}
	family := string(name)
	// PDF subset tags are exactly six uppercase ASCII letters and '+'.
	if len(family) >= 8 && family[6] == '+' {
		tagged := true
		for i := 0; i < 6; i++ {
			if family[i] < 'A' || family[i] > 'Z' {
				tagged = false
				break
			}
		}
		if tagged {
			family = family[7:]
		}
	}
	for _, candidate := range hintDependentFontFamilies {
		if strings.Contains(family, candidate) {
			return true, found
		}
	}
	return false, found
}

// tableChecksum is the OpenType checksum of data; a trailing partial
// word counts with its bytes in the high positions.
// HarfBuzz equivalent: OT::CheckSum::CalcTableChecksum in hb-open-type.hh:351-367
func tableChecksum(data []byte) uint32 {
	var sum uint32
	n := len(data) / 4 * 4
	for i := 0; i < n; i += 4 {
		sum += binary.BigEndian.Uint32(data[i:])
	}
	for i, c := range data[n:] {
		sum += uint32(c) << (24 - 8*i)
	}
	return sum
}

// hintDependentTable returns the identity of table tag of font.
// HarfBuzz equivalent: _table_id in hb-subset-hinting.hh
func hintDependentTable(font *ot.Font, tag ot.Tag) hintDependentTableID {
	data, err := font.TableData(tag)
	if err != nil || len(data) == 0 {
		return hintDependentTableID{}
	}
	return hintDependentTableID{checksum: tableChecksum(data), length: uint32(len(data))}
}

// hasGlyfData reports whether the font has TrueType outlines that
// HarfBuzz' glyf accelerator would use: a known glyf format and a loca
// table with at least one glyph.
// HarfBuzz equivalent: glyf_accelerator_t::has_data and its constructor in
// OT/glyf/glyf.hh:204-270, glyf::has_valid_glyf_format at :36-40
func hasGlyfData(font *ot.Font) bool {
	var indexToLocFormat, glyphDataFormat int16
	if head, err := font.TableData(ot.TagHead); err == nil && len(head) >= 54 {
		indexToLocFormat = int16(binary.BigEndian.Uint16(head[50:]))
		glyphDataFormat = int16(binary.BigEndian.Uint16(head[52:]))
	}
	if indexToLocFormat > 1 || glyphDataFormat > 1 {
		return false
	}
	loca, err := font.TableData(ot.TagLoca)
	if err != nil {
		return false
	}
	entry := 4
	if indexToLocFormat == 0 {
		entry = 2
	}
	numGlyphs := max(1, len(loca)/entry) - 1
	return min(numGlyphs, font.NumGlyphs()) > 0
}

// faceRequiresHinting reports whether font is a TrueType font that needs
// its hinting: its family name (the one FreeType picks) names one of
// hintDependentFontFamilies, or its cvt, fpgm and prep tables match one
// of hintDependentFontIDs.
// HarfBuzz equivalent: _hb_subset_face_requires_hinting_uncached in
// hb-subset-hinting.hh (the face user-data cache is not needed)
func faceRequiresHinting(font *ot.Font) bool {
	if !hasGlyfData(font) {
		return false
	}
	// With the OS/2 WWS bit set the typographic family is preferred;
	// otherwise the WWS family wins over it.
	const (
		nameFontFamily        = 1
		nameTypographicFamily = 16
		nameWWSFamily         = 21
		os2WWS                = 1 << 8
	)
	var fsSelection uint16
	if os2, err := font.TableData(ot.TagOS2); err == nil && len(os2) >= 64 {
		fsSelection = binary.BigEndian.Uint16(os2[62:])
	}
	nameIDs := []uint16{nameWWSFamily, nameTypographicFamily, nameFontFamily}
	if fsSelection&os2WWS != 0 {
		nameIDs = []uint16{nameTypographicFamily, nameFontFamily}
	}
	if table, err := font.TableData(ot.TagName); err == nil {
		for _, id := range nameIDs {
			match, found := nameMatchesHintDependentFamily(table, id)
			if match {
				return true
			}
			// A preferred family name that exists but does not match
			// ends the search.
			if found {
				break
			}
		}
	}
	id := hintDependentFontID{
		cvt:  hintDependentTable(font, ot.TagCvt),
		fpgm: hintDependentTable(font, ot.TagFpgm),
		prep: hintDependentTable(font, ot.TagPrep),
	}
	for _, candidate := range hintDependentFontIDs {
		if id == candidate {
			return true
		}
	}
	return false
}
