package frontend

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"sort"
	"strconv"
	"strings"

	pdf "github.com/dihedron/galley/pkg/pdf"
	"github.com/dihedron/galley/pkg/typeset/bag"
)

var (
	// ErrEmptyFF is returned when requesting a font from an empty font family.
	ErrEmptyFF = fmt.Errorf("no face defined in the font family yet")
	// ErrUnfulfilledFamilyRequest is returned when the GetFace method does
	// cannot find the exact family member but has to chose another member.
	ErrUnfulfilledFamilyRequest = fmt.Errorf("the font family does not have the exact requested member")
)

// NewFontFamily creates a new font family for bundling fonts.
func (fe *Document) NewFontFamily(name string) *FontFamily {
	bag.Logger.Info("Define font family", "name", name, "id", len(fe.FontFamilies))
	ff := &FontFamily{
		ID:   len(fe.FontFamilies),
		Name: name,
		doc:  fe,
	}
	fe.FontFamilies[name] = ff
	return ff
}

// FindFontFamily returns the font family with the given name or nil if there is
// no font family with this name.
func (fe *Document) FindFontFamily(name string) *FontFamily {
	return fe.FontFamilies[name]
}

// DefineFontFamilyAlias defines the font family with the new name.
func (fe *Document) DefineFontFamilyAlias(ff *FontFamily, alias string) {
	bag.Logger.Info("Define font family alias", "alias", alias)
	fe.FontFamilies[alias] = ff
}

// LoadFace loads a font from a TrueType or OpenType collection. It takes the
// face from the cache if the face has been loaded.
func (fe *Document) LoadFace(fs *FontSource) (*pdf.Face, error) {
	if fs.face != nil {
		return fs.face, nil
	}
	if fs.upright != nil {
		// A face loaded from data is not cached by the document, and the
		// oblique must not embed the font a second time.
		f, err := fe.LoadFace(fs.upright)
		if err != nil {
			return nil, err
		}
		fs.face = f
		return f, nil
	}
	var err error
	var f *pdf.Face
	if len(fs.VariationSettings) > 0 {
		// A variation-pinned source (e.g. a per-weight instance of a
		// font-weight range) must not take the document's per-filename
		// face: several instances of the same file would overwrite each
		// other's VariationSettings on the shared face and collapse to a
		// single weight. Route through the variation-keyed cache instead.
		f, err = fe.loadVariationFace(fs, fs.VariationSettings)
		if err != nil {
			return nil, err
		}
		fs.face = f
		return f, nil
	}
	if fs.Location == "" {
		f, err = fe.Doc.LoadFaceFromData(fs.Data, fs.Index)
		if err != nil {
			return nil, err
		}
	} else {
		f, err = fe.Doc.LoadFace(fs.Location, fs.Index)
		if err != nil {
			return nil, err
		}
	}

	fs.face = f
	return f, nil
}

// LoadFaceWithVariations loads a font face with specific variation settings.
// If the variations differ from the FontSource defaults, a new face is created
// and cached separately. This allows different text runs to use the same font
// with different variation settings.
func (fe *Document) LoadFaceWithVariations(fs *FontSource, variations map[string]float64) (*pdf.Face, error) {
	// If no inline variations, use the standard LoadFace (which routes
	// sources with their own VariationSettings through the keyed cache).
	if len(variations) == 0 {
		return fe.LoadFace(fs)
	}

	// Variations matching the FontSource defaults resolve to the same face
	// as LoadFace; going through it keeps the fs.face fast path warm.
	if len(variations) == len(fs.VariationSettings) {
		allMatch := true
		for k, v := range variations {
			if fsv, ok := fs.VariationSettings[k]; !ok || fsv != v {
				allMatch = false
				break
			}
		}
		if allMatch {
			return fe.LoadFace(fs)
		}
	}

	return fe.loadVariationFace(fs, variations)
}

// loadVariationFace loads the face for one specific variation-axis
// combination, bypassing the document's per-filename face dedup so every
// combination gets its own face (and thus its own pinned PDF font). Faces
// are cached per source and sorted axis values.
func (fe *Document) loadVariationFace(fs *FontSource, variations map[string]float64) (*pdf.Face, error) {
	// Create a cache key from FontSource location/name and variations
	cacheKey := fs.Location
	if cacheKey == "" {
		cacheKey = fs.Name
	}
	cacheKey = fmt.Sprintf("%s:%d", cacheKey, fs.Index)
	// Add sorted variation settings to key for consistency
	keys := make([]string, 0, len(variations))
	for k := range variations {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		cacheKey += fmt.Sprintf(":%s=%.2f", k, variations[k])
	}

	// Check cache
	if face, ok := fe.variationFaces[cacheKey]; ok {
		return face, nil
	}

	// Load a new face for this variation combination
	// We bypass the document's LoadFace cache to create a separate face for each variation
	var f *pdf.Face
	var err error
	if fs.Location == "" {
		f, err = fe.Doc.PDFWriter.NewFaceFromData(fs.Data, fs.Index)
	} else {
		f, err = fe.Doc.PDFWriter.LoadFace(fs.Location, fs.Index)
	}
	if err != nil {
		return nil, err
	}

	// Add to document's face list for PDF finalization
	fe.Doc.Faces = append(fe.Doc.Faces, f)

	// Set the specific variations
	f.SetVariationSettings(variations)

	// Cache for future use
	fe.variationFaces[cacheKey] = f

	return f, nil
}

// AddDataToFontsource adds the font data to the font source.
func (fe *Document) AddDataToFontsource(fs *FontSource, fontname string) error {
	savedFS, ok := fe.fontlocal[fontname]
	if !ok {
		return fmt.Errorf("local font %q not found", fontname)
	}
	fs.Data = savedFS.Data
	return nil
}

// FontSource defines a mapping of name to a font source including the font features.
type FontSource struct {
	VariationSettings map[string]float64 // axis tag -> value (e.g., "wght" -> 700)
	// Used to save a face once it is loaded.
	face         *pdf.Face
	Name         string
	Location     string
	FontFeatures []string
	Data         []byte
	SizeAdjust   float64 // 1 - SizeAdjust is the relative adjustment.
	// The sub font index within the font file.
	Index int
	// Metrics, when set, replaces the face's own vertical metrics, as CSS's
	// ascent-override, descent-override and line-gap-override do.
	Metrics *MetricsOverride
	// Slant shears the face into an oblique, as the tangent of the angle
	// (see font.Font.Slant). GetFontSource sets it to SyntheticSlant on the
	// copy of an upright it makes for a missing italic.
	Slant float64
	// UnicodeRange restricts the source to these code points, as CSS's
	// unicode-range descriptor does. Empty covers all of Unicode. Sources of
	// one family with the same weight and style form a composite face: each
	// character takes the last added source whose range contains it and
	// that has a glyph for it.
	UnicodeRange []CodepointRange
	// upright is the source a synthetic oblique was copied from, whose face
	// it shares.
	upright *FontSource
}

// CodepointRange is the code points Low to High, both included.
type CodepointRange struct {
	Low, High rune
}

// Covers reports whether r lies in the source's UnicodeRange, which is true
// for every r when the source has no range.
func (fs *FontSource) Covers(r rune) bool {
	if len(fs.UnicodeRange) == 0 {
		return true
	}
	for _, cr := range fs.UnicodeRange {
		if r >= cr.Low && r <= cr.High {
			return true
		}
	}
	return false
}

// MetricsOverride is a face's ascent, descent and line gap as fractions of
// the em, in place of the face's hhea values; a negative one keeps the
// face's. hhea is a starting point, not what every browser reads: on Windows
// they use the OS/2 win metrics unless USE_TYPO_METRICS is set. A fallback
// font takes the metrics of the font it stands in for this way.
type MetricsOverride struct {
	Ascent, Descent, LineGap float64
}

// SyntheticSlant is the shear of a synthesized oblique: tan 12°, the angle
// browsers and word processors slant an upright face by.
const SyntheticSlant = 0.2126

func (fs *FontSource) String() string {
	name := fs.Name
	if name == "" {
		name = "-"
	}
	return fmt.Sprintf("%s->%s:%d (feat: %s, var: %v)", name, fs.Location, fs.Index, fs.FontFeatures, fs.VariationSettings)
}

// FontFamily is a struct that keeps font with different weights and styles together.
type FontFamily struct {
	doc *Document
	// familyMember holds the sources per weight and style, the last added
	// first: a composite face when there are several (see
	// FontSource.UnicodeRange).
	familyMember map[FontWeight]map[FontStyle][]*FontSource
	// rangeMembers are @font-face entries that cover a weight range (CSS
	// Fonts 4 `font-weight: 200 900`), typically variable fonts with a
	// wght axis. They are matched by containment and instantiated per
	// used weight.
	rangeMembers []rangeMember
	// synthetic caches the slanted copy of each upright standing in for a
	// missing italic.
	synthetic map[*FontSource]*FontSource
	// syntheticFaces caches the slanted composite face per first upright.
	syntheticFaces map[*FontSource][]*FontSource
	// synthesizeStyle is the family's default for SettingSynthesizeStyle.
	synthesizeStyle bool
	// rangeStyles caches stylesAt for the weights range members cover.
	rangeStyles map[FontWeight]map[FontStyle][]*FontSource
	// rangeInstances caches the per-weight FontSource derived from a
	// range member, so repeated lookups return pointer-identical sources:
	// the face cache and the coverage cache key by identity.
	rangeInstances map[rangeInstanceKey]*FontSource
	// missingStyles records the weight and style requests already reported
	// as missing, so each is said once rather than at every lookup.
	missingStyles map[missingStyle]bool
	Name          string
	ID            int
}

type missingStyle struct {
	weight      FontWeight
	style       FontStyle
	synthesized bool
}

// rangeMember is a family member covering [min, max] instead of a single
// weight.
type rangeMember struct {
	fs       *FontSource
	min, max FontWeight
	style    FontStyle
}

type rangeInstanceKey struct {
	base *FontSource
	w    FontWeight
}

// AddMember adds a member to the font family. A member added at a weight and
// style the family already has joins the earlier ones in a composite face
// and is tried first: a character takes the last added member whose
// UnicodeRange contains it and that has a glyph for it, as the @font-face
// rules of CSS combine.
func (ff *FontFamily) AddMember(fontsource *FontSource, weight FontWeight, style FontStyle) error {
	if fontsource == nil {
		return errors.New("font source is nil")
	}
	ff.doc.fontlocal[fontsource.Name] = fontsource
	bag.Logger.Debug("Add member to font family", "id", ff.ID, "weight", weight, "style", style, "source", fontsource)
	ff.rangeStyles = nil
	if ff.familyMember == nil {
		ff.familyMember = make(map[FontWeight]map[FontStyle][]*FontSource)
	}
	if ff.familyMember[weight] == nil {
		ff.familyMember[weight] = make(map[FontStyle][]*FontSource)
	}
	ff.familyMember[weight][style] = append([]*FontSource{fontsource}, ff.familyMember[weight][style]...)
	return nil
}

// AddMemberRange adds a member that covers the weight range [weightMin,
// weightMax] (CSS Fonts 4 range syntax in @font-face, e.g. `font-weight:
// 200 900`), typically a variable font with a wght axis. A request for a
// weight inside the range resolves to a per-weight instance of the font
// source whose "wght" variation axis is pinned to the requested weight.
// Point members (AddMember) take precedence at their exact weight.
func (ff *FontFamily) AddMemberRange(fontsource *FontSource, weightMin, weightMax FontWeight, style FontStyle) error {
	if fontsource == nil {
		return errors.New("font source is nil")
	}
	if weightMin > weightMax {
		weightMin, weightMax = weightMax, weightMin
	}
	if weightMin == weightMax {
		return ff.AddMember(fontsource, weightMin, style)
	}
	ff.rangeStyles = nil
	ff.doc.fontlocal[fontsource.Name] = fontsource
	bag.Logger.Debug("Add range member to font family", "id", ff.ID, "min", weightMin, "max", weightMax, "style", style, "source", fontsource)
	ff.rangeMembers = append(ff.rangeMembers, rangeMember{fs: fontsource, min: weightMin, max: weightMax, style: style})
	return nil
}

// hasWeight reports whether a point member exists at w or a range member
// covers w.
func (ff *FontFamily) hasWeight(w FontWeight) bool {
	if ff.familyMember[w] != nil {
		return true
	}
	for _, r := range ff.rangeMembers {
		if w >= r.min && w <= r.max {
			return true
		}
	}
	return false
}

// stylesAt returns the style map in effect at weight w, each style's
// sources the last added first. Point members registered exactly at w take
// precedence; range members covering w fill in styles the point map does
// not provide, as per-weight instances.
func (ff *FontFamily) stylesAt(w FontWeight) map[FontStyle][]*FontSource {
	m := ff.familyMember[w]
	if len(ff.rangeMembers) == 0 {
		return m
	}
	if merged, ok := ff.rangeStyles[w]; ok {
		return merged
	}
	var merged map[FontStyle][]*FontSource
	for i := len(ff.rangeMembers) - 1; i >= 0; i-- {
		r := ff.rangeMembers[i]
		if w < r.min || w > r.max || m[r.style] != nil {
			continue
		}
		if merged == nil {
			merged = make(map[FontStyle][]*FontSource, len(m)+1)
			maps.Copy(merged, m)
		}
		merged[r.style] = append(merged[r.style], ff.instanceAt(r.fs, w))
	}
	if merged == nil {
		merged = m
	}
	// Cached so a composite face is the same list at every lookup, which
	// the per-character lookup of the coverage fallback asks for often.
	if ff.rangeStyles == nil {
		ff.rangeStyles = make(map[FontWeight]map[FontStyle][]*FontSource)
	}
	ff.rangeStyles[w] = merged
	return merged
}

// instanceAt returns the per-weight instance of a range member's font
// source: a copy with the "wght" variation axis pinned to w. Cached so
// repeated lookups return the same pointer.
func (ff *FontFamily) instanceAt(base *FontSource, w FontWeight) *FontSource {
	key := rangeInstanceKey{base: base, w: w}
	if inst, ok := ff.rangeInstances[key]; ok {
		return inst
	}
	vs := make(map[string]float64, len(base.VariationSettings)+1)
	maps.Copy(vs, base.VariationSettings)
	vs["wght"] = float64(w)
	inst := &FontSource{
		Name:              base.Name,
		Location:          base.Location,
		FontFeatures:      base.FontFeatures,
		Data:              base.Data,
		SizeAdjust:        base.SizeAdjust,
		Index:             base.Index,
		VariationSettings: vs,
		Metrics:           base.Metrics,
		UnicodeRange:      base.UnicodeRange,
	}
	if ff.rangeInstances == nil {
		ff.rangeInstances = make(map[rangeInstanceKey]*FontSource)
	}
	ff.rangeInstances[key] = inst
	return inst
}

// GetFontSource tries to get the face closest to the requested face.
// A style the family lacks is synthesized as the family's default says (see
// SetSynthesizeStyle).
func (ff *FontFamily) GetFontSource(weight FontWeight, style FontStyle) (*FontSource, error) {
	return ff.lookup(weight, style, synthesisSetting{})
}

// GetFontSourceFor is GetFontSource for a text with the settings ts, the face
// its glyphs are set in: the text's SettingSynthesizeStyle, when it has one,
// takes the place of the family's default.
func (ff *FontFamily) GetFontSourceFor(weight FontWeight, style FontStyle, ts TypesettingSettings) (*FontSource, error) {
	return ff.lookup(weight, style, synthesisOf(ts))
}

// synthesisSetting is SettingSynthesizeStyle as a text sets it; unset leaves
// each family's default.
type synthesisSetting struct{ on, set bool }

func synthesisOf(ts TypesettingSettings) synthesisSetting {
	on, set := ts[SettingSynthesizeStyle].(bool)
	return synthesisSetting{on: on, set: set}
}

// lookup is GetFontSource under the text's synthesis setting: the first
// available font of the composite face, the first source whose UnicodeRange
// contains the space, as CSS defines it. A face where none does takes its
// last added source.
func (ff *FontFamily) lookup(weight FontWeight, style FontStyle, s synthesisSetting) (*FontSource, error) {
	faces, err := ff.faces(weight, style, s)
	if err != nil {
		return nil, err
	}
	for _, fs := range faces {
		if fs.Covers(' ') {
			return fs, nil
		}
	}
	return faces[0], nil
}

// faces returns the sources of the composite face closest to the requested
// weight and style under the text's synthesis setting, the last added first.
// The list is never empty when err is nil.
func (ff *FontFamily) faces(weight FontWeight, style FontStyle, s synthesisSetting) ([]*FontSource, error) {
	synthesize := ff != nil && ff.synthesizeStyle
	if s.set {
		synthesize = s.on
	}
	return ff.fontSources(weight, style, synthesize)
}

func (ff *FontFamily) fontSources(weight FontWeight, style FontStyle, synthesize bool) ([]*FontSource, error) {
	bag.Logger.Log(context.Background(), -8, "FontFamily#GetFontSource", "weight", weight, "style", style)
	if ff == nil {
		return nil, fmt.Errorf("no font family specified")
	}

	if ff.familyMember == nil && len(ff.rangeMembers) == 0 {
		return nil, ErrEmptyFF
	}
	if !ff.hasWeight(weight) {
		switch {
		case weight >= 400 && weight <= 500:
			for i := weight; i <= 500; i++ {
				if ff.hasWeight(i) {
					weight = i
					goto found
				}
			}
			for i := weight; i > 0; i-- {
				if ff.hasWeight(i) {
					weight = i
					goto found
				}
			}
			for i := weight; i < 1000; i++ {
				if ff.hasWeight(i) {
					weight = i
					goto found
				}
			}
		case weight < 400:
			for i := weight; i > 0; i-- {
				if ff.hasWeight(i) {
					weight = i
					goto found
				}
			}
			for i := weight; i < 1000; i++ {
				if ff.hasWeight(i) {
					weight = i
					goto found
				}
			}
		default:
			for i := weight; i < 1000; i++ {
				if ff.hasWeight(i) {
					weight = i
					goto found
				}
			}
			for i := weight; i > 0; i-- {
				if ff.hasWeight(i) {
					weight = i
					goto found
				}
			}
		}
		return nil, ErrUnfulfilledFamilyRequest
	}
found:
	ffMemberWeight := ff.stylesAt(weight)
	if ff := ffMemberWeight[style]; len(ff) > 0 {
		return ff, nil
	}
	synthetic := ff.synthesize(ffMemberWeight, style, synthesize)
	slanted := len(synthetic) > 0 && synthetic[0].Slant != 0
	if key := (missingStyle{weight, style, slanted}); !ff.missingStyles[key] {
		if ff.missingStyles == nil {
			ff.missingStyles = make(map[missingStyle]bool)
		}
		ff.missingStyles[key] = true
		keys := []string{}
		for k := range ffMemberWeight {
			keys = append(keys, k.String())
		}
		msg := fmt.Sprintf("Style %s not found in font family %s. Known styles for weight %s are %s", style, ff.Name, weight, strings.Join(keys, ", "))
		if slanted {
			msg += "; synthesized by slanting the upright 12°"
		}
		bag.Logger.Warn(msg)
	}
	if len(synthetic) > 0 {
		return synthetic, nil
	}
	// fallback to normal
	if ff := ffMemberWeight[FontStyleNormal]; len(ff) > 0 {
		return ff, nil
	}
	return nil, ErrUnfulfilledFamilyRequest
}

// ResolveFontWeight returns a FontWeight based on the string fw. For example
// bold is converted to font weight 700.
func ResolveFontWeight(fw string, inheritedValue FontWeight) FontWeight {
	switch strings.ToLower(fw) {
	case "thin", "hairline":
		return FontWeight100
	case "extra light", "ultra light":
		return FontWeight200
	case "light":
		return FontWeight300
	case "normal", "regular":
		return FontWeight400
	case "medium":
		return FontWeight500
	case "semi bold", "demi bold":
		return FontWeight600
	case "bold":
		return FontWeight700
	case "extra bold", "ultra bold":
		return FontWeight800
	case "black", "heavy":
		return FontWeight900
	case "bolder":
		switch {
		case inheritedValue < 400:
			return FontWeight400
		case inheritedValue < 600:
			return FontWeight700
		default:
			return FontWeight900
		}
	}
	i, err := strconv.Atoi(fw)
	if err != nil {
		// Invalid values leave the inherited weight in place, like a
		// browser dropping an invalid declaration. The two-number form
		// is a common mix-up: it is only valid as an @font-face
		// descriptor, not as a property value, so give a targeted hint.
		if f := strings.Fields(fw); len(f) == 2 {
			_, err1 := strconv.Atoi(f[0])
			_, err2 := strconv.Atoi(f[1])
			if err1 == nil && err2 == nil {
				bag.Logger.Warn("font-weight range is only valid inside @font-face; use a single value on the element", "value", fw)
				return inheritedValue
			}
		}
		bag.Logger.Warn(fmt.Sprintf("resolve font weight: cannot convert %q to int", fw))
		return inheritedValue
	}

	return FontWeight(i)
}

// ResolveFontStyle parses the string fs and returns a font style.
func ResolveFontStyle(fs string) FontStyle {
	switch strings.ToLower(fs) {
	case "italic":
		return FontStyleItalic
	case "normal":
		return FontStyleNormal
	case "oblique":
		return FontStyleOblique
	}
	return FontStyleNormal
}

func (ff FontFamily) String() string {
	ret := []string{}
	ret = append(ret, fmt.Sprintf("id: %d, name: %s", ff.ID, ff.Name))
	return strings.Join(ret, "")
}

// synthesize returns the uprights of members slanted by SyntheticSlant when
// style is an italic or oblique members lack and on is set, and nil
// otherwise. An oblique takes a real italic before a synthetic one, as CSS
// font matching does.
func (ff *FontFamily) synthesize(members map[FontStyle][]*FontSource, style FontStyle, on bool) []*FontSource {
	if !on || (style != FontStyleItalic && style != FontStyleOblique) {
		return nil
	}
	if italic := members[FontStyleItalic]; len(italic) > 0 {
		return italic
	}
	uprights := members[FontStyleNormal]
	if len(uprights) == 0 {
		return nil
	}
	if s, ok := ff.syntheticFaces[uprights[0]]; ok && len(s) == len(uprights) {
		return s
	}
	slanted := make([]*FontSource, len(uprights))
	for i, upright := range uprights {
		s := ff.synthetic[upright]
		if s == nil {
			c := *upright
			c.Slant = SyntheticSlant
			c.upright = upright
			s = &c
			if ff.synthetic == nil {
				ff.synthetic = make(map[*FontSource]*FontSource)
			}
			ff.synthetic[upright] = s
		}
		slanted[i] = s
	}
	if ff.syntheticFaces == nil {
		ff.syntheticFaces = make(map[*FontSource][]*FontSource)
	}
	ff.syntheticFaces[uprights[0]] = slanted
	return slanted
}

// SetSynthesizeStyle sets the family's default for SettingSynthesizeStyle,
// which a text's own setting overrides: on, an italic or oblique the family
// lacks is its upright slanted by SyntheticSlant, as CSS's
// font-synthesis-style: auto does. Off, as by default, the upright is used as
// it is.
func (ff *FontFamily) SetSynthesizeStyle(on bool) {
	ff.synthesizeStyle = on
}
