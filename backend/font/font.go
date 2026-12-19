package font

import (
	"sync"
	"unicode"

	pdf "github.com/boxesandglue/baseline-pdf"
	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/textshape/ot"
)

var bufPool = sync.Pool{
	New: func() any { return ot.NewBuffer() },
}

// An Atom contains size information about the glyphs as a result of Shape
type Atom struct {
	Components string
	Advance    bag.ScaledPoint
	Height     bag.ScaledPoint
	Depth      bag.ScaledPoint
	XOffset    bag.ScaledPoint // Horizontal offset from GPOS positioning
	YOffset    bag.ScaledPoint // Vertical offset from GPOS positioning (e.g., mark attachment)
	Codepoint  int
	Kernafter  bag.ScaledPoint
	IsSpace    bool
	NoBreak    bool // Space that must not be a breakpoint (e.g. NBSP U+00A0)
	Hyphenate  bool
	// UnsafeToBreak is HarfBuzz' glyph flag of the same name: breaking the
	// text before this glyph and shaping the two parts separately can give
	// a different result, because a lookup or the kerning spans the
	// position. All glyphs of a cluster have the same flag.
	UnsafeToBreak bool
}

// Shaping is how a run of text was shaped: its features and the letter
// spacing added after each glyph. The variations belong to the font's face. The glyphs of the run share it,
// so that a part of the run can be shaped again the same way, as a ligature
// that is set apart at a hyphenation point.
type Shaping struct {
	Features      []ot.Feature
	LetterSpacing bag.ScaledPoint
	// Hyphen is the text that ends a line at a hyphenation point of the run,
	// "" for none. Nil is the font's Hyphenchar.
	Hyphen *string
}

// MissingGlyphFunc is called when a character cannot be found in the font.
// The arguments are the font face and the rune that is missing.
type MissingGlyphFunc func(face *pdf.Face, r rune)

// Font is the main structure of a font instance
type Font struct {
	Face             *pdf.Face
	Hyphenchar       Atom
	SpaceChar        Atom
	Space            bag.ScaledPoint
	SpaceStretch     bag.ScaledPoint
	SpaceShrink      bag.ScaledPoint
	Size             bag.ScaledPoint
	Depth            bag.ScaledPoint
	Mag              float64
	MissingGlyphFunc MissingGlyphFunc
	// Ascent, Descent and LineGap are the face's hhea ascender, descender
	// and line gap at Size, all positive, or the source's overrides of them
	// (frontend.MetricsOverride). hhea is a starting point: browsers on
	// Windows use the OS/2 win metrics instead unless USE_TYPO_METRICS is set.
	Ascent, Descent, LineGap bag.ScaledPoint
	// ContentAscent and ContentDescent are the font's content area at Size,
	// both positive: the box browsers paint an inline background over (CSS
	// 2.1 §10.6.1). They are the hhea ascender and descender, or the OS/2
	// typographic ascender and descender when the face sets USE_TYPO_METRICS
	// (fsSelection bit 7), without the line gap, or the source's overrides
	// of the ascent and descent (frontend.MetricsOverride), as CSS's
	// ascent-override and descent-override change the content area too.
	ContentAscent, ContentDescent bag.ScaledPoint
	// Slant is a synthetic oblique: the horizontal shear, tan of the angle,
	// the text matrix applies to an upright face standing in for an italic
	// the family was not cut with. 0 for a face drawn as it is.
	Slant float64
	// ink caches GlyphHasInk per glyph. It lives with the font, so a
	// finished document and its faces are not kept by a global cache.
	ink map[int]bool
}

// NewFont creates a new font instance.
func NewFont(face *pdf.Face, size bag.ScaledPoint) *Font {
	f := face.OTFace()
	// Scale raw metrics to PDF units (1000 units per em)
	scale := 1000.0 / float64(f.Upem())
	ascend := float64(f.Ascender()) * scale
	descend := float64(-f.Descender()) * scale
	factor := size.ToPT() / (ascend + descend)
	fnt := &Font{
		Space:        size * 333 / 1000,
		SpaceStretch: size * 167 / 1000,
		SpaceShrink:  size * 111 / 1000,
		Size:         size,
		Face:         face,
		Mag:          float64(size) / float64(face.UnitsPerEM),
		Depth:        bag.ScaledPointFromFloat(factor * descend),
		Ascent:       bag.ScaledPointFromFloat(size.ToPT() * ascend / 1000),
		Descent:      bag.ScaledPointFromFloat(size.ToPT() * descend / 1000),
		LineGap:      bag.ScaledPointFromFloat(size.ToPT() * max(0, float64(f.LineGap())*scale) / 1000),
	}
	fnt.ContentAscent, fnt.ContentDescent = fnt.Ascent, fnt.Descent
	if os2 := os2Of(f); os2 != nil && os2.FsSelection&useTypoMetrics != 0 && os2.STypoAscender-os2.STypoDescender > 0 {
		fnt.ContentAscent = bag.ScaledPointFromFloat(size.ToPT() * float64(os2.STypoAscender) * scale / 1000)
		fnt.ContentDescent = bag.ScaledPointFromFloat(size.ToPT() * float64(-os2.STypoDescender) * scale / 1000)
	}
	hyphenchar := fnt.Shape("-", nil)
	if len(hyphenchar) == 1 {
		fnt.Hyphenchar = hyphenchar[0]
	}
	spacechar := fnt.Shape(" ", nil)
	if len(spacechar) == 1 {
		fnt.SpaceChar = spacechar[0]
		// Interword glue is the font's own space advance. The defaults set
		// above are cmr10's fontdimen2/3/4, which are right for that font
		// and wrong for every other one: TeX Gyre Heros designs its space
		// at 0.278em and Crimson Pro at 0.1875em, against the 0.333em
		// assumed here. Stretch and shrink keep the 1 : 1/2 : 1/3 ratios
		// those same defaults encode.
		//
		// A font without a space glyph shapes U+0020 to .notdef, whose
		// advance is arbitrary (Twemoji: 1em, a NotoColorEmoji subset:
		// 1.24em), so require a real glyph and keep the defaults otherwise.
		if adv := spacechar[0].Advance; adv > 0 && spacechar[0].Codepoint != 0 {
			fnt.Space = adv
			fnt.SpaceStretch = adv / 2
			fnt.SpaceShrink = adv / 3
		}
	}
	return fnt
}

// GlyphHasInk reports whether glyph gid of the font paints anything: color
// layers, a color bitmap or SVG, or an outline with an area. A space glyph
// in an ordinary font has none, the striped space of a color font does.
func (f *Font) GlyphHasInk(gid int) bool {
	if f == nil || f.Face == nil || gid == 0 {
		return false
	}
	if ink, ok := f.ink[gid]; ok {
		return ink
	}
	var ink bool
	if otFace := f.Face.OTFace(); otFace != nil {
		ink = otFace.GlyphHasInk(ot.GlyphID(gid))
	}
	if f.ink == nil {
		f.ink = make(map[int]bool)
	}
	f.ink[gid] = ink
	return ink
}

// useTypoMetrics is the USE_TYPO_METRICS bit of the OS/2 table's fsSelection.
const useTypoMetrics = 1 << 7

// os2Of returns the face's OS/2 table, or nil without one.
func os2Of(f *ot.Face) *ot.OS2 {
	if f == nil || f.Font == nil {
		return nil
	}
	data, err := f.Font.TableData(ot.TagOS2)
	if err != nil {
		return nil
	}
	os2, err := ot.ParseOS2(data)
	if err != nil {
		return nil
	}
	return os2
}

// Shape transforms the text into a slice of code points. A variable font
// is shaped at the variation settings of its face
// (pdf.Face.SetVariationSettings). Direction is guessed from the script.
func (f *Font) Shape(text string, features []ot.Feature) []Atom {
	return f.ShapeDir(text, features, ot.DirectionInvalid)
}

// ShapeDir is like Shape but takes an explicit text direction.
// Pass ot.DirectionInvalid to fall back to script-based guessing.
// For RTL scripts (Hebrew, Arabic) shaped with DirectionRTL, the returned
// atoms are in visual order (i.e. ready for left-to-right placement).
func (f *Font) ShapeDir(text string, features []ot.Feature, dir ot.Direction) []Atom {
	// empty paragraphs have ZERO WIDTH SPACE as a marker
	if text == "\u200B" {
		return []Atom{
			{
				IsSpace:    true,
				Advance:    bag.ScaledPoint(0),
				Components: text,
				Codepoint:  f.SpaceChar.Codepoint,
			},
		}
	}
	runes := []rune(text)
	buf := bufPool.Get().(*ot.Buffer)
	buf.Reset()
	buf.AddString(text)
	buf.Flags = ot.BufferFlagRemoveDefaultIgnorables

	if dir != ot.DirectionInvalid {
		buf.SetDirection(dir)
	}
	buf.GuessSegmentProperties()
	f.Face.Shaper.Shape(buf, features)
	glyphs := make([]Atom, 0, len(buf.Info))
	space := f.Face.Codepoint(' ')
	lenBufInfo := len(buf.Info)
	// HarfBuzz returns RTL output in reverse-logical (visual) order, so the
	// "next cluster" used to delimit a glyph's source text comes from the
	// previous buffer entry, not the next one.
	rtl := buf.Direction == ot.DirectionRTL
	for i, r := range buf.Info {
		char := runes[r.Cluster]
		adv := buf.Pos[i].XAdvance
		// The nominal advance is that of the face's instance, so for a
		// variable font only kerning goes into Kernafter.
		advanceWant := f.Face.HorizontalAdvance(r.GlyphID) * float32(f.Mag)

		if r.GlyphID == 0 && !unicode.IsSpace(char) && f.MissingGlyphFunc != nil {
			f.MissingGlyphFunc(f.Face, char)
		}

		if unicode.IsSpace(char) {
			if char != ' ' && unicode.Is(unicode.Zs, char) && f.Face.Codepoint(char) == 0 {
				// The font has no glyph for this space (U+2009 THIN SPACE,
				// U+2003 EM SPACE, ...), so the shaper put the space glyph
				// in and gave it the fallback width of the codepoint, one
				// fifth of an em for a thin space. The nominal advance would
				// be that of U+0020.
				advanceWant = float32(adv) * float32(f.Mag)
			}
			glyphs = append(glyphs, Atom{
				IsSpace:       true,
				NoBreak:       char == '\u00A0',
				Advance:       bag.ScaledPoint(advanceWant),
				Components:    string(char),
				Codepoint:     int(r.GlyphID),
				UnsafeToBreak: r.Flags&ot.GlyphFlagUnsafeToBreak != 0,
			})
		} else {
			var bdelta bag.ScaledPoint

			// only add kern if the next item is not a space
			if i < len(buf.Info)-1 {
				if int(buf.Info[i+1].GlyphID) != space {
					bdelta = bag.ScaledPoint(float64(int32(adv)-int32(f.Face.HorizontalAdvance(r.GlyphID))) * f.Mag)
				}
			}

			// Get GPOS positioning offsets and scale them
			xOffset := bag.ScaledPoint(float64(buf.Pos[i].XOffset) * f.Mag)
			yOffset := bag.ScaledPoint(float64(buf.Pos[i].YOffset) * f.Mag)

			g := Atom{
				Advance:   bag.ScaledPoint(advanceWant),
				Height:    f.Size - f.Depth,
				Depth:     f.Depth,
				XOffset:   xOffset,
				YOffset:   yOffset,
				Hyphenate: unicode.IsLetter(char),
				Codepoint: int(r.GlyphID),
				Kernafter: bdelta,

				UnsafeToBreak: r.Flags&ot.GlyphFlagUnsafeToBreak != 0,
			}
			endCluster := len(runes)
			if rtl {
				if i > 0 {
					endCluster = int(buf.Info[i-1].Cluster)
				}
			} else {
				if i < lenBufInfo-1 {
					endCluster = int(buf.Info[i+1].Cluster)
				}
			}
			// Defensive: if the shaper produced non-monotonic clusters
			// (e.g. caller-set Direction conflicts with the script's natural
			// direction), fall back to a single-rune source range instead of
			// panicking on an inverted slice.
			if endCluster <= int(r.Cluster) {
				endCluster = int(r.Cluster) + 1
				if endCluster > len(runes) {
					endCluster = len(runes)
				}
			}
			g.Components = string(runes[r.Cluster:endCluster])
			glyphs = append(glyphs, g)
		}
	}
	bufPool.Put(buf)
	return glyphs
}

// --- OpenType MATH accessors ----------------------------------------------
//
// These three methods expose the bits of the MATH table that the math layout
// engine in frontend/math needs. They live on *Font (not *Atom) because the
// data is per-font, not per-glyph-instance, and the math engine reads it
// lazily at layout time. There is no caching layer — every call walks one map
// lookup; that is cheap and avoids polluting the text-shaping hot path with
// math-specific allocations.

// MathConstantsFU returns the parsed OpenType MATH constants block in raw
// font units, or nil if the font has no MATH support. Callers are expected
// to scale the returned int16 values to bag.ScaledPoint themselves — that is
// done once per constant inside the layout engine via a small units helper,
// which keeps this accessor allocation-free.
func (f *Font) MathConstantsFU() *ot.MathConstants {
	if f == nil || f.Face == nil || f.Face.Shaper == nil {
		return nil
	}
	m := f.Face.Shaper.Math()
	if m == nil {
		return nil
	}
	return m.Constants()
}

// GlyphAdvance returns the advance width of the glyph as Shape assigns it
// to Atom.Advance and thus to Glyph.Width: the font's horizontal advance
// scaled by Mag. The PDF backend compares Glyph.Width against this value to
// detect a width the layout changed on purpose.
func (f *Font) GlyphAdvance(gid int) bag.ScaledPoint {
	if f == nil || f.Face == nil || f.Face.OTFace() == nil {
		return 0
	}
	return bag.ScaledPoint(f.Face.HorizontalAdvance(ot.GlyphID(gid)) * float32(f.Mag))
}

// ItalicCorrection returns the italic correction for the given glyph id, in
// scaled points. Used by the math engine to shift superscripts to the right
// past a slanted nucleus (TeXbook Appendix G rule 18a). Returns 0 if the font
// has no MATH support or the glyph has no entry.
func (f *Font) ItalicCorrection(gid int) bag.ScaledPoint {
	if f == nil || f.Face == nil || f.Face.Shaper == nil {
		return 0
	}
	m := f.Face.Shaper.Math()
	if m == nil {
		return 0
	}
	v := int32(m.ItalicCorrection(ot.GlyphID(gid)))
	if v == 0 {
		return 0
	}
	return bag.ScaledPoint(float64(v) * f.Mag)
}

// MathKernCorner returns the per-corner math kern for the given glyph at the
// given correction height (a vertical distance from the glyph baseline, in
// scaled points), as documented in OT MATH MathKernInfo. Used for sub- and
// superscript placement: top-right for sup, bottom-right for sub on the
// nucleus side; top-left / bottom-left on the script side.
//
// Returns 0 if the font has no MATH support, no kern entry exists for that
// corner, or the requested height falls below the first correction step
// (treated as zero kern by convention).
//
// The height is converted to FUnits via /Mag for the lookup; this matches
// how every other per-glyph metric in this file (XOffset, advance) is
// rescaled.
func (f *Font) MathKernCorner(gid int, corner ot.MathKernCorner, height bag.ScaledPoint) bag.ScaledPoint {
	if f == nil || f.Face == nil || f.Face.Shaper == nil || f.Mag == 0 {
		return 0
	}
	m := f.Face.Shaper.Math()
	if m == nil {
		return 0
	}
	// SP/Mag = FUnit. Clamp to int16 range; out-of-range heights mean "very
	// tall" → use the last kern step, which is the engine's intent anyway.
	hFU := int32(float64(height) / f.Mag)
	if hFU > 32767 {
		hFU = 32767
	} else if hFU < -32768 {
		hFU = -32768
	}
	k := int32(m.MathKern(ot.GlyphID(gid), corner, int16(hFU)))
	if k == 0 {
		return 0
	}
	return bag.ScaledPoint(float64(k) * f.Mag)
}
