package pdf

import (
	"crypto/md5"
	"fmt"
	"io"
	"maps"
	"math"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
	"github.com/dihedron/galley/pkg/text/textshape/subset"
)

// Face represents a font structure with no specific size. To get the dimensions
// of a font, you need to create a Font object with a given size.
type Face struct {
	Shaper            *ot.Shaper
	usedChar          map[int]bool
	glyphComponents   map[int]string // old GID -> source runes (for ToUnicode of ligatures)
	fontobject        *Object
	pw                *PDF
	face              *ot.Face
	glyphMap          map[ot.GlyphID]ot.GlyphID // old GID -> new GID (set after subsetting)
	variationSettings map[string]float64        // axis tag -> value for variable fonts
	Filename          string
	PostscriptName    string
	FaceID            int
	Scale             float64
	UnitsPerEM        int32
}

// RegisterChars marks the codepoints as used on the page. For font subsetting.
//
// Deprecated: use RegisterCodepoints instead.
func (face *Face) RegisterChars(codepoints []int) {
	face.RegisterCodepoints(codepoints)
}

// RegisterChar marks the codepoint as used on the page. For font subsetting.
//
// Deprecated: use RegisterCodepoint instead.
func (face *Face) RegisterChar(codepoint int) {
	face.RegisterCodepoint(codepoint)
}

// RegisterCodepoints marks the codepoints as used on the page. For font subsetting.
func (face *Face) RegisterCodepoints(codepoints []int) {
	face.usedChar[0] = true
	for _, v := range codepoints {
		face.usedChar[v] = true
	}
}

// RegisterCodepoint marks the codepoint as used on the page. For font subsetting.
func (face *Face) RegisterCodepoint(codepoint int) {
	face.usedChar[0] = true
	face.usedChar[codepoint] = true
}

// RegisterGlyph marks the glyph as used on the page and records the source
// runes the glyph came from. The components string allows the ToUnicode CMap
// to recover the original text for glyphs without a direct cmap entry (typical
// for OpenType ligatures like fi/fl), so copy-paste yields the original
// characters instead of U+FFFD.
func (face *Face) RegisterGlyph(glyphID int, components string) {
	face.usedChar[0] = true
	face.usedChar[glyphID] = true
	// Never record components for .notdef: every character the font lacks
	// shapes to glyph 0, so a last-write-wins entry here would make the
	// ToUnicode CMap extract all of them as whichever character was
	// registered last. Without components, CID 0 maps to U+FFFD.
	if components != "" && glyphID != 0 {
		face.glyphComponents[glyphID] = components
	}
}

func fillFaceObject(otFace *ot.Face, pw *PDF) (*Face, error) {
	shaper, err := ot.NewShaper(otFace.Font)
	if err != nil {
		return nil, err
	}

	face := Face{
		FaceID:          pw.nextID(),
		UnitsPerEM:      int32(otFace.Upem()),
		Shaper:          shaper,
		PostscriptName:  otFace.PostscriptName(),
		usedChar:        make(map[int]bool),
		glyphComponents: make(map[int]string),
		Scale:           1.0,
		face:            otFace,
	}

	return &face, nil
}

// NewFaceFromData returns a Face object which is a representation of a font file.
//
// A font file is input from outside, and the font parser (textshape) does not
// check every table offset against the file size: a damaged or hostile font
// would panic with an index out of range. NewFaceFromData turns that into an
// error. (A stack overflow cannot be caught; the parser does not recurse on
// file data.)
func (pw *PDF) NewFaceFromData(data []byte, idx int) (f *Face, err error) {
	defer func() {
		if r := recover(); r != nil {
			f, err = nil, fmt.Errorf("font file is damaged: %v", r)
		}
	}()
	font, err := ot.ParseFont(data, idx)
	if err != nil {
		return nil, err
	}
	otFace, err := ot.NewFace(font)
	if err != nil {
		return nil, err
	}
	f, err = fillFaceObject(otFace, pw)
	if err != nil {
		return nil, err
	}
	f.Filename = "(embedded)"
	f.pw = pw
	f.fontobject = pw.NewObject()
	return f, nil
}

// LoadFace loads a font from the disc. The index specifies the sub font to be loaded.
func (pw *PDF) LoadFace(filename string, idx int) (*Face, error) {
	r, err := os.Open(filename)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	Logger.Info("Load font", "filename", filename)
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	font, err := ot.ParseFont(data, idx)
	if err != nil {
		return nil, err
	}
	otFace, err := ot.NewFace(font)
	if err != nil {
		return nil, err
	}
	f, err := fillFaceObject(otFace, pw)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filename, err)
	}
	f.pw = pw
	f.fontobject = pw.NewObject()
	f.Filename = filename
	return f, nil
}

// InternalName returns a PDF usable name such as /F1
func (face *Face) InternalName() string {
	return fmt.Sprintf("/F%d", face.FaceID)
}

// Codepoint tries to find the code point for r. If none found, 0 is returned.
func (face *Face) Codepoint(r rune) int {
	cmap := face.face.Cmap()
	if cmap == nil {
		return 0
	}
	if gid, ok := cmap.Lookup(ot.Codepoint(r)); ok {
		return int(gid)
	}
	return 0
}

// Codepoints returns the internal code points for the runes.
func (face *Face) Codepoints(runes []rune) []int {
	cmap := face.face.Cmap()
	if cmap == nil {
		return nil
	}
	ret := make([]int, 0, len(runes))
	for _, r := range runes {
		if gid, ok := cmap.Lookup(ot.Codepoint(r)); ok {
			ret = append(ret, int(gid))
		}
	}
	return ret
}

// AdvanceWidth returns the advance width of the glyph with the given ID
// in PDF text space units (1/1000 of text space, scaled by face.Scale).
func (face *Face) AdvanceWidth(glyphID int) float64 {
	adv := face.HorizontalAdvance(ot.GlyphID(glyphID))
	return float64(adv) / float64(face.UnitsPerEM) * face.Scale
}

// HorizontalAdvance returns the advance width of the glyph in font units
// at the face's variation settings, the advance the shaper gives the glyph
// and the width the PDF declares for it. Without variation settings it is
// the advance of the hmtx table.
// HarfBuzz equivalent: hb_ot_get_glyph_h_advances in hb-ot-font.cc:382-470
// (a font with coordinates, unscaled)
func (face *Face) HorizontalAdvance(glyphID ot.GlyphID) float32 {
	if len(face.variationSettings) > 0 && face.Shaper != nil {
		return float32(face.Shaper.GetGlyphHAdvanceVar(glyphID))
	}
	return face.face.HorizontalAdvance(glyphID)
}

// SetVariationSettings sets the axis values (tag -> value in design units,
// such as "wght" -> 700) of a variable font. The face is then this
// instance: the shaper shapes with these values, HorizontalAdvance returns
// its advances, and the font is embedded as this instance, with the axes
// without a value at their default. Use a separate face for each set of
// values.
func (face *Face) SetVariationSettings(variations map[string]float64) {
	face.variationSettings = variations
	if face.Shaper == nil {
		return
	}
	vars := make([]ot.Variation, 0, len(variations))
	for _, tag := range slices.Sorted(maps.Keys(variations)) {
		vars = append(vars, ot.Variation{Tag: axisTag(tag), Value: float32(variations[tag])})
	}
	face.Shaper.SetVariations(vars)
}

// VariationSettings returns the axis values set with SetVariationSettings.
func (face *Face) VariationSettings() map[string]float64 {
	return face.variationSettings
}

// axisTag converts an axis tag string such as "wght" to a tag, padded with
// spaces like hb_tag_from_string.
func axisTag(s string) ot.Tag {
	var b [4]byte
	for i := range b {
		b[i] = ' '
		if i < len(s) {
			b[i] = s[i]
		}
	}
	return ot.MakeTag(b[0], b[1], b[2], b[3])
}

// OTFace returns the underlying ot.Face for direct access.
func (face *Face) OTFace() *ot.Face {
	return face.face
}

// MapGlyph maps an old glyph ID to the new glyph ID after compact subsetting.
// Only useful after calling CompactSubset().
// If compact subsetting is not used, returns the original ID unchanged.
func (face *Face) MapGlyph(oldGID int) int {
	if face.glyphMap == nil {
		return oldGID
	}
	if newGID, ok := face.glyphMap[ot.GlyphID(oldGID)]; ok {
		return int(newGID)
	}
	return oldGID
}

// CompactSubset enables compact glyph mapping for smaller font files.
// When called, glyph IDs are renumbered (0, 1, 2, ...) instead of keeping
// the original positions. Use MapGlyph() to convert old GIDs to new GIDs
// when writing content streams.
// Must be called after RegisterCodepoints() and before creating content streams.
func (face *Face) CompactSubset() error {
	if face.glyphMap != nil {
		return nil // already prepared
	}

	// Collect glyphs to subset (old GIDs). Sort so the resulting
	// subset plan (and hence the new GID assignments in glyphMap) is
	// reproducible across runs — Go map iteration is intentionally
	// randomised.
	oldGlyphs := make([]ot.GlyphID, 0, len(face.usedChar))
	for g := range face.usedChar {
		oldGlyphs = append(oldGlyphs, ot.GlyphID(g))
	}
	slices.Sort(oldGlyphs)

	// Create plan and get glyph map. The input is the one finish uses,
	// pinned axes included, so the map fits the embedded subset.
	input := face.subsetInput(oldGlyphs)
	plan, err := subset.CreatePlan(face.face.Font, input)
	if err != nil {
		return err
	}

	face.glyphMap = plan.GlyphMap()
	return nil
}

// --- PDF formatting helpers ---

// subsetTag generates a 6-character subset tag.
// It hashes the glyph IDs and variation settings to ensure unique tags
// for different subsets of the same font with different variations.
func subsetTag(glyphs []ot.GlyphID, variations map[string]float64) string {
	sorted := make([]ot.GlyphID, len(glyphs))
	copy(sorted, glyphs)
	slices.Sort(sorted)

	data := make([]byte, len(sorted)*2)
	for i, g := range sorted {
		data[i*2] = byte((g >> 8) & 0xff)
		data[i*2+1] = byte(g & 0xff)
	}

	// Include variation settings in the hash for unique tags per variation
	if len(variations) > 0 {
		keys := make([]string, 0, len(variations))
		for k := range variations {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			data = append(data, fmt.Appendf(nil, "%s:%.2f", k, variations[k])...)
		}
	}

	sum := md5.Sum(data)
	ret := make([]rune, 6)
	for i := range 6 {
		ret[i] = rune(sum[2*i]+sum[2*i+1])%26 + 'A'
	}
	return string(ret)
}

// fontNamePDF returns the PDF font name with subset tag.
func fontNamePDF(f *ot.Face, tag string) string {
	psName := f.PostscriptName()
	if psName == "" {
		psName = "Unknown"
	}
	if tag != "" {
		return fmt.Sprintf("/%s+%s", tag, psName)
	}
	return "/" + psName
}

// bboxPDF returns the font bounding box as PDF string.
func bboxPDF(f *ot.Face) string {
	xMin, yMin, xMax, yMax := f.BBox()
	return fmt.Sprintf("[%d %d %d %d]", glyphSpace(f, xMin), glyphSpace(f, yMin), glyphSpace(f, xMax), glyphSpace(f, yMax))
}

// glyphSpace converts a value in font units to glyph space, 1/1000 of the em,
// which the font descriptor's metrics are in (PDF 32000-1 §9.8.1).
func glyphSpace(f *ot.Face, v int16) int {
	upem := f.Upem()
	if upem == 0 || upem == 1000 {
		return int(v)
	}
	return int(math.Round(float64(v) * 1000 / float64(upem)))
}

// flagsPDF returns the PDF font flags.
func flagsPDF(f *ot.Face) int {
	flags := 32 // Nonsymbolic (bit 6) — required for non-symbol fonts
	if f.IsFixedPitch() {
		flags |= 1 // FixedPitch (bit 1)
	}
	if f.IsItalic() {
		flags |= 64 // Italic (bit 7)
	}
	return flags
}

// stemVPDF estimates StemV based on weight.
func stemVPDF(f *ot.Face) int {
	weight := f.WeightClass()
	if weight >= 700 {
		return 140
	} else if weight >= 500 {
		return 100
	}
	return 80
}

// widthsPDF returns PDF width array for glyphs.
// newGlyphs contains the new (post-subset) glyph IDs.
// reverseMap maps new GID -> old GID for looking up widths in the original font.
func widthsPDF(face *Face, newGlyphs []ot.GlyphID, reverseMap map[ot.GlyphID]ot.GlyphID) string {
	if len(newGlyphs) == 0 {
		return "[]"
	}

	// PDF widths are in 1/1000 of text space for every font format, so
	// scale from the font's units per em. CFF fonts usually have 1000, but
	// not always: a CFF font with 4000 units per em would otherwise advance
	// four times too far.
	scale := float64(face.face.Upem()) / 1000.0

	// The widths of the instance, which the shaper gave the glyphs and the
	// content stream relies on, not those of the instanced font program:
	// hb-subset can round the coordinates of an instance differently.
	getWd := func(newGID ot.GlyphID) string {
		oldGID := reverseMap[newGID]
		advance := face.HorizontalAdvance(oldGID)
		return strconv.FormatFloat(float64(advance)/scale, 'f', -1, 64)
	}

	// Sort glyphs for consistent output
	sorted := make([]ot.GlyphID, len(newGlyphs))
	copy(sorted, newGlyphs)
	slices.Sort(sorted)

	var b strings.Builder
	b.WriteString("[")
	c := 0
	for c < len(sorted) {
		cp := sorted[c]
		writeInt(&b, int(cp))
		b.WriteByte('[')
		b.WriteString(getWd(cp))
		c++
		for c < len(sorted) && sorted[c] == cp+1 {
			cp++
			b.WriteByte(' ')
			b.WriteString(getWd(cp))
			c++
		}
		b.WriteString("]")
	}
	b.WriteString("]")
	return b.String()
}

// cmapPDF returns PDF ToUnicode CMap for glyphs.
// newGlyphs contains the new (post-subset) glyph IDs.
// reverseMap maps new GID -> old GID for looking up Unicode in the original font.
// components maps old GID -> source runes recorded at shape time, used to
// recover the original text for glyphs without a direct cmap entry (e.g.
// fi/fl ligatures produced by OpenType substitution).
func cmapPDF(f *ot.Face, newGlyphs []ot.GlyphID, reverseMap map[ot.GlyphID]ot.GlyphID, components map[int]string) string {
	if len(newGlyphs) == 0 {
		return ""
	}

	// Build old glyph to unicode mapping from original font
	var glyphToUnicode map[ot.GlyphID]rune
	if cmap := f.Cmap(); cmap != nil {
		glyphToUnicode = cmap.CollectReverseMapping()
	} else {
		glyphToUnicode = make(map[ot.GlyphID]rune)
	}

	var b strings.Builder
	// The codespacerange declares the code structure (2-byte codes), not the
	// set of used codes, so declare the full Identity-H space. A range
	// derived from the highest used CID excluded the always-present CID 0
	// bfchar entry and would overflow uint16 for glyph ID 65535.
	b.WriteString(`/CIDInit /ProcSet findresource begin
12 dict begin
begincmap
/CIDSystemInfo << /Registry (Adobe)/Ordering (UCS)/Supplement 0>> def
/CMapName /Adobe-Identity-UCS def /CMapType 2 def
1 begincodespacerange
<0000><FFFF>
endcodespacerange
`)
	writeInt(&b, len(newGlyphs))
	b.WriteString(" beginbfchar\n")
	for _, newGID := range newGlyphs {
		oldGID := reverseMap[newGID]
		b.WriteByte('<')
		writeHex4Upper(&b, uint16(newGID))
		b.WriteString("><")
		if src, ok := components[int(oldGID)]; ok && src != "" {
			// Components recorded at shape time — emit the full UTF-16BE
			// sequence so ligatures and multi-rune clusters round-trip.
			writeUTF16BEHex(&b, src)
		} else if r := glyphToUnicode[oldGID]; r != 0 {
			writeUTF16BEHex(&b, string(r))
		} else {
			writeHex4Upper(&b, 0xFFFD)
		}
		b.WriteString(">\n")
	}
	b.WriteString(`endbfchar
endcmap CMapName currentdict /CMap defineresource pop end end`)
	return b.String()
}

// writeUTF16BEHex appends the UTF-16BE hex encoding of s to b. Runes outside
// the BMP are emitted as surrogate pairs. The PDF ToUnicode bfchar entry
// expects this encoding for multi-codepoint mappings (PDF 1.7 §9.10.3).
func writeUTF16BEHex(b *strings.Builder, s string) {
	for _, r := range s {
		if r <= 0xFFFF {
			writeHex4Upper(b, uint16(r))
		} else {
			r -= 0x10000
			hi := uint16(0xD800 + (r >> 10))
			lo := uint16(0xDC00 + (r & 0x3FF))
			writeHex4Upper(b, hi)
			writeHex4Upper(b, lo)
		}
	}
}

// finish writes the font file to the PDF.
func (face *Face) finish() error {
	var err error
	pdfwriter := face.pw
	Logger.Info("Write font to PDF", "filename", face.Filename, "psname", face.PostscriptName)

	// Collect glyphs to subset (old GIDs). Sort so subset.CreatePlan
	// sees the same order across runs; Go map iteration is randomised.
	oldGlyphs := make([]ot.GlyphID, 0, len(face.usedChar))
	for g := range face.usedChar {
		oldGlyphs = append(oldGlyphs, ot.GlyphID(g))
	}
	slices.Sort(oldGlyphs)

	// Check if CompactSubset was called
	// If not, use FlagRetainGIDs so old GIDs in content streams still work
	useCompactMapping := face.glyphMap != nil

	if len(face.variationSettings) > 0 {
		Logger.Debug("Applying variation settings for instancing", "variations", face.variationSettings)
	}
	input := face.subsetInput(oldGlyphs)
	if !useCompactMapping {
		input.Flags |= subset.FlagRetainGIDs
	}

	// Subset the font.
	plan, err := subset.CreatePlan(face.face.Font, input)
	if err != nil {
		return err
	}
	subsetData, err := plan.Execute()
	if err != nil {
		return err
	}

	// Build glyph list and reverse map for PDF tables
	var newGlyphs []ot.GlyphID
	var reverseMap map[ot.GlyphID]ot.GlyphID

	if useCompactMapping {
		// Use the pre-computed glyph map from CompactSubset. Sort the
		// new-GID slice so the downstream PDF tables (widthsPDF —
		// already re-sorts but starts from this same slice — and
		// cmapPDF — does NOT re-sort) emit their entries in a
		// reproducible order. Go map iteration would otherwise scramble
		// the ToUnicode CMap layout between runs.
		newGlyphs = make([]ot.GlyphID, 0, len(face.glyphMap))
		reverseMap = make(map[ot.GlyphID]ot.GlyphID)
		for oldGID, newGID := range face.glyphMap {
			newGlyphs = append(newGlyphs, newGID)
			reverseMap[newGID] = oldGID
		}
		slices.Sort(newGlyphs)
	} else {
		// With FlagRetainGIDs, old GID == new GID (identity mapping)
		newGlyphs = oldGlyphs
		reverseMap = make(map[ot.GlyphID]ot.GlyphID)
		for _, gid := range oldGlyphs {
			reverseMap[gid] = gid
		}
	}

	// Generate subset tag using old GIDs and variations for consistency
	tag := subsetTag(oldGlyphs, face.variationSettings)

	fontstream := pdfwriter.NewObject()

	isCFF := face.face.IsCFF()

	if isCFF {
		// For CFF fonts, PDF needs only the raw CFF table data,
		// not the full SFNT/OTF file. A CFF2 font has been downgraded
		// to CFF above.
		subsetFont, err := ot.ParseFont(subsetData, 0)
		if err != nil {
			return fmt.Errorf("failed to parse subset font: %w", err)
		}
		cffData, err := subsetFont.TableData(ot.TagCFF)
		if err != nil {
			return fmt.Errorf("failed to get CFF table from subset: %w", err)
		}
		fontstream.Data.Write(cffData)
	} else {
		// For TrueType fonts, PDF needs the full SFNT file
		fontstream.Data.Write(subsetData)
	}
	// PDF 1.7 §9.9 (Table 127): Length1 is the uncompressed length of
	// the embedded font program. It is only specified for /FontFile
	// (Type 1) and /FontFile2 (TrueType). /FontFile3 (CFF) omits it
	// in favour of /Subtype. Set it explicitly here — Save() does not
	// guess at stream semantics.
	uncompressedLen := fontstream.Data.Len()
	fontstream.SetCompression(9)

	fontstream.Dictionary = Dict{}
	if isCFF {
		fontstream.Dictionary["/Subtype"] = "/CIDFontType0C"
	} else {
		fontstream.Dictionary["Length1"] = strconv.Itoa(uncompressedLen)
	}
	if err = fontstream.Save(); err != nil {
		return err
	}

	// Font descriptor, its metrics in glyph space
	f := face.face
	fontDescriptor := Dict{
		"Type":        "/FontDescriptor",
		"FontName":    fontNamePDF(f, tag),
		"FontBBox":    bboxPDF(f),
		"Ascent":      strconv.Itoa(glyphSpace(f, f.Ascender())),
		"Descent":     strconv.Itoa(glyphSpace(f, f.Descender())),
		"CapHeight":   strconv.Itoa(glyphSpace(f, f.CapHeight())),
		"Flags":       strconv.Itoa(flagsPDF(f)),
		"ItalicAngle": strconv.Itoa(int(f.ItalicAngle() >> 16)),
		"StemV":       strconv.Itoa(stemVPDF(f)),
		"XHeight":     strconv.Itoa(glyphSpace(f, f.XHeight())),
	}
	if isCFF {
		fontDescriptor["FontFile3"] = fontstream.ObjectNumber.Ref()
	} else {
		fontDescriptor["FontFile2"] = fontstream.ObjectNumber.Ref()
	}

	fontDescriptorObj := face.pw.NewObject()
	fdd := fontDescriptorObj.Dict(fontDescriptor)
	fdd.Save()

	// The ToUnicode CMap lists only the glyphs the document used. The subset
	// also holds the components of its composite glyphs (the dieresis of a
	// precomposed "ä"), which never appear in a content stream: an entry for
	// them would claim a mapping the text never had.
	cmapGlyphs := make([]ot.GlyphID, 0, len(face.usedChar))
	for _, newGID := range newGlyphs {
		if face.usedChar[int(reverseMap[newGID])] {
			cmapGlyphs = append(cmapGlyphs, newGID)
		}
	}
	cmapStr := cmapPDF(f, cmapGlyphs, reverseMap, face.glyphComponents)
	cmapObj := pdfwriter.NewObject()
	cmapObj.Data.WriteString(cmapStr)
	if err = cmapObj.Save(); err != nil {
		return err
	}

	cidFontType2 := Dict{
		"BaseFont":       fontNamePDF(f, tag),
		"CIDSystemInfo":  `<< /Ordering (Identity) /Registry (Adobe) /Supplement 0 >>`,
		"FontDescriptor": fontDescriptorObj.ObjectNumber.Ref(),
		"Type":           "/Font",
		"W":              widthsPDF(face, newGlyphs, reverseMap),
	}

	if isCFF {
		cidFontType2["Subtype"] = "/CIDFontType0"
	} else {
		cidFontType2["Subtype"] = "/CIDFontType2"
		cidFontType2["CIDToGIDMap"] = "/Identity"
	}
	cidFontType2Obj := face.pw.NewObject()
	d := cidFontType2Obj.Dict(cidFontType2)
	d.Save()

	fontObj := face.fontobject
	fontObj.Dict(Dict{
		"BaseFont":        fontNamePDF(f, tag),
		"DescendantFonts": "[" + cidFontType2Obj.ObjectNumber.Ref() + "]",
		"Encoding":        "/Identity-H",
		"Subtype":         "/Type0",
		"ToUnicode":       cmapObj.ObjectNumber.Ref(),
		"Type":            "/Font",
	})
	fontObj.Save()
	return nil
}

// subsetInput returns the subset input for the embedded font with the
// given glyphs (old glyph IDs) and the face's variation settings.
//
// PDF has no variable fonts, so an instance is a full one: the axes
// without a setting are pinned to their default first. A CFF2 font is
// always instanced, even without settings, because PDF embeds only CFF
// (version 1): the subsetter writes the full instance as a CID-keyed CFF
// table (FlagDowngradeCFF2), which goes into FontFile3 like any other CFF
// font. Axes are pinned in sorted-tag order so the instance is
// byte-stable.
func (face *Face) subsetInput(glyphs []ot.GlyphID) *subset.Input {
	input := newPDFSubsetInput()
	for _, gid := range glyphs {
		input.AddGlyph(gid)
	}
	isCFF2 := face.face.IsCFF2()
	if len(face.variationSettings) > 0 || isCFF2 {
		input.PinAllAxesToDefault(face.face.Font)
	}
	if isCFF2 {
		input.Flags |= subset.FlagDowngradeCFF2
	}
	for _, tag := range slices.Sorted(maps.Keys(face.variationSettings)) {
		input.PinAxisLocation(face.face.Font, axisTag(tag), float32(face.variationSettings[tag]))
	}
	return input
}

// newPDFSubsetInput returns the subset input for an embedded font. The
// shaping is done, so the layout tables are dropped. name, post, gasp and
// VDMX, which the subsetter keeps by default like hb-subset, are dropped
// too: embedded fonts never carried them and the PDF does not need them.
// The same goes for cmap: the subsetter writes the codepoints of the
// requested glyphs into it like hb-subset, but a CIDFontType2 reaches its
// glyphs through CIDToGIDMap and the text through ToUnicode, so the
// font's cmap is unused (and Ghostscript rasterizes differently with it).
// The variation tables, which the subsetter keeps like hb-subset when no
// axis is pinned, are dropped as well: PDF has no variable fonts, a viewer
// draws the default outlines, and a variable font that should look
// different is instanced before (VariationSettings).
func newPDFSubsetInput() *subset.Input {
	input := subset.NewInput()
	// A CID-keyed CFF font is embedded as CIDFontType0C, whose CIDs the
	// viewer looks up in the font's charset. The content stream holds
	// glyph IDs, so the subset needs CID = GID.
	//
	// The .notdef outline is kept: hb-subset empties it by default, but a
	// character the font does not have is set as glyph 0, and the viewer
	// should show it as a box instead of nothing.
	input.Flags = subset.FlagDropLayoutTables | subset.FlagCFFIdentityCharset | subset.FlagNotdefOutline
	for _, tag := range []ot.Tag{ot.TagName, ot.TagPost, ot.TagGasp, ot.MakeTag('V', 'D', 'M', 'X'), ot.TagCmap,
		ot.TagFvar, ot.TagAvar, ot.TagSTAT, ot.TagMvar, ot.TagCvar, ot.TagGvar, ot.TagHvar, ot.TagVvar} {
		input.DropTable(tag)
	}
	return input
}
