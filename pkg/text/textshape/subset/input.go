// Package subset provides font subsetting functionality.
package subset

import (
	"math"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Input configures which glyphs and tables to include in the subset.
type Input struct {
	// Unicodes specifies Unicode codepoints to retain.
	unicodes map[rune]bool

	// Glyphs specifies explicit glyph IDs to retain.
	glyphs map[ot.GlyphID]bool

	// DropTables specifies tables to exclude from output.
	dropTables map[ot.Tag]bool

	// PassThroughTables specifies tables to copy unchanged.
	passThroughTables map[ot.Tag]bool

	// layoutFeatures and layoutScripts are tag sets. When the matching
	// *Inverted field is true, the set lists the tags to drop and every
	// other tag is retained (HarfBuzz represents "all" as an inverted
	// hb_set_t).
	layoutFeatures         map[ot.Tag]bool
	layoutFeaturesInverted bool
	layoutScripts          map[ot.Tag]bool
	layoutScriptsInverted  bool

	// nameIDs and nameLanguages select the name records to keep, with the
	// same inverted representation as layoutFeatures.
	nameIDs               map[uint16]bool
	nameIDsInverted       bool
	nameLanguages         map[uint16]bool
	nameLanguagesInverted bool

	// axesLocation limits variation axes to ranges or pins them
	// (hb_subset_input_t::axes_location).
	axesLocation map[ot.Tag]AxisRange

	// Flags controls subsetting behavior.
	Flags Flags
}

// Flags controls various subsetting options.
type Flags uint32

const (
	// FlagNoHinting removes hinting instructions.
	FlagNoHinting Flags = 1 << iota

	// FlagRetainGIDs keeps original glyph IDs (pads with empty glyphs).
	FlagRetainGIDs

	// FlagGlyphNames retains PostScript glyph names.
	FlagGlyphNames

	// FlagNotdefOutline retains the .notdef glyph outline.
	FlagNotdefOutline

	// FlagNoLayoutClosure skips GSUB/GPOS glyph closure.
	FlagNoLayoutClosure

	// FlagPassUnrecognized keeps unrecognized tables.
	FlagPassUnrecognized

	// FlagDropLayoutTables excludes GSUB/GPOS/GDEF tables from output.
	// Use this for PDF embedding where shaping is already done.
	FlagDropLayoutTables

	// FlagNameLegacy keeps name records in non-Unicode encodings (for
	// example Macintosh Roman), like hb-subset --name-legacy.
	FlagNameLegacy

	// FlagCFFIdentityCharset writes the charset of a CID-keyed CFF subset
	// with CID = new glyph ID instead of the original CIDs, like
	// HarfBuzz' HB_SUBSET_FLAGS_CFF_IDENTITY_CHARSET. A PDF needs it when
	// it embeds the subset as CIDFontType0C and writes glyph IDs as CIDs
	// into the content stream: the viewer looks the CIDs up in the
	// charset. It has no effect on a name-keyed font.
	FlagCFFIdentityCharset

	// FlagNoPruneUnicodeRanges keeps the OS/2 ulUnicodeRange bits of the
	// source font instead of clearing the bits of blocks without a
	// retained codepoint, like HB_SUBSET_FLAGS_NO_PRUNE_UNICODE_RANGES.
	FlagNoPruneUnicodeRanges

	// FlagDowngradeCFF2 writes a full instance of a CFF2 font as a
	// CID-keyed CFF table (ROS Adobe-Identity-0, CID = glyph ID), like
	// HB_SUBSET_FLAGS_DOWNGRADE_CFF2. The CharStrings are
	// desubroutinized and carry the advance widths CFF needs. Use it
	// where CFF2 is not understood, such as in PDF (FontFile3 with
	// CIDFontType0C). Without a full instance it has no effect.
	FlagDowngradeCFF2

	// FlagOptimizeIUPDeltas drops the gvar deltas of a partial instance
	// that IUP (interpolation of untouched points) can infer, like
	// HB_SUBSET_FLAGS_OPTIMIZE_IUP_DELTAS (hb-subset --optimize). It makes
	// gvar smaller and the subsetting slower.
	FlagOptimizeIUPDeltas
)

// NewInput creates a new subset input configuration.
func NewInput() *Input {
	input := &Input{
		unicodes:          make(map[rune]bool),
		glyphs:            make(map[ot.GlyphID]bool),
		dropTables:        make(map[ot.Tag]bool),
		passThroughTables: make(map[ot.Tag]bool),
		layoutFeatures:    make(map[ot.Tag]bool, len(defaultLayoutFeatures)),
		layoutScripts:     make(map[ot.Tag]bool),
		axesLocation:      make(map[ot.Tag]AxisRange),
		nameIDs:           make(map[uint16]bool),
		nameLanguages:     map[uint16]bool{0x0409: true},
	}
	for _, f := range defaultLayoutFeatures {
		input.layoutFeatures[ot.MakeTag(f[0], f[1], f[2], f[3])] = true
	}
	// Default to all scripts.
	input.layoutScriptsInverted = true
	// HarfBuzz equivalent: hb-subset-input.cc:43-44 (name IDs 0-6,
	// language 0x0409 = English (United States), Windows platform)
	for id := uint16(0); id <= 6; id++ {
		input.nameIDs[id] = true
	}
	return input
}

// defaultLayoutFeatures are the features retained unless the caller
// changes the feature set: the features the shapers use, not optional
// typographic features such as ss01 or dlig.
//
// HarfBuzz equivalent: hb-subset-input.cc:81-186 (default_layout_features)
var defaultLayoutFeatures = []string{
	// default shaper
	// common
	"rvrn", "ccmp", "liga", "locl", "mark", "mkmk", "rlig",
	// fractions
	"frac", "numr", "dnom",
	// horizontal
	"calt", "clig", "curs", "kern", "rclt",
	// vertical
	"valt", "vert", "vkrn", "vpal", "vrt2",
	// ltr
	"ltra", "ltrm",
	// rtl
	"rtla", "rtlm",
	// random
	"rand",
	// justify
	"jalt",
	// East Asian spacing
	"chws", "vchw", "halt", "vhal", "palt",
	// private
	"Harf", "HARF", "Buzz", "BUZZ",
	// shapers
	// arabic
	"init", "medi", "fina", "isol", "med2", "fin2", "fin3", "cswh", "mset", "stch",
	// hangul
	"ljmo", "vjmo", "tjmo",
	// tibetan
	"abvs", "blws", "abvm", "blwm",
	// indic
	"nukt", "akhn", "rphf", "rkrf", "pref", "blwf", "half", "abvf", "pstf",
	"cfar", "vatu", "cjct", "init", "pres", "abvs", "blws", "psts", "haln",
	"dist", "abvm", "blwm",
}

// AddUnicode adds a Unicode codepoint to retain.
func (i *Input) AddUnicode(cp rune) {
	i.unicodes[cp] = true
}

// AddUnicodes adds multiple Unicode codepoints.
func (i *Input) AddUnicodes(cps ...rune) {
	for _, cp := range cps {
		i.unicodes[cp] = true
	}
}

// AddUnicodeRange adds a range of Unicode codepoints [start, end].
func (i *Input) AddUnicodeRange(start, end rune) {
	for cp := start; cp <= end; cp++ {
		i.unicodes[cp] = true
	}
}

// AddString adds all codepoints from a string.
func (i *Input) AddString(s string) {
	for _, cp := range s {
		i.unicodes[cp] = true
	}
}

// AddGlyph adds a glyph ID to retain.
func (i *Input) AddGlyph(gid ot.GlyphID) {
	i.glyphs[gid] = true
}

// AddGlyphs adds multiple glyph IDs.
func (i *Input) AddGlyphs(gids ...ot.GlyphID) {
	for _, gid := range gids {
		i.glyphs[gid] = true
	}
}

// DropTable marks a table to be excluded from output.
func (i *Input) DropTable(tag ot.Tag) {
	i.dropTables[tag] = true
}

// PassThroughTable marks a table to be copied unchanged.
func (i *Input) PassThroughTable(tag ot.Tag) {
	i.passThroughTables[tag] = true
}

// KeepFeature adds an OpenType feature to the retained features. By
// default only the features the shapers use are retained (see
// defaultLayoutFeatures); KeepFeature adds to that list, like
// hb-subset --layout-features+=tag.
func (i *Input) KeepFeature(tag ot.Tag) {
	if i.layoutFeaturesInverted {
		delete(i.layoutFeatures, tag)
	} else {
		i.layoutFeatures[tag] = true
	}
}

// DropFeature removes an OpenType feature from the retained features,
// like hb-subset --layout-features-=tag.
func (i *Input) DropFeature(tag ot.Tag) {
	if i.layoutFeaturesInverted {
		i.layoutFeatures[tag] = true
	} else {
		delete(i.layoutFeatures, tag)
	}
}

// SetLayoutFeatures replaces the retained features with tags, like
// hb-subset --layout-features=tag,tag. Without tags no feature is
// retained.
func (i *Input) SetLayoutFeatures(tags ...ot.Tag) {
	i.layoutFeatures = make(map[ot.Tag]bool, len(tags))
	i.layoutFeaturesInverted = false
	for _, tag := range tags {
		i.layoutFeatures[tag] = true
	}
}

// KeepAllFeatures retains every OpenType feature of the font, like
// hb-subset --layout-features=*.
func (i *Input) KeepAllFeatures() {
	i.layoutFeatures = make(map[ot.Tag]bool)
	i.layoutFeaturesInverted = true
}

// SetLayoutScripts restricts the retained scripts to tags, like
// hb-subset --layout-scripts=tag,tag. By default all scripts are retained.
func (i *Input) SetLayoutScripts(tags ...ot.Tag) {
	i.layoutScripts = make(map[ot.Tag]bool, len(tags))
	i.layoutScriptsInverted = false
	for _, tag := range tags {
		i.layoutScripts[tag] = true
	}
}

// KeepAllScripts retains every script of the font (the default).
func (i *Input) KeepAllScripts() {
	i.layoutScripts = make(map[ot.Tag]bool)
	i.layoutScriptsInverted = true
}

// KeepNameID adds name IDs to the retained name records. By default name
// IDs 0 to 6 are retained (copyright, family, subfamily, unique ID, full
// name, version, PostScript name), plus the IDs the retained layout
// features and the STAT and fvar tables reference.
func (i *Input) KeepNameID(ids ...uint16) {
	for _, id := range ids {
		if i.nameIDsInverted {
			delete(i.nameIDs, id)
		} else {
			i.nameIDs[id] = true
		}
	}
}

// SetNameIDs replaces the retained name IDs, like hb-subset
// --name-IDs=id,id. The IDs referenced by retained layout features and
// by STAT and fvar are still added.
func (i *Input) SetNameIDs(ids ...uint16) {
	i.nameIDs = make(map[uint16]bool, len(ids))
	i.nameIDsInverted = false
	i.KeepNameID(ids...)
}

// KeepAllNameIDs retains every name ID, like hb-subset --name-IDs=*.
func (i *Input) KeepAllNameIDs() {
	i.nameIDs = make(map[uint16]bool)
	i.nameIDsInverted = true
}

// SetNameLanguages replaces the retained name language IDs, like
// hb-subset --name-languages=id,id. The default is 0x0409 (English,
// Windows platform).
func (i *Input) SetNameLanguages(ids ...uint16) {
	i.nameLanguages = make(map[uint16]bool, len(ids))
	i.nameLanguagesInverted = false
	for _, id := range ids {
		i.nameLanguages[id] = true
	}
}

// KeepAllNameLanguages retains name records of every language, like
// hb-subset --name-languages=*.
func (i *Input) KeepAllNameLanguages() {
	i.nameLanguages = make(map[uint16]bool)
	i.nameLanguagesInverted = true
}

// ShouldKeepNameID returns true if name records with this name ID are
// retained by the input (before the plan adds referenced IDs).
func (i *Input) ShouldKeepNameID(id uint16) bool {
	return i.nameIDs[id] != i.nameIDsInverted
}

// ShouldKeepNameLanguage returns true if name records with this language
// ID are retained.
func (i *Input) ShouldKeepNameLanguage(id uint16) bool {
	return i.nameLanguages[id] != i.nameLanguagesInverted
}

// Unicodes returns the set of Unicode codepoints to retain.
func (i *Input) Unicodes() map[rune]bool {
	return i.unicodes
}

// Glyphs returns the set of glyph IDs to retain.
func (i *Input) Glyphs() map[ot.GlyphID]bool {
	return i.glyphs
}

// ShouldDropTable returns true if the table should be excluded.
func (i *Input) ShouldDropTable(tag ot.Tag) bool {
	return i.dropTables[tag]
}

// ShouldPassThrough returns true if the table should be copied unchanged.
func (i *Input) ShouldPassThrough(tag ot.Tag) bool {
	return i.passThroughTables[tag]
}

// ShouldKeepFeature returns true if the feature should be retained.
func (i *Input) ShouldKeepFeature(tag ot.Tag) bool {
	return i.layoutFeatures[tag] != i.layoutFeaturesInverted
}

// ShouldKeepScript returns true if the script should be retained.
func (i *Input) ShouldKeepScript(tag ot.Tag) bool {
	return i.layoutScripts[tag] != i.layoutScriptsInverted
}

// --- Variation Axis Ranges (Instancing) ---

// AxisRange is the range a variation axis is limited to, in design-space
// coordinates (for example 700 for Bold). Min == Default == Max pins the
// axis to one location.
// HarfBuzz equivalent: Triple in hb-subset-instancer-solver.hh:45-84, the
// values of hb_subset_input_t::axes_location
type AxisRange struct {
	Min, Default, Max float32
}

// IsPoint returns true if the range pins the axis to one location.
// HarfBuzz equivalent: Triple::is_point in hb-subset-instancer-solver.hh:62-63
func (r AxisRange) IsPoint() bool {
	return r.Min == r.Default && r.Default == r.Max
}

// findAxisInfo returns the fvar axis of font with the given tag.
// HarfBuzz equivalent: hb_ot_var_find_axis_info in hb-ot-var.cc
func findAxisInfo(font *ot.Font, axisTag ot.Tag) (ot.AxisInfo, bool) {
	fvar := parseFvarOf(font)
	if fvar == nil {
		return ot.AxisInfo{}, false
	}
	return fvar.FindAxis(axisTag)
}

// parseFvarOf returns the parsed fvar table of font, nil if it has none.
func parseFvarOf(font *ot.Font) *ot.Fvar {
	if font == nil || !font.HasTable(ot.TagFvar) {
		return nil
	}
	data, err := font.TableData(ot.TagFvar)
	if err != nil {
		return nil
	}
	fvar, err := ot.ParseFvar(data)
	if err != nil {
		return nil
	}
	return fvar
}

// PinAxisLocation pins a variation axis of font to a location in
// design-space coordinates, clamped to the axis range. It returns false
// if the font has no such axis. When every axis is pinned the subset is a
// static font (a full instance), otherwise the other axes stay variable.
// HarfBuzz equivalent: hb_subset_input_pin_axis_location in
// hb-subset-input.cc:503-515
func (i *Input) PinAxisLocation(font *ot.Font, axisTag ot.Tag, value float32) bool {
	axis, ok := findAxisInfo(font, axisTag)
	if !ok {
		return false
	}
	v := clampFloat32(value, axis.MinValue, axis.MaxValue)
	i.axesLocation[axisTag] = AxisRange{v, v, v}
	return true
}

// PinAxisToDefault pins a variation axis of font to its default value.
// HarfBuzz equivalent: hb_subset_input_pin_axis_to_default in
// hb-subset-input.cc:475-486
func (i *Input) PinAxisToDefault(font *ot.Font, axisTag ot.Tag) bool {
	axis, ok := findAxisInfo(font, axisTag)
	if !ok {
		return false
	}
	v := axis.DefaultValue
	i.axesLocation[axisTag] = AxisRange{v, v, v}
	return true
}

// PinAllAxesToDefault pins all variation axes of font to their default
// values, which makes the subset a static font at the default instance.
// It returns false if the font has no variation axes.
// HarfBuzz equivalent: hb_subset_input_pin_all_axes_to_default in
// hb-subset-input.cc:435-458
func (i *Input) PinAllAxesToDefault(font *ot.Font) bool {
	axes := parseFvarOf(font).AxisInfos()
	if len(axes) == 0 {
		return false
	}
	for _, axis := range axes {
		v := axis.DefaultValue
		i.axesLocation[axis.Tag] = AxisRange{v, v, v}
	}
	return true
}

// SetAxisRange limits a variation axis of font to the range min to max
// with the new default def, in design-space coordinates. A NaN value
// keeps the minimum, maximum or default of the axis. min and max are
// clamped to the axis range and def to the new range. It returns false if
// the font has no such axis or min is greater than max.
// HarfBuzz equivalent: hb_subset_input_set_axis_range in
// hb-subset-input.cc:540-563
func (i *Input) SetAxisRange(font *ot.Font, axisTag ot.Tag, min, max, def float32) bool {
	axis, ok := findAxisInfo(font, axisTag)
	if !ok {
		return false
	}
	if isNaN32(min) {
		min = axis.MinValue
	}
	if isNaN32(max) {
		max = axis.MaxValue
	}
	if isNaN32(def) {
		def = axis.DefaultValue
	}
	if min > max {
		return false
	}
	newMin := clampFloat32(min, axis.MinValue, axis.MaxValue)
	newMax := clampFloat32(max, axis.MinValue, axis.MaxValue)
	newDefault := clampFloat32(def, newMin, newMax)
	i.axesLocation[axisTag] = AxisRange{newMin, newDefault, newMax}
	return true
}

// AxisRange returns the range set for an axis by SetAxisRange or one of
// the Pin methods, and false if none was set.
// HarfBuzz equivalent: hb_subset_input_get_axis_range in
// hb-subset-input.cc:578-595
func (i *Input) AxisRange(axisTag ot.Tag) (AxisRange, bool) {
	r, ok := i.axesLocation[axisTag]
	return r, ok
}

// AxesLocation returns the ranges set for the variation axes, keyed by
// axis tag. An empty map means no instancing.
func (i *Input) AxesLocation() map[ot.Tag]AxisRange {
	return i.axesLocation
}

func isNaN32(v float32) bool { return math.IsNaN(float64(v)) }
