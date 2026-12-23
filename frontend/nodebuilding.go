package frontend

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"maps"
	"os"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/color"
	"github.com/boxesandglue/boxesandglue/backend/document"
	"github.com/boxesandglue/boxesandglue/backend/font"
	"github.com/boxesandglue/boxesandglue/backend/lang"
	"github.com/boxesandglue/boxesandglue/backend/node"
	"github.com/boxesandglue/textshape/ot"
)

// FormatToVList is a function that gets collects typesetting material and gets
// executed when the hsize is known.
type FormatToVList func(bag.ScaledPoint) (*node.VList, error)

// SettingType represents a setting such as font weight or color.
type SettingType int

// FontWeight is the type which represents different font weights.
type FontWeight int

func (fw FontWeight) String() string {
	switch fw {
	case 100:
		return "Thin"
	case 200:
		return "Extra Light"
	case 300:
		return "Light"
	case 400:
		return "Normal"
	case 500:
		return "Medium"
	case 600:
		return "SemiBold"
	case 700:
		return "Bold"
	case 800:
		return "Ultra Bold"
	case 900:
		return "Black"
	default:
		return fmt.Sprintf("fontweight %d", fw)
	}
}

const (
	// FontWeight100 is commonly named “Thin”.
	FontWeight100 FontWeight = 100
	// FontWeight200 is commonly named “Extra Light”.
	FontWeight200 FontWeight = 200
	// FontWeight300 is commonly named “Light”.
	FontWeight300 FontWeight = 300
	// FontWeight400 is commonly named “Normal”.
	FontWeight400 FontWeight = 400
	// FontWeight500 is commonly named “Medium”.
	FontWeight500 FontWeight = 500
	// FontWeight600 is commonly named “Semi Bold”.
	FontWeight600 FontWeight = 600
	// FontWeight700 is commonly named Bold”.
	FontWeight700 FontWeight = 700
	// FontWeight800 is commonly named “Ultra Bold”.
	FontWeight800 FontWeight = 800
	// FontWeight900 is commonly named “Black”.
	FontWeight900 FontWeight = 900
)

// FontStyle is the type which represents different font styles such as italic or oblique.
type FontStyle int

func (fs FontStyle) String() string {
	switch fs {
	case FontStyleNormal:
		return "normal"
	case FontStyleItalic:
		return "italic"
	case FontStyleOblique:
		return "oblique"
	default:
		return "???"
	}
}

const (
	// FontStyleNormal is an upright font.
	FontStyleNormal FontStyle = iota
	// FontStyleItalic is an italicized font.
	FontStyleItalic
	// FontStyleOblique is an upright font tilted by an angle.
	FontStyleOblique
)

// TextDecorationLine is a set of text-decoration lines. The lines combine with
// |, as CSS's text-decoration-line takes several at once ("underline
// line-through").
type TextDecorationLine int

const (
	// TextDecorationLineNone means no line
	TextDecorationLineNone TextDecorationLine = 0
	// TextDecorationUnderline is a simple underlining
	TextDecorationUnderline TextDecorationLine = 1 << (iota - 1)
	// TextDecorationOverline has a line above
	TextDecorationOverline
	// TextDecorationLineThrough is a strike out
	TextDecorationLineThrough
)

// textDecorationLines are the single lines a TextDecorationLine set is made of.
var textDecorationLines = []TextDecorationLine{TextDecorationUnderline, TextDecorationOverline, TextDecorationLineThrough}

// TextDecoration is one text decoration: a set of lines drawn in one style and
// colour. A nil Color takes the text colour of the run, CSS's `currentColor`.
type TextDecoration struct {
	Line  TextDecorationLine
	Style TextDecorationStyle
	Color *color.Color
}

// TextDecorationStyle is the CSS text-decoration-style property: how the
// decoration line is drawn.
type TextDecorationStyle int

const (
	// TextDecorationStyleSolid is a single unbroken line, the CSS default.
	TextDecorationStyleSolid TextDecorationStyle = iota
	// TextDecorationStyleDouble is two parallel lines.
	TextDecorationStyleDouble
	// TextDecorationStyleDotted is a dotted line.
	TextDecorationStyleDotted
	// TextDecorationStyleDashed is a dashed line.
	TextDecorationStyleDashed
	// TextDecorationStyleWavy is a wavy line.
	TextDecorationStyleWavy
)

// WhiteSpace is the CSS white-space property (CSS Text 3 §3). It controls two
// independent things at this level: whether a space keeps its exact glyph
// advance, and whether a line may break at one. Whether runs of whitespace
// collapse at all is decided earlier, when the text is extracted from the
// markup.
type WhiteSpace int

const (
	// WhiteSpaceNormal collapses whitespace and breaks lines at spaces.
	WhiteSpaceNormal WhiteSpace = iota
	// WhiteSpaceNowrap collapses whitespace but never breaks at a space.
	WhiteSpaceNowrap
	// WhiteSpacePre keeps every space at its own width and never breaks at one.
	WhiteSpacePre
	// WhiteSpacePreWrap keeps every space at its own width but may break at one.
	WhiteSpacePreWrap
	// WhiteSpacePreLine collapses spaces but keeps newlines as forced breaks.
	WhiteSpacePreLine
)

// keepsSpaceWidth reports whether a space renders at its own glyph advance
// rather than the font's inter-word default.
func (ws WhiteSpace) keepsSpaceWidth() bool {
	return ws == WhiteSpacePre || ws == WhiteSpacePreWrap
}

// breaksAtSpace reports whether a line may break at a space. `pre` and
// `nowrap` do not wrap at all, which also means no hyphenation break.
func (ws WhiteSpace) breaksAtSpace() bool {
	return ws != WhiteSpacePre && ws != WhiteSpaceNowrap
}

// fixedWidthSpace reports whether s is a space separator (Unicode category
// Zs) with a width of its own, which is every one but U+0020 SPACE and
// U+00A0 NO-BREAK SPACE, and whether a line may break after it. UAX #14
// puts U+2007 FIGURE SPACE and U+202F NARROW NO-BREAK SPACE in class GL
// (no break), the others in class BA (break after).
func fixedWidthSpace(s string) (fixed, breakable bool) {
	r, size := utf8.DecodeRuneInString(s)
	if size != len(s) || r == ' ' || r == ' ' || !unicode.Is(unicode.Zs, r) {
		return false, false
	}
	return true, r != ' ' && r != ' '
}

// BorderStyle represents the HTML border styles such as solid, dashed, ...
type BorderStyle uint

const (
	// BorderStyleNone is no border
	BorderStyleNone BorderStyle = iota
	// BorderStyleSolid is a solid line
	BorderStyleSolid
	// BorderStyleDashed is a line of dashes, see StrokeBorder.
	BorderStyleDashed
	// BorderStyleDotted is a line of round dots, see StrokeBorder.
	BorderStyleDotted
)

const (
	// SettingDummy is a no op.
	SettingDummy SettingType = iota
	// SettingBox signals that this text element contains items that should be arranged vertically.
	SettingBox
	// SettingBackgroundColor sets the background color, a *color.Color or a
	// color name. It paints a box behind the runs of the Text on each of its
	// lines, on a child Text as on the paragraph's own Text. A host that paints
	// the background of the block itself leaves it off the paragraph's Text.
	SettingBackgroundColor
	// SettingBorderBottomWidth sets the bottom border width.
	SettingBorderBottomWidth
	// SettingBorderLeftWidth sets the left border width.
	SettingBorderLeftWidth
	// SettingBorderRightWidth sets the right border width.
	SettingBorderRightWidth
	// SettingBorderTopWidth sets the top border width.
	SettingBorderTopWidth
	// SettingBorderBottomColor sets the bottom border color.
	SettingBorderBottomColor
	// SettingBorderLeftColor sets the left border color.
	SettingBorderLeftColor
	// SettingBorderRightColor sets the right border color.
	SettingBorderRightColor
	// SettingBorderTopColor sets the top border color.
	SettingBorderTopColor
	// SettingBorderBottomStyle sets the bottom border style.
	SettingBorderBottomStyle
	// SettingBorderLeftStyle sets the left border style.
	SettingBorderLeftStyle
	// SettingBorderRightStyle sets the right border style.
	SettingBorderRightStyle
	// SettingBorderTopStyle sets the top border style.
	SettingBorderTopStyle
	// SettingBorderTopLeftRadius sets the top left radius (x and y are the same).
	SettingBorderTopLeftRadius
	// SettingBorderTopRightRadius sets the top right radius (x and y are the same).
	SettingBorderTopRightRadius
	// SettingBorderBottomLeftRadius sets the bottom left radius (x and y are the same).
	SettingBorderBottomLeftRadius
	// SettingBorderBottomRightRadius sets the bottom right radius (x and y are the same).
	SettingBorderBottomRightRadius
	// SettingBorderCollapse selects the border model of a table, a
	// BorderModel value. Only tables read it.
	SettingBorderCollapse
	// SettingBorderSpacingHorizontal is the horizontal distance between the
	// cells of a table in the separated borders model (bag.ScaledPoint).
	SettingBorderSpacingHorizontal
	// SettingBorderSpacingVertical is the vertical distance between the
	// cells of a table in the separated borders model (bag.ScaledPoint).
	SettingBorderSpacingVertical
	// SettingColor sets a predefined color.
	SettingColor
	// SettingColumnWidth sets the width of a table column (for col elements).
	SettingColumnWidth
	// SettingColspan sets the number of columns a table cell spans.
	SettingColspan
	// SettingDebug can contain debugging information
	SettingDebug
	// SettingDest defines a named PDF destination (anchor) for internal links.
	SettingDest
	// SettingElementID carries the source element's id so consumers can map a
	// laid-out node back to the markup it came from. Unlike SettingDest it has
	// no effect on the PDF.
	SettingElementID
	// SettingFontExpansion is the amount of expansion / shrinkage allowed. Value is a float between 0 (no expansion) and 1 (100% of the glyph width).
	SettingFontExpansion
	// SettingFontFamily selects a font family.
	SettingFontFamily
	// SettingFontFamilyStack carries the full CSS-prioritised font-family
	// list ([]*FontFamily) for per-glyph coverage fallback. SettingFontFamily
	// holds the first entry of the same list and remains the canonical
	// single-family setting; the stack is consulted only when at least two
	// resolvable families are present, so single-family inputs take the
	// single-shape path unchanged.
	SettingFontFamilyStack
	// SettingFontWeight represents a font weight setting.
	SettingFontWeight
	// SettingFontVariationSettings contains variable font axis values (e.g., "wght" -> 700).
	SettingFontVariationSettings
	// SettingHAlign sets the horizontal alignment of the paragraph.
	SettingHAlign
	// SettingHAlignLast sets the horizontal alignment of the last line of the
	// paragraph and of a line before a forced break, CSS text-align-last.
	// HAlignDefault leaves them to SettingHAlign, a justified paragraph sets
	// them at the start.
	SettingHAlignLast
	// SettingHangingPunctuation sets the margin protrusion.
	SettingHangingPunctuation
	// SettingHeight sets the height of a box if it should be vertically aligned.
	SettingHeight
	// SettingHyperlink defines an external hyperlink.
	SettingHyperlink
	// SettingIndentLeft inserts a left margin
	SettingIndentLeft
	// SettingIndentLeftRows determines the number of rows to be indented (positive value), or the number of rows not indented (negative values). 0 means all rows.
	SettingIndentLeftRows
	// SettingIndentRight narrows the line from the right without moving where it starts.
	SettingIndentRight
	// SettingIndentRightRows selects the rows SettingIndentRight applies to, with the same sign convention as SettingIndentLeftRows.
	SettingIndentRightRows
	// SettingLeader contains the leader pattern string (e.g. ".") for TeX-style leaders.
	SettingLeader
	// SettingLeading determines the distance between two base lines (line height).
	SettingLeading
	// SettingLetterSpacing adds extra space between glyphs (CSS letter-spacing).
	SettingLetterSpacing
	// SettingMarginBottom sets the bottom margin.
	SettingMarginBottom
	// SettingMarginLeft sets the left margin.
	SettingMarginLeft
	// SettingMarginRight sets the right margin.
	SettingMarginRight
	// SettingMarginTop sets the top margin.
	SettingMarginTop
	// SettingOpenTypeFeature allows the user to (de)select OpenType features such as ligatures.
	SettingOpenTypeFeature
	// SettingPageBreakAfter controls page breaking after this element ("auto", "always", "avoid").
	SettingPageBreakAfter
	// SettingPageBreakBefore controls page breaking before this element ("auto", "always", "avoid").
	SettingPageBreakBefore
	// SettingPaddingBottom is the bottom padding.
	SettingPaddingBottom
	// SettingPaddingLeft is the left hand padding.
	SettingPaddingLeft
	// SettingPaddingRight is the right hand padding.
	SettingPaddingRight
	// SettingShiftX moves the block's outer origin horizontally
	// without affecting its formatting width. Used by htmlbag to
	// implement CSS position: relative offsets (left/right). The
	// vlist builder reads this and adds the value to the resulting
	// VList's ShiftX.
	SettingShiftX
	// SettingPaddingTop is the top padding.
	SettingPaddingTop
	// SettingPrerenderedVListID references a pre-rendered VList stored in CSSBuilder.PendingVLists.
	SettingPrerenderedVListID
	// SettingPrepend contains a node list which should be prepended to the list.
	SettingPrepend
	// SettingPreserveWhitespace makes a monospace paragraph with newlines.
	SettingPreserveWhitespace
	// SettingRowspan sets the number of rows a table cell spans.
	SettingRowspan
	// SettingSize sets the font size.
	SettingSize
	// SettingStyle represents a font style such as italic or normal.
	SettingStyle
	// SettingTabSizeSpaces is the amount of spaces for a tab.
	SettingTabSizeSpaces
	// SettingTabSize is the tab width.
	SettingTabSize
	// SettingTabStops are the positions tabs advance to ([]TabStop), measured
	// from the paragraph's start edge. A tab moves to the first stop past the
	// text before it; after the last stop it has the width of SettingTabSize
	// or SettingTabSizeSpaces. With stops a tab is kept whatever the
	// white-space mode.
	SettingTabStops
	// SettingTextDecorationLine sets underline
	SettingTextDecorationLine
	// SettingWidth sets alternative widths for the text.
	SettingWidth
	// SettingVAlign sets the vertical alignment. A height should be set.
	SettingVAlign
	// SettingYOffset shifts the glyph.
	SettingYOffset
	// SettingDirection sets the writing direction of a paragraph (DirectionLTR
	// or DirectionRTL). If unset, the direction is auto-detected from the
	// paragraph content using the Unicode Bidi algorithm (UAX#9).
	SettingDirection
	// SettingLanguage selects the hyphenation language for a Text element. The
	// value is a *lang.Lang. When set on a sub-Text whose language differs
	// from the parent, Mknodes emits node.Lang markers around the sub-Text so
	// the Hyphenate walker switches patterns for that run. CSS-level
	// `hyphens: none` is encoded by setting SettingLanguage to a no-op
	// language (see frontend.GetLanguage for unknown tags).
	SettingLanguage
	// SettingHyphens carries the CSS Text 3 `hyphens` keyword (string:
	// "auto", "manual", or "none"). It controls only the soft-hyphen
	// (U+00AD) behaviour; pattern-based hyphenation is governed by
	// SettingLanguage. "auto" / unset / "manual" insert a Disc at every
	// U+00AD; "none" drops U+00AD silently.
	SettingHyphens
	// SettingHyphenCharacter is the string that ends a line at a hyphenation
	// point, CSS hyphenate-character, at soft hyphens as well. "" sets none,
	// nil the font's hyphen.
	SettingHyphenCharacter
	// SettingHyphenPenalty carries the Knuth-Plass hyphen penalty as int.
	// Lower values encourage hyphenation, higher discourage. TeX default
	// is 50; lower (5–25) helps long compound words in German typesetting,
	// higher (200+) discourages hyphenation in narrow English columns.
	// 0 is a value too, unlike the HyphenPenalty option, where it keeps
	// the default.
	SettingHyphenPenalty
	// SettingLinebreakTolerance carries node.LinebreakSettings.Tolerance as
	// float64: the largest adjustment ratio a line may have, how far its
	// spaces may stretch as a multiple of their stretchability. Higher
	// values accept looser lines. It is a ratio, not a badness as TeX's
	// \tolerance: TeX's 200 is a ratio of about 1.26 and its 10000 one of
	// about 4.64. The default is 4; set higher per paragraph or per element
	// to give the line breaker more room (e.g. for narrow columns or text
	// with few hyphenation opportunities). 0 accepts only lines that fit
	// exactly, unlike the Tolerance option, where it keeps the default; a
	// negative value is ignored.
	SettingLinebreakTolerance
	// SettingLinebreakEmergencyStretch carries
	// node.LinebreakSettings.EmergencyStretch, TeX's \emergencystretch, as
	// bag.ScaledPoint: extra stretch for every line in a last pass of the
	// line breaker. That pass runs only when the paragraph cannot be broken
	// within the tolerance without an emergency line (e.g. very long words
	// in narrow columns), and a line that needs the stretch comes out
	// loose. Default 0 disables it. Typical values are 1–3em of the body
	// font size.
	SettingLinebreakEmergencyStretch
	// SettingRaggedStretch (bag.ScaledPoint) is the stretch of the glue
	// that fills a ragged line (text aligned left, right or centered), as
	// \RaggedRightRightskip 0pt plus 2em of LaTeX's ragged2e: a centered
	// line gets half of it on each side. The glue then fills a short line
	// only reluctantly, so the line breaker evens out the right edge and
	// hyphenates where that helps, which it never does with the default 0,
	// infinite stretch as in TeX's \raggedright. The last line of the
	// paragraph and a line before a forced break keep infinite stretch, the
	// spaces of the paragraph neither stretch nor shrink. A justified
	// paragraph ignores it, and so does one whose last line is justified
	// (SettingHAlignLast): that line needs the stretch of the spaces.
	// Typical values are 1–3em of the font size.
	SettingRaggedStretch
	// SettingHalfLeading selects the leading model for a paragraph (bool).
	// When true, the leading (line height minus the line's natural
	// Height+Depth) is distributed into each line box, half above and half
	// below (CSS 2.1 section 10.8.1). When false or unset, the extra space
	// is emitted as glue after each line (the TeX-flavored default).
	// Routed through htmlbag's CSS property -bag-leading-model.
	SettingHalfLeading
	// SettingItalicCorrection enables the heuristic kern between directly
	// adjacent glyph runs of a slanted and an upright font (bool).
	SettingItalicCorrection
	// SettingWhiteSpace is the CSS white-space property (a WhiteSpace value).
	// It decides two things about a space: whether it keeps its exact glyph
	// advance, and whether a line may break there.
	SettingWhiteSpace
	// SettingTextDecorationStyle is how a decoration line is drawn (a
	// TextDecorationStyle value).
	SettingTextDecorationStyle
	// SettingTextDecorationColor is the decoration line's colour. Unset means
	// CSS's `currentColor`: the line takes the text colour.
	SettingTextDecorationColor
	// SettingIndentStart is a logical indent at the line-start edge (CSS
	// text-indent): the left in an LTR paragraph, the right in an RTL one.
	// It is resolved to SettingIndentLeft or SettingIndentRight once the
	// paragraph direction is known; a physical indent already set on that
	// side wins.
	SettingIndentStart
	// SettingIndentStartRows selects the rows SettingIndentStart applies
	// to, with the same sign convention as SettingIndentLeftRows. Unset
	// means the first row.
	SettingIndentStartRows
	// SettingIndentLeftSteps ([]node.IndentStep) is a left inset that
	// changes from row to row, see node.LinebreakSettings.IndentSteps. It
	// replaces SettingIndentLeft and SettingIndentLeftRows.
	SettingIndentLeftSteps
	// SettingIndentRightSteps ([]node.IndentStep) is SettingIndentLeftSteps
	// for the right inset.
	SettingIndentRightSteps
	// SettingSynthesizeStyle is CSS's font-synthesis-style (bool): true
	// answers an italic or oblique the family lacks with its upright slanted
	// by SyntheticSlant, false with the upright as it is. Unset leaves the
	// family's default (FontFamily.SetSynthesizeStyle).
	SettingSynthesizeStyle
	// SettingLineModel places each line of a paragraph in its line box by a
	// caller's model (a node.LineModel), in place of the leading model
	// SettingHalfLeading selects. Read at the paragraph level.
	SettingLineModel
	// SettingLineShift raises the glyphs by a length (a bag.ScaledPoint,
	// negative lowers), as SettingYOffset does, and records it as each
	// glyph's LineShift, so a LineModel can move the run's share of the line
	// with it. The built-in leading treats it as a YOffset.
	SettingLineShift
	// SettingHorizontalScale draws the glyphs of a run narrower or wider by
	// a fixed factor (a float64, 0.9 is 90%), as a word processor's
	// character scale does. The glyph advances, kerns and spaces of the run
	// are scaled, so the line breaker sees the width the run takes on the
	// page. Font expansion applies on top of it.
	SettingHorizontalScale
	// SettingBackgroundArea chooses the box an inline background
	// (SettingBackgroundColor) is painted over, a
	// BackgroundArea. The default is BackgroundAreaEmBox. The box is that
	// of the child Text's own font, as CSS takes an inline box's content
	// area from its own font: text nested in another family or size, or a
	// glyph from a fallback font, does not change it. A line model that
	// implements node.BackgroundAreaModel decides the box instead.
	SettingBackgroundArea
	// SettingBreaker chooses where a paragraph breaks among its legal
	// breakpoints (a node.Breaker), in place of Knuth-Plass, as
	// node.LinebreakSettings.Breaker. Read at the paragraph level.
	SettingBreaker
	// SettingRecordLineTrims (bool) has FormatParagraph record each line's
	// trims (node.LineTrimStart and node.LineTrimEnd) against the
	// paragraph's own font, which it loads as its glyphs would if no glyph
	// has yet. Read at the paragraph level. Unset records nothing.
	SettingRecordLineTrims
	// SettingTextDecorations ([]TextDecoration) are decorations of a run in
	// addition to the one SettingTextDecorationLine, SettingTextDecorationStyle
	// and SettingTextDecorationColor describe. Each is drawn with its own style
	// and colour, so a struck span inside an underlined one keeps both lines:
	// in CSS the decorations of the ancestors propagate to a descendant, its
	// own do not replace them. A child text that sets the list replaces the
	// parent's, as with any setting, so it has to hold the ancestors' entries.
	SettingTextDecorations
	// SettingUnicodeBidi (UnicodeBidi) is the CSS property unicode-bidi of a
	// Text. On a child Text, embed, isolate, bidi-override, isolate-override
	// and plaintext put the text between the bidi control characters of
	// UAX#9 in the direction of the child (SettingDirection, else the one of
	// its parent); plaintext isolates it with the direction of its first
	// strong character. On the paragraph's own Text, plaintext sets the
	// paragraph direction from the first strong character even when
	// SettingDirection is set, and the two overrides override the whole
	// paragraph. The setting is not inherited by child texts, as in CSS.
	SettingUnicodeBidi
	// SettingStructure (*document.StructureElement) makes the glyphs of the
	// text the content of that element in tagged PDF (PDF/UA): they get
	// marked-content sequences of their own inside the one of the block,
	// across lines and pages. The caller links the element into the
	// structure tree. Child texts inherit it.
	SettingStructure
	// SettingWordSpacing (bag.ScaledPoint) is added to the width of every
	// word space, U+0020 and U+00A0, as CSS word-spacing does; a negative
	// value narrows them. The limits of SettingWordSpacingLimits stay
	// where they are relative to the new width. Child texts inherit it.
	SettingWordSpacing
	// SettingWordSpacingLimits (WordSpacing) sets the natural width of a
	// word space and how far a justified line may shrink and stretch it,
	// as factors of the font's space width. Child texts inherit it.
	SettingWordSpacingLimits
	// SettingActualText (string) is the text the glyphs of a child Text
	// stand for, when they show it transformed, in capitals for one. Text
	// extraction reads it instead of the glyphs: the PDF gets it as the
	// /ActualText of a marked-content span around them (ISO 32000-2
	// §14.9.4). A child Text does not inherit it; on the Text Mknodes is
	// called with it has no effect.
	SettingActualText
)

// WordSpacing holds the minimum, natural and maximum width of a word space
// as factors of the font's space width, the values typesetting programs
// call minimum, desired and maximum word spacing. Opt is the width in
// ragged text, a justified line may shrink the space to Min and stretches
// it up to Max before it counts as loose. Max is no hard limit: a line
// that cannot be filled otherwise stretches further.
type WordSpacing struct {
	Min, Opt, Max float64
}

// wordSpace returns the natural width, stretch and shrink of a word space
// in fnt for the limits ws, the font's own values when ws is nil. A limit
// on the wrong side of Opt counts as Opt: the space then does not stretch
// or shrink.
func wordSpace(fnt *font.Font, scaled func(bag.ScaledPoint) bag.ScaledPoint, ws *WordSpacing) (width, stretch, shrink bag.ScaledPoint) {
	if ws == nil {
		return scaled(fnt.Space), scaled(fnt.SpaceStretch), scaled(fnt.SpaceShrink)
	}
	space := scaled(fnt.Space)
	width = bag.MultiplyFloat(space, ws.Opt)
	if ws.Max > ws.Opt {
		stretch = bag.MultiplyFloat(space, ws.Max-ws.Opt)
	}
	if ws.Min < ws.Opt {
		shrink = bag.MultiplyFloat(space, ws.Opt-max(ws.Min, 0))
	}
	return width, stretch, shrink
}

// DefaultWordSpacing is the word spacing without SettingWordSpacingLimits:
// the space width, shrinking by a third and stretching by a half, the
// ratios of TeX's cmr10.
var DefaultWordSpacing = WordSpacing{Min: 2.0 / 3.0, Opt: 1, Max: 1.5}

// UnicodeBidi is a value of SettingUnicodeBidi, see CSS Writing Modes 3
// §2.2.
type UnicodeBidi int

const (
	// UnicodeBidiNormal opens no level of its own.
	UnicodeBidiNormal UnicodeBidi = iota
	// UnicodeBidiEmbed opens an embedding (LRE or RLE ... PDF).
	UnicodeBidiEmbed
	// UnicodeBidiIsolate opens an isolate (LRI or RLI ... PDI): the text
	// inside does not affect the text around it and vice versa.
	UnicodeBidiIsolate
	// UnicodeBidiBidiOverride opens an override (LRO or RLO ... PDF): every
	// character inside takes the direction of the text.
	UnicodeBidiBidiOverride
	// UnicodeBidiIsolateOverride is an isolate with an override inside it.
	UnicodeBidiIsolateOverride
	// UnicodeBidiPlaintext is an isolate whose direction is the one of its
	// first strong character (FSI ... PDI); on a paragraph it sets the
	// paragraph direction that way.
	UnicodeBidiPlaintext
)

func (ub UnicodeBidi) String() string {
	switch ub {
	case UnicodeBidiNormal:
		return "normal"
	case UnicodeBidiEmbed:
		return "embed"
	case UnicodeBidiIsolate:
		return "isolate"
	case UnicodeBidiBidiOverride:
		return "bidi-override"
	case UnicodeBidiIsolateOverride:
		return "isolate-override"
	case UnicodeBidiPlaintext:
		return "plaintext"
	}
	return fmt.Sprintf("UnicodeBidi(%d)", int(ub))
}

// BackgroundArea is the box an inline background covers vertically. CSS 2.1
// §10.6.1 leaves the height of an inline box's content area to the user agent:
// the em box or the font's ascender and descender.
type BackgroundArea int

const (
	// BackgroundAreaEmBox is the em box: the font size above the baseline
	// less the font's depth, and that depth below it.
	BackgroundAreaEmBox BackgroundArea = iota
	// BackgroundAreaAscentDescent is the content area browsers paint
	// (font.Font.ContentAscent and ContentDescent): the face's hhea ascender above the baseline
	// and its descender below it, or the OS/2 typographic ascender and
	// descender when the face sets USE_TYPO_METRICS, without the line gap.
	BackgroundAreaAscentDescent
)

// Direction describes the writing direction of a paragraph.
type Direction int

const (
	// DirectionLTR is left-to-right writing direction.
	DirectionLTR Direction = iota
	// DirectionRTL is right-to-left writing direction (Hebrew, Arabic, ...).
	DirectionRTL
)

func (d Direction) String() string {
	switch d {
	case DirectionLTR:
		return "ltr"
	case DirectionRTL:
		return "rtl"
	default:
		return fmt.Sprintf("Direction(%d)", int(d))
	}
}

func (st SettingType) String() string {
	var settingName string
	switch st {
	case SettingBackgroundColor:
		settingName = "SettingBackgroundColor"
	case SettingBorderBottomColor:
		settingName = "SettingBorderBottomColor"
	case SettingBorderBottomLeftRadius:
		settingName = "SettingBorderBottomLeftRadius"
	case SettingBorderBottomRightRadius:
		settingName = "SettingBorderBottomRightRadius"
	case SettingBorderBottomStyle:
		settingName = "SettingBorderBottomStyle"
	case SettingBorderBottomWidth:
		settingName = "SettingBorderBottomWidth"
	case SettingBorderLeftColor:
		settingName = "SettingBorderLeftColor"
	case SettingBorderLeftStyle:
		settingName = "SettingBorderLeftStyle"
	case SettingBorderLeftWidth:
		settingName = "SettingBorderLeftWidth"
	case SettingBorderRightColor:
		settingName = "SettingBorderRightColor"
	case SettingBorderRightStyle:
		settingName = "SettingBorderRightStyle"
	case SettingBorderRightWidth:
		settingName = "SettingBorderRightWidth"
	case SettingBorderTopColor:
		settingName = "SettingBorderTopColor"
	case SettingBorderTopLeftRadius:
		settingName = "SettingBorderTopLeftRadius"
	case SettingBorderTopRightRadius:
		settingName = "SettingBorderTopRightRadius"
	case SettingBorderCollapse:
		settingName = "SettingBorderCollapse"
	case SettingBorderSpacingHorizontal:
		settingName = "SettingBorderSpacingHorizontal"
	case SettingBorderSpacingVertical:
		settingName = "SettingBorderSpacingVertical"
	case SettingBorderTopStyle:
		settingName = "SettingBorderTopStyle"
	case SettingBorderTopWidth:
		settingName = "SettingBorderTopWidth"
	case SettingBox:
		settingName = "SettingBox"
	case SettingColor:
		settingName = "SettingColor"
	case SettingColumnWidth:
		settingName = "SettingColumnWidth"
	case SettingColspan:
		settingName = "SettingColspan"
	case SettingDebug:
		settingName = "SettingDebug"
	case SettingDest:
		settingName = "SettingDest"
	case SettingElementID:
		settingName = "SettingElementID"
	case SettingFontExpansion:
		settingName = "SettingFontExpansion"
	case SettingFontFamily:
		settingName = "SettingFontFamily"
	case SettingFontFamilyStack:
		settingName = "SettingFontFamilyStack"
	case SettingFontWeight:
		settingName = "SettingFontWeight"
	case SettingFontVariationSettings:
		settingName = "SettingFontVariationSettings"
	case SettingHAlign:
		settingName = "SettingHAlign"
	case SettingHAlignLast:
		settingName = "SettingHAlignLast"
	case SettingHangingPunctuation:
		settingName = "SettingHangingPunctuation"
	case SettingHeight:
		settingName = "SettingHeight"
	case SettingHyperlink:
		settingName = "SettingHyperlink"
	case SettingIndentLeft:
		settingName = "SettingIndentLeft"
	case SettingIndentLeftRows:
		settingName = "SettingIndentLeftRows"
	case SettingIndentRight:
		settingName = "SettingIndentRight"
	case SettingIndentRightRows:
		settingName = "SettingIndentRightRows"
	case SettingLeader:
		settingName = "SettingLeader"
	case SettingLeading:
		settingName = "SettingLeading"
	case SettingLetterSpacing:
		settingName = "SettingLetterSpacing"
	case SettingMarginBottom:
		settingName = "SettingMarginBottom"
	case SettingMarginLeft:
		settingName = "SettingMarginLeft"
	case SettingMarginRight:
		settingName = "SettingMarginRight"
	case SettingMarginTop:
		settingName = "SettingMarginTop"
	case SettingOpenTypeFeature:
		settingName = "SettingOpenTypeFeature"
	case SettingPageBreakAfter:
		settingName = "SettingPageBreakAfter"
	case SettingPageBreakBefore:
		settingName = "SettingPageBreakBefore"
	case SettingPaddingBottom:
		settingName = "SettingPaddingBottom"
	case SettingPaddingLeft:
		settingName = "SettingPaddingLeft"
	case SettingPaddingRight:
		settingName = "SettingPaddingRight"
	case SettingPaddingTop:
		settingName = "SettingPaddingTop"
	case SettingShiftX:
		settingName = "SettingShiftX"
	case SettingPrerenderedVListID:
		settingName = "SettingPrerenderedVListID"
	case SettingPrepend:
		settingName = "SettingPrepend"
	case SettingPreserveWhitespace:
		settingName = "SettingPreserveWhitespace"
	case SettingWhiteSpace:
		settingName = "SettingWhiteSpace"
	case SettingTextDecorationStyle:
		settingName = "SettingTextDecorationStyle"
	case SettingTextDecorationColor:
		settingName = "SettingTextDecorationColor"
	case SettingIndentStart:
		settingName = "SettingIndentStart"
	case SettingIndentStartRows:
		settingName = "SettingIndentStartRows"
	case SettingIndentLeftSteps:
		settingName = "SettingIndentLeftSteps"
	case SettingIndentRightSteps:
		settingName = "SettingIndentRightSteps"
	case SettingRowspan:
		settingName = "SettingRowspan"
	case SettingSize:
		settingName = "SettingSize"
	case SettingStyle:
		settingName = "SettingStyle"
	case SettingTabSize:
		settingName = "SettingTabSize"
	case SettingTabSizeSpaces:
		settingName = "SettingTabSizeSpaces"
	case SettingTabStops:
		settingName = "SettingTabStops"
	case SettingTextDecorationLine:
		settingName = "SettingTextDecorationLine"
	case SettingTextDecorations:
		settingName = "SettingTextDecorations"
	case SettingUnicodeBidi:
		settingName = "SettingUnicodeBidi"
	case SettingStructure:
		settingName = "SettingStructure"
	case SettingVAlign:
		settingName = "SettingVAlign"
	case SettingWidth:
		settingName = "SettingWidth"
	case SettingYOffset:
		settingName = "SettingYOffset"
	case SettingDirection:
		settingName = "SettingDirection"
	case SettingLanguage:
		settingName = "SettingLanguage"
	case SettingHyphens:
		settingName = "SettingHyphens"
	case SettingHyphenCharacter:
		settingName = "SettingHyphenCharacter"
	case SettingHyphenPenalty:
		settingName = "SettingHyphenPenalty"
	case SettingLinebreakTolerance:
		settingName = "SettingLinebreakTolerance"
	case SettingLinebreakEmergencyStretch:
		settingName = "SettingLinebreakEmergencyStretch"
	case SettingRaggedStretch:
		settingName = "SettingRaggedStretch"
	case SettingHalfLeading:
		settingName = "SettingHalfLeading"
	case SettingItalicCorrection:
		settingName = "SettingItalicCorrection"
	case SettingSynthesizeStyle:
		settingName = "SettingSynthesizeStyle"
	case SettingLineModel:
		settingName = "SettingLineModel"
	case SettingLineShift:
		settingName = "SettingLineShift"
	case SettingHorizontalScale:
		settingName = "SettingHorizontalScale"
	case SettingBackgroundArea:
		settingName = "SettingBackgroundArea"
	case SettingBreaker:
		settingName = "SettingBreaker"
	case SettingRecordLineTrims:
		settingName = "SettingRecordLineTrims"
	case SettingWordSpacing:
		settingName = "SettingWordSpacing"
	case SettingWordSpacingLimits:
		settingName = "SettingWordSpacingLimits"
	case SettingActualText:
		settingName = "SettingActualText"
	default:
		settingName = fmt.Sprintf("%d", st)
	}
	return settingName
}

// TypesettingSettings is a set of settings for text rendering.
type TypesettingSettings map[SettingType]any

// Text associates all items with the given settings. Items can be text
// (string), images, other instances of Text or nodes. Text behaves like a span
// in HTML or it just contains a collection of Go strings.
type Text struct {
	Settings TypesettingSettings
	Items    []any
}

// NewText returns an initialized text element.
func NewText() *Text {
	te := Text{}
	te.Settings = make(TypesettingSettings, 32)
	te.Items = make([]any, 0, 4)
	return &te
}

// DebugTextToFile writes an XML representation of the Text to the filename. It
// overwrites the file if it already exists.
func DebugTextToFile(filename string, ts *Text) error {
	w, err := os.Create(filename)
	if err != nil {
		return err
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	debugText(ts, enc)
	enc.Flush()
	return w.Close()
}

// DebugText returns an XML representation of the Text structure.
func DebugText(ts *Text) string {
	w := new(bytes.Buffer)
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	debugText(ts, enc)
	enc.Flush()
	w.WriteString("\n")
	return w.String()
}

func debugText(ts *Text, enc *xml.Encoder) {
	var err error
	start := xml.StartElement{}
	start.Name = xml.Name{Local: "text"}
	if dbg, ok := ts.Settings[SettingDebug]; ok {
		start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "debug"}, Value: fmt.Sprint(dbg)})
	}
	fields := []int{}
	for field := range ts.Settings {
		fields = append(fields, int(field))
	}
	sort.Ints(fields)

	for _, field := range fields {
		k := SettingType(field)
		v := ts.Settings[k]
		showSetting := true
		switch t := v.(type) {
		case int:
			if t == 0 {
				showSetting = false
			}
		case []string:
			if len(t) == 0 {
				showSetting = false
			}
		case uint:
			if t == 0 {
				showSetting = false
			}
		case bag.ScaledPoint:
			if t == 0 {
				showSetting = false
			}
		case *color.Color:
			if t == nil {
				showSetting = false
			}
		case BorderStyle:
			if t == 0 {
				showSetting = false
			}
		case TextDecorationLine:
			if t == 0 {
				showSetting = false
			}
		case []TextDecoration:
			if len(t) == 0 {
				showSetting = false
			}
		case HangingPunctuation:
			if t == 0 {
				showSetting = false
			}
		case FontWeight:
			if t == 0 {
				showSetting = false
			}
		case *FontFamily:
			if t == nil {
				showSetting = false
			} else {
				v = t.Name
			}
		}
		switch k {
		case SettingPrepend:
			v = node.StringValue(v.(node.Node))
		case SettingPreserveWhitespace:
			if v == false {
				showSetting = false
			}
		case SettingWhiteSpace:
			if v == WhiteSpaceNormal {
				showSetting = false
			}
		case SettingTabSizeSpaces:
			if v == 4 {
				showSetting = false
			}
		case SettingDebug:
			showSetting = false
		}

		if showSetting {
			start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: strings.TrimPrefix(fmt.Sprint(k), "Setting")}, Value: fmt.Sprint(v)})
		}
	}
	if err = enc.EncodeToken(start); err != nil {
		panic(err)
	}
	for _, itm := range ts.Items {
		switch t := itm.(type) {
		case *Text:
			debugText(t, enc)
		case *Table:
			startTable := xml.StartElement{Name: xml.Name{Local: "Table"}}
			enc.EncodeToken(startTable)
			for _, row := range t.Rows {
				startRow := xml.StartElement{Name: xml.Name{Local: "Row"}}
				enc.EncodeToken(startRow)

				for _, col := range row.Cells {
					startCell := xml.StartElement{Name: xml.Name{Local: "Cell"}}
					enc.EncodeToken(startCell)
					for _, v := range col.Contents {
						switch t := v.(type) {
						case *Text:
							debugText(t, enc)
						default:
							startUnknown := xml.StartElement{Name: xml.Name{Local: "Unknown"}}
							enc.EncodeToken(startUnknown)
							enc.EncodeToken(startUnknown.End())

						}
					}
					enc.EncodeToken(startCell.End())
				}
				enc.EncodeToken(startRow.End())
			}
			enc.EncodeToken(startTable.End())
		case string:
			enc.EncodeToken(xml.CharData(t))
		case *node.VList:
			enc.EncodeToken(xml.CharData(node.DebugToString(t)))
		case *node.Image:
			startImg := xml.StartElement{}
			startImg.Name = xml.Name{Local: "Image"}
			enc.EncodeToken(startImg)
			enc.EncodeToken(startImg.End())
		default:
			panic(fmt.Sprintf("unknown type %T", t))
		}
	}
	if err = enc.EncodeToken(start.End()); err != nil {
		panic(err)
	}
}

func (ts *Text) String() string {
	ret := []string{}
	ret = append(ret, "Settings:")
	for k, v := range ts.Settings {
		ret = append(ret, fmt.Sprintf("%s:%v", k, v))
	}
	ret = append(ret, fmt.Sprintf("\nitems(len %d)", len(ts.Items)))
	for _, itm := range ts.Items {
		ret = append(ret, fmt.Sprintf("%s", itm))
	}
	return strings.Join(ret, " ")
}

// Options collects the TypesettingOption for FormatParagraph.
type Options struct {
	Fontfamily       *FontFamily
	Language         *lang.Lang
	Alignment        HorizontalAlignment
	LastAlignment    HorizontalAlignment
	Fontsize         bag.ScaledPoint
	hsize            bag.ScaledPoint
	HyphenPenalty    int
	IndentLeft       bag.ScaledPoint
	IndentLeftRows   int
	IndentRight      bag.ScaledPoint
	IndentRightRows  int
	IndentLeftSteps  []node.IndentStep
	IndentRightSteps []node.IndentStep
	Leading          bag.ScaledPoint
	Tolerance        float64
	EmergencyStretch bag.ScaledPoint
}

// TypesettingOption controls the formatting of the paragraph.
type TypesettingOption func(*Options)

// Leading sets the distance between two baselines in a paragraph.
func Leading(leading bag.ScaledPoint) TypesettingOption {
	return func(p *Options) {
		p.Leading = leading
	}
}

// Language sets the default language for the whole paragraph (used for
// hyphenation).
func Language(language *lang.Lang) TypesettingOption {
	return func(p *Options) {
		p.Language = language
	}
}

// HyphenPenalty sets the penalty for hyphenating words. Higher values
// discourage hyphenation, preferring to stretch/shrink spaces instead.
// Default is 50. Values around 200-1000 reduce hyphenation noticeably.
// A value of 10000 effectively disables hyphenation.
func HyphenPenalty(penalty int) TypesettingOption {
	return func(p *Options) {
		p.HyphenPenalty = penalty
	}
}

// Tolerance sets the largest adjustment ratio a line may have, how far its
// spaces may stretch as a multiple of their stretchability (see
// node.LinebreakSettings.Tolerance). Default is 4.0. Higher values allow
// looser lines, which may be needed for narrow columns or text with few
// hyphenation opportunities.
func Tolerance(tolerance float64) TypesettingOption {
	return func(p *Options) {
		p.Tolerance = tolerance
	}
}

// EmergencyStretch sets extra stretch for every line in a last pass of the
// line breaker, TeX's \emergencystretch (see
// node.LinebreakSettings.EmergencyStretch). That pass runs only when the
// paragraph cannot be broken within the tolerance without an emergency
// line, an overfull or too loose one; a line that needs the stretch comes
// out loose. It helps narrow columns containing long words. Default is 0
// (disabled). Typical values are 1–3em of the body font size.
func EmergencyStretch(es bag.ScaledPoint) TypesettingOption {
	return func(p *Options) {
		p.EmergencyStretch = es
	}
}

// FontSize sets the font size for the paragraph.
func FontSize(size bag.ScaledPoint) TypesettingOption {
	return func(p *Options) {
		p.Fontsize = size
	}
}

// IndentRight narrows the line from the right by size for the given rows,
// leaving the start of the line where it is.
func IndentRight(size bag.ScaledPoint, rows int) TypesettingOption {
	return func(p *Options) {
		p.IndentRight = size
		p.IndentRightRows = rows
	}
}

// IndentLeft sets the left indent.
func IndentLeft(size bag.ScaledPoint, rows int) TypesettingOption {
	return func(p *Options) {
		p.IndentLeft = size
		p.IndentLeftRows = rows
	}
}

// Family sets the font family for the paragraph.
func Family(fam *FontFamily) TypesettingOption {
	return func(p *Options) {
		p.Fontfamily = fam
	}
}

// HorizontalAlign sets the horizontal alignment for a paragraph.
func HorizontalAlign(a HorizontalAlignment) TypesettingOption {
	return func(p *Options) {
		p.Alignment = a
	}
}

// resolveLogicalAlignment maps the alignment value carried on a paragraph
// to a physical HorizontalAlignment, given the paragraph's resolved
// direction. Two distinct defaults serve different aufrufer-worlds:
//
//   - HAlignDefault is the Go zero value and means "no SettingHAlign was
//     ever set" — i.e. a TeX-style API caller. These get full justification
//     regardless of direction.
//   - HAlignStart / HAlignEnd are CSS Text 3 §7 logical keywords. They
//     resolve direction-aware so that "text-align: start" produces the
//     line-start edge of the inline axis (left for LTR, right for RTL).
//     htmlbag funnels here for unstyled HTML so Arabic blocks are right-
//     aligned and Latin blocks are left-aligned without explicit opt-in.
//
// Physical keywords (HAlignLeft / HAlignRight / HAlignCenter / HAlignJustified)
// pass through unchanged — they are author-set and must not flip on direction.
func resolveLogicalAlignment(a HorizontalAlignment, dir Direction) HorizontalAlignment {
	switch a {
	case HAlignStart:
		if dir == DirectionRTL {
			return HAlignRight
		}
		return HAlignLeft
	case HAlignEnd:
		if dir == DirectionRTL {
			return HAlignLeft
		}
		return HAlignRight
	case HAlignDefault:
		return HAlignJustified
	}
	return a
}

// ParagraphInfo contains information about the whole paragraph and each line.
type ParagraphInfo struct {
	Widths []bag.ScaledPoint
	Height bag.ScaledPoint
	Depth  bag.ScaledPoint
}

// stripLeadingTrailingGlue removes collapsible whitespace (Glue and Kern
// nodes) from the start and end of a node list. This implements CSS
// white-space collapsing. Non-breaking spaces (Penalty 10000 + Glue),
// padding kerns, and StartStop nodes (colors, hyperlinks) are preserved and
// stepped over so that whitespace inside spans at the paragraph's edge is
// removed without losing inline padding or span markers.
func stripLeadingTrailingGlue(head, tail node.Node, keepTabs bool) (node.Node, node.Node) {
	isTab := func(n node.Node) bool {
		g, ok := n.(*node.Glue)
		return keepTabs && ok && g.Subtype == node.GlueTab
	}
	// The margin and the padding of an inline box are not white space,
	// they stay.
	isPadding := isInlineEdge
	// Strip leading Glue/Kern, stepping over StartStop nodes and the
	// kerns of inline box edges. Stop at a Penalty (protects NBSP) or any
	// other content node.
leadingLoop:
	for cur := head; cur != nil; {
		if isTab(cur) {
			break leadingLoop
		}
		if isPadding(cur) {
			cur = cur.Next()
			continue
		}
		switch cur.(type) {
		case *node.StartStop:
			cur = cur.Next()
			continue
		case *node.Glue, *node.Kern:
			next := cur.Next()
			head = node.DeleteFromList(head, cur)
			cur = next
			continue
		}
		break leadingLoop
	}
	if head == nil {
		return nil, nil
	}
	tail = node.Tail(head)

	// Strip trailing Glue/Kern, stepping over StartStop nodes and padding
	// kerns. If a Glue is preceded by a Penalty(10000), it is a
	// non-breaking space — stop and keep both.
trailingLoop:
	for cur := tail; cur != nil; {
		if isTab(cur) {
			break trailingLoop
		}
		if isPadding(cur) {
			cur = cur.Prev()
			continue
		}
		switch cur.(type) {
		case *node.StartStop:
			cur = cur.Prev()
			continue
		case *node.Glue:
			if p, ok := cur.Prev().(*node.Penalty); ok && p.Penalty >= 10000 {
				// NBSP: Penalty + Glue pair, keep it
				break trailingLoop
			}
			prev := cur.Prev()
			head = node.DeleteFromList(head, cur)
			cur = prev
			continue
		case *node.Kern:
			prev := cur.Prev()
			head = node.DeleteFromList(head, cur)
			cur = prev
			continue
		}
		break trailingLoop
	}
	if head == nil {
		return nil, nil
	}
	tail = node.Tail(head)
	return head, tail
}

// preventBreakBeforeClosingPunctuation walks the node list and, for every
// glyph that must not start a line (closing brackets, closing quotation
// marks), neutralises every break-opportunity that immediately precedes it
// by inserting a Penalty(10000) before each preceding Glue/Disc until the
// previous glyph (or list start). Without this pass, an inline-padding glue
// from a <code>/<span> right before a ")" is a valid breakpoint and the
// linebreaker happily wraps the bracket onto the next line — visible e.g.
// as "…CSS @bottom-center\n), and a Lua…". Stretch/shrink contributions of
// the glue itself are preserved; only the breakability is removed.
func preventBreakBeforeClosingPunctuation(head node.Node) node.Node {
	for n := head; n != nil; n = n.Next() {
		g, ok := n.(*node.Glyph)
		if !ok || !isLineStartForbidden(g.Components) {
			continue
		}
		p := n.Prev()
	walkBack:
		for p != nil {
			prev := p.Prev()
			switch p.(type) {
			case *node.Glyph:
				break walkBack
			case *node.Glue, *node.Disc:
				if pn, ok := prev.(*node.Penalty); !(ok && pn.Penalty >= 10000) {
					pen := node.NewPenalty()
					pen.Penalty = 10000
					head = node.InsertBefore(head, p, pen)
				}
				p = prev
			default:
				// Kern, StartStop, Lang and similar non-breaking markers —
				// keep walking back through them.
				p = prev
			}
		}
	}
	return head
}

// isLineStartForbidden returns true for characters that should never appear
// at the start of a line: closing brackets and closing quotation marks. The
// list mirrors Unicode "Pe" (Punctuation, Close) plus the closing members of
// the "Pf" (Final Punctuation) category in widespread typographic use.
func isLineStartForbidden(s string) bool {
	r := []rune(s)
	if len(r) != 1 {
		return false
	}
	switch r[0] {
	case ')', ']', '}',
		'›', // ›  single right-pointing angle quotation mark
		'»', // »  right-pointing double angle quotation mark
		'’', // ’  right single quotation mark
		'”', // ”  right double quotation mark
		'」', // 」 right corner bracket
		'』', // 』 right white corner bracket
		'〉', // 〉 right angle bracket
		'》', // 》 right double angle bracket
		'】', // 】 right black lenticular bracket
		'〕': // 〕 right tortoise shell bracket
		return true
	}
	return false
}

// paragraphPrep carries the output of prepareParagraph: the hyphenated
// horizontal node list of a paragraph plus the linebreak settings derived
// from the Text settings. When the paragraph resolves without line breaking
// (empty content, a single StartStop node, or a table), done is true and
// early holds the finished VList.
type paragraphPrep struct {
	hlist          node.Node
	ls             *node.LinebreakSettings
	pi             *ParagraphInfo
	paragraphLevel uint8
	done           bool
	early          *node.VList
}

// FormatParagraph creates a rectangular text from the data stored in the
// Paragraph. It applies hyphenation to the node list.
func (fe *Document) FormatParagraph(te *Text, hsize bag.ScaledPoint, opts ...TypesettingOption) (*node.VList, *ParagraphInfo, error) {
	bag.Logger.Log(context.Background(), -8, "FormatParagraph")
	prep, err := fe.prepareParagraph(te, hsize, opts...)
	if err != nil {
		return nil, prep.pi, err
	}
	if prep.done {
		stampElementID(prep.early, te)
		return prep.early, prep.pi, nil
	}
	return fe.breakPrepared(te, prep)
}

// breakPrepared runs the line breaker on a prepared paragraph and applies
// the post-linebreak steps. The node list of prep is consumed.
func (fe *Document) breakPrepared(te *Text, prep *paragraphPrep) (*node.VList, *ParagraphInfo, error) {
	pi := prep.pi
	vlist, info := node.Linebreak(prep.hlist, prep.ls)
	for _, inf := range info {
		pi.Widths = append(pi.Widths, inf.Width)
	}
	// A link that runs over a line end gets a pair of its own per line.
	splitLinksAtLineEnds(vlist)
	// UAX#9 L1 (trailing-whitespace reset) and L2-L4 (visual reorder) per
	// line. Pure-LTR paragraphs are handled by the helper as a fast no-op.
	bidiReorderVList(vlist, prep.paragraphLevel)

	for _, cb := range fe.postLinebreakCallback {
		vlist = cb(vlist)
	}
	if htt, ok := te.Settings[SettingHeight]; ok {
		if ht, ok := htt.(bag.ScaledPoint); ok {
			moreHeight := ht - vlist.Height - vlist.Depth
			topGlue := node.NewGlue()
			bottomGlue := node.NewGlue()
			valign := VAlignMiddle
			if vat, ok := te.Settings[SettingVAlign]; ok {
				if va, ok := vat.(VerticalAlignment); ok {
					valign = va
				}
			}
			switch valign {
			case VAlignTop:
				bottomGlue.Width = moreHeight
			case VAlignBottom:
				topGlue.Width = moreHeight
			default:
				bottomGlue.Width = moreHeight / 2
				topGlue.Width = moreHeight / 2
			}
			var head node.Node
			if topGlue.Width != 0 {
				head = topGlue
			}
			head = node.InsertAfter(head, head, vlist)
			if bottomGlue.Width != 0 {
				head = node.InsertAfter(head, vlist, bottomGlue)
			}
			vlist = node.Vpack(head)
			vlist.Attributes = node.H{"origin": "FormatParagraph, setHeight"}
		}
	}
	stampElementID(vlist, te)
	return vlist, pi, nil
}

// stampElementID copies the element id of te onto the box built for it.
func stampElementID(vl *node.VList, te *Text) {
	id, ok := te.Settings[SettingElementID].(string)
	if !ok || id == "" || vl == nil {
		return
	}
	if vl.Attributes == nil {
		vl.Attributes = node.H{}
	}
	vl.Attributes["id"] = id
}

// ParagraphTailStep describes an already-consumed prefix of a paragraph from
// a previous formatting pass: the paragraph was broken at Width and the first
// Lines of the resulting lines were placed.
//
// Settings holds what was in force for that pass but is not on the Text any
// more, such as the per-row indent a float beside the paragraph imposed on
// its first lines. They are applied for the reproduction of that pass only
// and removed again afterwards, so the remainder is broken without them.
type ParagraphTailStep struct {
	Width    bag.ScaledPoint
	Lines    int
	Settings TypesettingSettings
}

// applyStepSettings puts the settings of a tail step onto the Text and returns
// the function that takes them off again, restoring whatever value a key had
// before.
func applyStepSettings(te *Text, settings TypesettingSettings) func() {
	if len(settings) == 0 {
		return func() {}
	}
	type saved struct {
		key   SettingType
		value any
		had   bool
	}
	var prev []saved
	for k, v := range settings {
		old, had := te.Settings[k]
		prev = append(prev, saved{k, old, had})
		te.Settings[k] = v
	}
	return func() {
		for _, s := range prev {
			if s.had {
				te.Settings[s.key] = s.value
			} else {
				delete(te.Settings, s.key)
			}
		}
	}
}

// nodeSequence collects the nodes of a horizontal list in order. The slice
// preserves the pre-linebreak order even after node.Linebreak has re-linked
// the nodes into lines.
func nodeSequence(head node.Node) []node.Node {
	var seq []node.Node
	for n := head; n != nil; n = n.Next() {
		seq = append(seq, n)
	}
	return seq
}

// FormatParagraphTail reformats the not-yet-placed remainder of a paragraph
// whose leading lines were already placed at one or more other widths. Each
// step reproduces the deterministic line break of an earlier pass to locate
// the text position after its consumed lines; the text from that position on
// is then broken at hsize. Used by pagination when an automatic page break
// switches to a page with a different content width, so the rest of a
// straddling paragraph can flow at the new width.
//
// The reproduction relies on FormatParagraph being deterministic and on the
// prepared node list having the same length in every pass (Mknodes restores
// consumed settings after recursing). If the paragraph resolves without line
// breaking or a position cannot be located, an error is returned and the
// caller should keep the lines from the previous pass.
func (fe *Document) FormatParagraphTail(te *Text, steps []ParagraphTailStep, hsize bag.ScaledPoint, opts ...TypesettingOption) (*node.VList, error) {
	// prepareParagraph consumes SettingPaddingLeft (it becomes the paragraph
	// indent). Restore it after every pass so each pass sees the same input.
	paddingLeft, hasPaddingLeft := te.Settings[SettingPaddingLeft]
	restorePadding := func() {
		if hasPaddingLeft {
			te.Settings[SettingPaddingLeft] = paddingLeft
		}
	}

	startIdx := 0
	for _, step := range steps {
		if step.Lines <= 0 {
			continue
		}
		restoreStep := applyStepSettings(te, step.Settings)
		prep, err := fe.prepareParagraph(te, step.Width, opts...)
		restorePadding()
		restoreStep()
		if err != nil {
			return nil, err
		}
		if prep.done {
			return nil, fmt.Errorf("FormatParagraphTail: paragraph has no line-broken content")
		}
		order := nodeSequence(prep.hlist)
		if startIdx >= len(order) {
			return nil, fmt.Errorf("FormatParagraphTail: start position %d beyond node list", startIdx)
		}
		start := order[startIdx]
		start.SetPrev(nil)
		_, bps := node.Linebreak(start, prep.ls)
		if step.Lines >= len(bps) {
			return nil, fmt.Errorf("FormatParagraphTail: %d lines consumed but pass has only %d lines", step.Lines, len(bps))
		}
		pos := bps[step.Lines-1].Position
		idx := -1
		for i := startIdx; i < len(order); i++ {
			if order[i] == pos {
				idx = i
				break
			}
		}
		if idx < 0 {
			return nil, fmt.Errorf("FormatParagraphTail: breakpoint not found in node sequence")
		}
		// The next line starts after the break node. Mirror node.Linebreak's
		// line-start rule: when the break happened at a Disc that is followed
		// by a Glue (a word boundary), the Glue is skipped as well.
		next := idx + 1
		if _, isDisc := pos.(*node.Disc); isDisc && next < len(order) {
			if _, isGlue := order[next].(*node.Glue); isGlue {
				next++
			}
		}
		startIdx = next
	}

	prep, err := fe.prepareParagraph(te, hsize, opts...)
	restorePadding()
	if err != nil {
		return nil, err
	}
	if prep.done {
		return nil, fmt.Errorf("FormatParagraphTail: paragraph has no line-broken content")
	}
	order := nodeSequence(prep.hlist)
	if startIdx >= len(order) {
		return nil, fmt.Errorf("FormatParagraphTail: start position %d beyond node list", startIdx)
	}
	start := order[startIdx]
	start.SetPrev(nil)
	vlist, _ := node.Linebreak(start, prep.ls)
	splitLinksAtLineEnds(vlist)
	bidiReorderVList(vlist, prep.paragraphLevel)
	for _, cb := range fe.postLinebreakCallback {
		vlist = cb(vlist)
	}
	return vlist, nil
}

// prepareParagraph runs the paragraph pipeline up to (but not including) the
// line breaker: settings resolution, Mknodes, hyphenation and the linebreak
// settings assembly. FormatParagraph and FormatParagraphTail share it.
func (fe *Document) prepareParagraph(te *Text, hsize bag.ScaledPoint, opts ...TypesettingOption) (*paragraphPrep, error) {
	if len(te.Items) == 0 {
		g := node.NewGlue()
		g.Attributes = node.H{"origin": "empty list in FormatParagraph"}
		return &paragraphPrep{done: true, early: node.Vpack(g)}, nil
	}
	p := fe.paragraphOptions(te, hsize, opts...)
	pi := ParagraphInfo{}
	if len(te.Items) > 0 {
		if tbl, ok := te.Items[0].(*Table); ok {
			if sWd, ok := te.Settings[SettingWidth]; ok {
				if wd, ok := sWd.(string); ok {
					if wd == "100%" {
						tbl.Stretch = true
					}
				}
			}
			tbl.MaxWidth = hsize
			vls, err := fe.BuildTable(tbl)
			for _, vl := range vls {
				pi.Widths = append(pi.Widths, vl.Width)
				pi.Height += vl.Height
			}
			if err != nil {
				return &paragraphPrep{pi: &pi}, err
			}
			vl := vls[0]
			return &paragraphPrep{done: true, early: vl, pi: &pi}, nil
		}
	}
	// CSS list-style-position: outside, see setOutsideMarkerAnchor.
	if prep, ok := te.Settings[SettingPrepend]; ok {
		if hbox, ok := prep.(*node.HList); ok {
			setOutsideMarkerAnchor(hbox, p)
		}
	}

	var hlist, tail node.Node
	var err error

	hlist, tail, err = fe.Mknodes(te)
	if err != nil {
		return &paragraphPrep{}, err
	}
	if hlist == nil {
		return &paragraphPrep{done: true, early: node.NewVList()}, nil
	}

	// A single start stop node (like a PDF dest)
	if _, ok := hlist.(*node.StartStop); ok && hlist.Next() == nil {
		return &paragraphPrep{done: true, early: node.Vpack(hlist)}, nil
	}

	// Strip leading and trailing whitespace (Glue/Kern) for CSS-conformant
	// behavior: spaces at the start/end of a paragraph should not appear.
	// With tab stops a tab at either end positions text, or a leader.
	_, hasTabStops := te.Settings[SettingTabStops]
	hlist, tail = stripLeadingTrailingGlue(hlist, tail, hasTabStops)
	if hlist == nil {
		return &paragraphPrep{done: true, early: node.NewVList()}, nil
	}

	// A background on the paragraph's own Text paints the runs of all its
	// lines, as on a child Text (issue #105). A host that paints the block
	// behind the paragraph, as htmlbag does for CSS, does not set it there.
	if col := fe.backgroundColorOf(te.Settings[SettingBackgroundColor]); col != nil {
		bgStart := fe.inlineBackgroundStart(te, col)
		bgStop := inlineBackgroundStop(bgStart)
		hlist = node.InsertBefore(hlist, hlist, bgStart)
		node.InsertAfter(hlist, tail, bgStop)
		tail = bgStop
	}

	if ic, ok := te.Settings[SettingItalicCorrection].(bool); ok && ic {
		applyItalicCorrection(hlist)
	}

	Hyphenate(hlist, p.Language)
	hlist = preventBreakBeforeClosingPunctuation(hlist)
	node.AppendLineEndAfter(hlist, tail)

	ls := fe.linebreakSettings(te, p)
	if p.Alignment != HAlignJustified {
		setRigidSpaces(hlist, ls)
	}
	// The UAX#9 paragraph embedding level (0 = LTR, 1 = RTL) drives the
	// per-line bidi reorder after line breaking.
	var paragraphLevel uint8
	if dir, ok := te.Settings[SettingDirection]; ok {
		if d, ok := dir.(Direction); ok && d == DirectionRTL {
			paragraphLevel = 1
		}
	}
	return &paragraphPrep{hlist: hlist, ls: ls, pi: &pi, paragraphLevel: paragraphLevel}, nil
}

// setRigidSpaces sets a ragged paragraph at its natural width, as plain TeX's
// \raggedright sets rigid spaces: its interword glue loses its shrink, and its
// glyphs are not condensed. CSS Text 3 §6.1 lets only justified text be
// stretched or shrunk. The stretch goes too when the edge glue that fills the
// line has finite stretch (SettingRaggedStretch); infinite stretch there
// leaves none to the spaces anyway.
func setRigidSpaces(hlist node.Node, ls *node.LinebreakSettings) {
	ls.FontExpansion = 0
	finite := isFiniteFill(ls.LineStartGlue) || isFiniteFill(ls.LineEndGlue)
	for n := hlist; n != nil; n = n.Next() {
		if g, ok := n.(*node.Glue); ok && g.Subtype == node.GlueDefault {
			if g.ShrinkOrder == node.StretchNormal {
				g.Shrink = 0
			}
			if finite && g.StretchOrder == node.StretchNormal {
				g.Stretch = 0
			}
		}
	}
}

// isFiniteFill reports whether g is an alignment glue with finite stretch.
func isFiniteFill(g *node.Glue) bool {
	return g != nil && g.Stretch > 0 && g.StretchOrder == node.StretchNormal
}

// paragraphOptions resolves the typesetting options of a paragraph from the
// document defaults, the settings of te and opts. It consumes
// SettingPaddingLeft (it becomes the indent), stores a detected RTL
// direction in te.Settings and applies a font size or family given in opts
// to te.Settings.
func (fe *Document) paragraphOptions(te *Text, hsize bag.ScaledPoint, opts ...TypesettingOption) *Options {
	p := &Options{
		Language: fe.Doc.DefaultLanguage,
		hsize:    hsize,
	}
	// SettingLanguage on the paragraph wins over the document default. Sub-Text
	// language switches are handled by Mknodes via node.Lang markers.
	if v, ok := te.Settings[SettingLanguage]; ok {
		if ll, ok := v.(*lang.Lang); ok && ll != nil {
			p.Language = ll
		}
	}
	if ha, ok := te.Settings[SettingHAlign]; ok {
		if ha != nil {
			p.Alignment = ha.(HorizontalAlignment)
		} else {
			p.Alignment = HAlignDefault
		}
	}
	if la, ok := te.Settings[SettingHAlignLast].(HorizontalAlignment); ok {
		p.LastAlignment = la
	}
	// Resolve paragraph direction. An explicit SettingDirection wins; otherwise
	// auto-detect from the paragraph text using UAX#9. The resolved direction
	// is propagated to all child Text nodes via Mknodes.
	if ub, _ := te.Settings[SettingUnicodeBidi].(UnicodeBidi); ub == UnicodeBidiPlaintext {
		// CSS Writing Modes 3 §2.2: plaintext takes the base direction
		// from the text, not from the direction property.
		te.Settings[SettingDirection] = detectParagraphDirection(te)
	} else if _, ok := te.Settings[SettingDirection]; !ok {
		if d := detectParagraphDirection(te); d == DirectionRTL {
			te.Settings[SettingDirection] = DirectionRTL
		}
	}
	// Resolve logical text-align (start/end) to physical (left/right) once
	// the paragraph direction is known. CSS Text 3 §7: "start" maps to the
	// line-start edge and "end" to the line-end edge of the inline-axis,
	// which are direction-dependent. CSS-default "text-align: start" thus
	// produces left-aligned LTR paragraphs and right-aligned RTL paragraphs
	// without any extra opt-in from the caller.
	paraDir := DirectionLTR
	if dir, ok := te.Settings[SettingDirection]; ok {
		if d, ok := dir.(Direction); ok {
			paraDir = d
		}
	}
	p.Alignment = resolveLogicalAlignment(p.Alignment, paraDir)
	if p.LastAlignment != HAlignDefault {
		p.LastAlignment = resolveLogicalAlignment(p.LastAlignment, paraDir)
	}
	// Apply indent/margin settings from Text settings
	if il, ok := te.Settings[SettingIndentLeft]; ok {
		p.IndentLeft = il.(bag.ScaledPoint)
	}
	if ilr, ok := te.Settings[SettingIndentLeftRows]; ok {
		p.IndentLeftRows = ilr.(int)
	}
	if ir, ok := te.Settings[SettingIndentRight]; ok {
		p.IndentRight = ir.(bag.ScaledPoint)
	}
	if irr, ok := te.Settings[SettingIndentRightRows]; ok {
		p.IndentRightRows = irr.(int)
	}
	if steps, ok := te.Settings[SettingIndentLeftSteps].([]node.IndentStep); ok {
		p.IndentLeftSteps = steps
	}
	if steps, ok := te.Settings[SettingIndentRightSteps].([]node.IndentStep); ok {
		p.IndentRightSteps = steps
	}
	// A logical start indent (text-indent) goes to whichever edge the
	// line starts at. The linebreaker's insets are physical, one value per
	// side, so a physical indent already set on that side is kept and the
	// logical one dropped; that is also what keeps a float's band intact.
	if is, ok := te.Settings[SettingIndentStart]; ok {
		rows := 1
		if r, ok := te.Settings[SettingIndentStartRows].(int); ok {
			rows = r
		}
		if paraDir == DirectionRTL {
			if p.IndentRight == 0 {
				p.IndentRight = is.(bag.ScaledPoint)
				p.IndentRightRows = rows
			}
		} else if p.IndentLeft == 0 {
			p.IndentLeft = is.(bag.ScaledPoint)
			p.IndentLeftRows = rows
		}
	}
	// Use padding-left as indent for all rows (HTML list behavior).
	// Consume and delete from te.Settings so Mknodes does not also apply
	// it as an inline padding-left glue at the start of the paragraph —
	// padding-left at the block level becomes IndentLeft, the inline-glue
	// path is reserved for child Texts (e.g. <code>, <span>).
	if pl, ok := te.Settings[SettingPaddingLeft]; ok {
		if p.IndentLeft == 0 {
			p.IndentLeft = pl.(bag.ScaledPoint)
			p.IndentLeftRows = 0 // 0 means all rows
		}
		delete(te.Settings, SettingPaddingLeft)
	}
	for _, opt := range opts {
		opt(p)
	}
	if p.Fontsize != 0 {
		te.Settings[SettingSize] = p.Fontsize
	}
	if p.Fontfamily != nil {
		te.Settings[SettingFontFamily] = p.Fontfamily
	}
	return p
}

// setOutsideMarkerAnchor stores the anchor for a list marker painted in the
// gutter (CSS list-style-position: outside) on the marker hbox. The hbox
// carrying Attributes["outside-marker"]=true comes from htmlbag's <li>
// renderer.
//
// LTR: anchor = p.IndentLeft. The hbox itself contains a -ListPaddingLeft
// glue that places the marker glyph in the left gutter (X = -ListPaddingLeft
// from the anchor).
//
// RTL: anchor = the line's right content edge, which is p.hsize less any
// right inset (IndentRight moves that edge inwards). The hbox uses a
// mirrored +ListPaddingLeft trailing glue, so the marker glyph lands in the
// right gutter (X = +0..ListPaddingLeft from the anchor).
//
// Both anchors must be captured here, not in the backend, because HpackTo
// mutates Glue.Width in place from natural to actual width during line
// packing, erasing the natural-vs-stretch split that the backend would
// otherwise need.
func setOutsideMarkerAnchor(hbox *node.HList, p *Options) {
	if hbox.Attributes == nil {
		return
	}
	if outside, _ := hbox.Attributes["outside-marker"].(bool); !outside {
		return
	}
	// The marker stands on the first row, which is the first step's.
	left, right := p.IndentLeft, p.IndentRight
	if len(p.IndentLeftSteps) > 0 {
		left = p.IndentLeftSteps[0].Inset
	}
	if len(p.IndentRightSteps) > 0 {
		right = p.IndentRightSteps[0].Inset
	}
	if rtl, _ := hbox.Attributes["outside-marker-rtl"].(bool); rtl {
		hbox.Attributes["outside-marker-anchor"] = p.hsize - right
	} else {
		hbox.Attributes["outside-marker-anchor"] = left
	}
}

// linebreakSettings derives the settings for node.Linebreak from the
// resolved options and the settings of te.
func (fe *Document) linebreakSettings(te *Text, p *Options) *node.LinebreakSettings {
	ls := node.NewLinebreakSettings()
	ls.HSize = p.hsize
	if d, ok := te.Settings[SettingDirection].(Direction); ok && d == DirectionRTL {
		ls.TextDirection = node.TextDirRTL
	}
	ls.Indent = p.IndentLeft
	ls.IndentRows = p.IndentLeftRows
	ls.IndentRight = p.IndentRight
	ls.IndentRightRows = p.IndentRightRows
	ls.IndentSteps = p.IndentLeftSteps
	ls.IndentRightSteps = p.IndentRightSteps
	ls.Tolerance = 4
	if p.Tolerance != 0 {
		ls.Tolerance = p.Tolerance
	}
	if p.EmergencyStretch != 0 {
		ls.EmergencyStretch = p.EmergencyStretch
	}
	if p.HyphenPenalty != 0 {
		ls.Hyphenpenalty = p.HyphenPenalty
	}
	// Settings-driven overrides (e.g. CSS -bag-linebreak-tolerance and
	// -bag-linebreak-hyphen-penalty routed through htmlbag). The settings
	// path takes precedence over the option-based defaults above so that
	// per-element CSS can tune the line breaker's behaviour.
	// A setting that is present counts, 0 included: Tolerance 0 accepts
	// only lines that fit exactly, Hyphenpenalty 0 makes a hyphen cost
	// nothing beyond the line's badness.
	if v, ok := te.Settings[SettingLinebreakTolerance]; ok {
		if t, ok := v.(float64); ok && t >= 0 {
			ls.Tolerance = t
		}
	}
	if v, ok := te.Settings[SettingLinebreakEmergencyStretch]; ok {
		if es, ok := v.(bag.ScaledPoint); ok && es > 0 {
			ls.EmergencyStretch = es
		}
	}
	if v, ok := te.Settings[SettingHyphenPenalty]; ok {
		if hp, ok := v.(int); ok {
			ls.Hyphenpenalty = hp
		}
	}
	if v, ok := te.Settings[SettingHalfLeading]; ok {
		if hlead, ok := v.(bool); ok {
			ls.HalfLeading = hlead
		}
	}
	if lm, ok := te.Settings[SettingLineModel].(node.LineModel); ok {
		ls.LineModel = lm
	}
	if b, ok := te.Settings[SettingBreaker].(node.Breaker); ok {
		ls.Breaker = b
	}
	ls.Font = fe.paragraphFont(te)
	if hp, ok := te.Settings[SettingHangingPunctuation]; ok {
		if hps, ok := hp.(HangingPunctuation); ok {
			ls.HangingPunctuationEnd = hps&HangingPunctuationAllowEnd == 1
		}
	}

	if fe, ok := te.Settings[SettingFontExpansion]; ok {
		if fef, ok := fe.(float64); ok {
			ls.FontExpansion = fef
		}
	}

	if p.Leading == 0 {
		if l, ok := te.Settings[SettingLeading]; ok {
			ls.LineHeight = l.(bag.ScaledPoint)
		} else {
			ls.LineHeight = p.Fontsize * 120 / 100
		}
	} else {
		ls.LineHeight = p.Leading
	}
	if stops, ok := te.Settings[SettingTabStops].([]TabStop); ok {
		ls.TabStops = fe.nodeTabStops(te, stops, p.hsize)
	}
	ragged, _ := te.Settings[SettingRaggedStretch].(bag.ScaledPoint)
	if p.LastAlignment == HAlignJustified {
		// The justified last line stretches the spaces, which finite edge
		// stretch takes away (setRigidSpaces).
		ragged = 0
	}
	ls.LineStartGlue, ls.LineEndGlue = alignmentGlues(p.Alignment, ragged)
	if p.LastAlignment != HAlignDefault {
		ls.LastLineStartGlue, ls.LastLineEndGlue = alignmentGlues(p.LastAlignment, 0)
	} else if ragged > 0 && p.Alignment != HAlignJustified && p.Alignment != HAlignDefault {
		// The last line and a line before a forced break are as ragged as
		// with infinite stretch. A centered or right aligned one would
		// otherwise be set at the start: the fil glue at the paragraph's
		// end outweighs the finite stretch.
		ls.LastLineStartGlue, ls.LastLineEndGlue = alignmentGlues(p.Alignment, 0)
	}
	return ls
}

// alignmentGlues returns the glue at the start and at the end of a line of the
// physical alignment a. The glue that fills a ragged line has the finite
// stretch ragged, half of it on each side of a centered line, or infinite
// stretch if ragged is 0.
func alignmentGlues(a HorizontalAlignment, ragged bag.ScaledPoint) (start, end *node.Glue) {
	start, end = node.NewGlue(), node.NewGlue()
	fill := func(g *node.Glue, stretch bag.ScaledPoint) {
		if ragged > 0 {
			g.Stretch = stretch
		} else {
			g.Stretch = bag.Factor
			g.StretchOrder = node.StretchFill
		}
	}
	share := ragged
	if a == HAlignCenter {
		share = ragged / 2
	}
	if a == HAlignLeft || a == HAlignCenter {
		end.Attributes = node.H{"origin": "glue line end"}
		fill(end, share)
		end.Subtype = node.GlueLineEnd
	}
	if a == HAlignRight || a == HAlignCenter {
		start.Attributes = node.H{"origin": "glue line start"}
		fill(start, share)
		start.Subtype = node.GlueLineStart
	}
	return start, end
}

// TabStop is a position tabs advance to, see SettingTabStops.
type TabStop struct {
	// Position is the distance from the paragraph's start edge: the left
	// edge of a left to right paragraph, the right edge of a right to left
	// one.
	Position bag.ScaledPoint
	// Fraction is a part of the paragraph width added to Position, 1 for a
	// stop at the end of the line (a CSS percentage). While the width is
	// unknown, as when a table measures its cells, it counts as zero.
	Fraction float64
	// Align is how the text after the tab lines up with the stop.
	Align node.TabAlign
	// Separator is what a node.TabAlignDecimal stop aligns on, "." if empty.
	Separator string
	// Leader is repeated across the tab, as with SettingLeader (e.g. ".").
	Leader string
}

// nodeTabStops converts the stops for the line breaker, resolving their
// fractions against hsize. The leader patterns are set in the paragraph's
// font.
func (fe *Document) nodeTabStops(te *Text, stops []TabStop, hsize bag.ScaledPoint) []node.TabStop {
	out := make([]node.TabStop, 0, len(stops))
	for _, s := range stops {
		pos := s.Position
		if s.Fraction != 0 && hsize < bag.MaxSP {
			pos += bag.ScaledPoint(s.Fraction * float64(hsize))
		}
		ns := node.TabStop{Position: pos, Align: s.Align, Separator: s.Separator}
		if s.Leader != "" {
			ts := maps.Clone(te.Settings)
			// These would put an anchor, a link or a marker in every copy.
			delete(ts, SettingDest)
			delete(ts, SettingHyperlink)
			delete(ts, SettingPrepend)
			pattern, err := fe.leaderPattern(ts, s.Leader)
			if err != nil {
				bag.Logger.Error("tab stop leader", "error", err)
			}
			ns.Leader = pattern
		}
		out = append(out, ns)
	}
	return out
}

// formatPrepared breaks a paragraph that prepareParagraph has shaped for
// another width into lines of hsize, with the options resolved anew from
// opts. The node list of prep is consumed, so a prepared paragraph can be
// formatted once. The table layout uses this to shape the paragraphs of a
// cell only once: it measures the content widths on the prepared list and
// breaks the lines when the column widths are known.
func (fe *Document) formatPrepared(te *Text, prep *paragraphPrep, hsize bag.ScaledPoint, opts ...TypesettingOption) (*node.VList, *ParagraphInfo, error) {
	if prep.done {
		stampElementID(prep.early, te)
		return prep.early, prep.pi, nil
	}
	p := fe.paragraphOptions(te, hsize, opts...)
	// Mknodes copied the marker hbox into the node list, so the anchor has
	// to be updated on the copy as well as on the original.
	if pre, ok := te.Settings[SettingPrepend]; ok {
		if hbox, ok := pre.(*node.HList); ok {
			setOutsideMarkerAnchor(hbox, p)
			for n := prep.hlist; n != nil; n = n.Next() {
				if hl, ok := n.(*node.HList); ok {
					setOutsideMarkerAnchor(hl, p)
					break
				}
			}
		}
	}
	prep.ls = fe.linebreakSettings(te, p)
	prep.pi = &ParagraphInfo{}
	return fe.breakPrepared(te, prep)
}

// measureParagraph returns the min-content and max-content width of a
// prepared paragraph without running the line breaker. It walks the node
// list once and enumerates the same break opportunities as node.Linebreak:
// glue after a box, penalties below 10000, hard breaks and
// discretionaries. Glue counts with its natural width, which is what the
// line breaker sees as well: the stretch ratio of a line lives in the
// packed HList, not in the glue.
//
// The results match what the table layout used to read off two line
// breaker runs, one at 1sp and one at bag.MaxSP: the min-content width is
// the longest unbreakable segment made of glyphs, glue and kerns plus the
// hyphen at a discretionary and the indents of that row; the max-content
// width is the longest line between forced breaks, without indents.
//
// For the max-content width a tab reaches its stop as the line breaker would
// set the line. The min-content width keeps its natural width: whether the
// text after an aligned stop is kept together depends on the column width.
func measureParagraph(prep *paragraphPrep) (minwd, maxwd bag.ScaledPoint) {
	if prep.done || prep.hlist == nil {
		return 0, 0
	}
	ls := prep.ls
	stops := node.NewTabStops(ls)
	var seg, line bag.ScaledPoint
	row, lineRow := 0, 0
	var prevItemBox bool
	// Discardable glue after a break opportunity starts no segment, after
	// a forced break no line either.
	var skipSeg, skipLine bool
	// The number of nodes after a Disc that a break there drops.
	var replaced int
	endSegment := func(extra bag.ScaledPoint) {
		wd := seg + extra + ls.IndentForRow(row) + ls.IndentRightForRow(row)
		if wd > minwd {
			minwd = wd
		}
		seg = 0
		row++
		skipSeg = true
	}
	endLine := func(extra bag.ScaledPoint) {
		if wd := line + extra; wd > maxwd {
			maxwd = wd
		}
		line = 0
		lineRow++
		skipLine = true
	}
	for e := prep.hlist; e != nil; e = e.Next() {
		switch t := e.(type) {
		case *node.Glue:
			if prevItemBox {
				endSegment(0)
			}
			if !skipSeg {
				seg += t.Width
			}
			if stops != nil && t.Subtype == node.GlueTab {
				// Unlike other glue, the line breaker keeps a tab after a
				// forced break.
				wd := t.Width
				if target, _, ok := stops.Resolve(t, lineRow, line); ok {
					wd = target - line
				}
				line += wd
				skipLine = false
			} else if !skipLine {
				line += t.Width
			}
			prevItemBox = false
		case *node.Penalty:
			prevItemBox = false
			if t.Penalty < 10000 {
				endSegment(t.Width)
			}
			if t.Penalty <= -10000 {
				endLine(t.Width)
			}
		case *node.HardBreak:
			prevItemBox = false
			endSegment(0)
			endLine(0)
		case *node.Disc:
			// Not a box: glue after the discretionary stays a break
			// opportunity. The hyphen is only there when the line breaks
			// here, and hanging punctuation lets it hang.
			endSegment(t.PreWidth(ls.HangingPunctuationEnd))
			skipSeg = false
			// The nodes the Disc replaces are on the line without a
			// break, the segment after the break starts with Post.
			replaced = t.ReplaceCount
			if replaced > 0 {
				post, _, _ := node.Dimensions(t.Post, nil, node.Horizontal)
				seg += post
			}
		case *node.Glyph:
			prevItemBox = true
			if replaced > 0 {
				replaced--
			} else {
				seg += t.Width
			}
			line += t.Width
			skipSeg, skipLine = false, false
		case *node.Kern:
			prevItemBox = true
			if replaced > 0 {
				replaced--
			} else {
				seg += t.Kern
			}
			line += t.Kern
			skipSeg, skipLine = false, false
		default:
			// Boxes, rules and images count for the line, the row measure
			// of the line breaker only sees glyphs, glue and kerns.
			prevItemBox = true
			wd, _, _ := e.Sizes(node.Horizontal)
			line += wd
			skipSeg, skipLine = false, false
		}
	}
	endSegment(0)
	endLine(0)
	return minwd, maxwd
}

// propagateBidiLevels fills in BidiLevel for nodes that don't naturally
// carry one. Hyphenate inserts Disc nodes after Mknodes has run, so the
// shape-time level tagging never reaches them and they default to 0.
// A Disc sitting inside a level-2 LTR-in-RTL word would then split the
// level-2 run during the L2-L4 reorder, scattering the word visually.
// We adopt the level of the most recent preceding content node, which
// matches the semantic intent: a hyphenation point belongs to the word
// it breaks.
//
// A Penalty is treated the same way. The one AppendLineEndAfter puts
// between the last glyph and the paragraph's fill glue would otherwise
// cut the RTL run in two, and the fill glue, reversed on its own, would
// stay at the right: the last line of a justified RTL paragraph then sits
// flush left instead of flush right.
//
// Markers (StartStop, node.Lang) take no part in the reorder, see
// bidiMarkers, so their level does not matter.
func propagateBidiLevels(line *node.HList) {
	if line == nil || line.List == nil {
		return
	}
	var prevLevel uint8
	for n := line.List; n != nil; n = n.Next() {
		switch n.(type) {
		case *node.Disc, *node.Penalty:
			if n.BidiLevel() == 0 {
				n.SetBidiLevel(prevLevel)
			}
		case *node.Glyph, *node.Glue, *node.Kern:
			prevLevel = n.BidiLevel()
		}
	}
}

// applyL1 implements UAX#9 rule L1: tabs and trailing whitespace at the end
// of a line are reset to the paragraph embedding level. Without this, a line
// that ends in a Glue belonging to an embedded run (e.g. an LTR-run-final
// space inside an RTL paragraph) would carry the run's elevated level
// into the L2-L4 reorder and end up mis-positioned, typically as a double
// space at one end of the visual line.
//
// We collect the line nodes into a slice, walk them backward, skip the
// linebreak's own end-of-line artefacts (Penalty, zero-width Glue/Kern),
// and reset the BidiLevel of the contiguous trailing whitespace to
// paragraphLevel. Walking stops at the first non-whitespace, non-Penalty
// node — that is the last *content* glyph and everything beyond it is
// real text whose level must be preserved.
func applyL1(line *node.HList, paragraphLevel uint8) {
	if line == nil || line.List == nil {
		return
	}
	var nodes []node.Node
	for n := line.List; n != nil; n = n.Next() {
		nodes = append(nodes, n)
	}
	lo, hi := lineFurniture(nodes)
	// A tab is a segment separator: it and the whitespace before it take
	// the paragraph level too, so the reorder keeps the segments in their
	// places between the tab stops.
	for i := lo; i < hi; i++ {
		if g, ok := nodes[i].(*node.Glue); ok && g.Subtype == node.GlueTab {
			for j := i; j >= lo; j-- {
				switch nodes[j].(type) {
				case *node.Glue, *node.Kern:
					nodes[j].SetBidiLevel(paragraphLevel)
					continue
				case *node.StartStop, *node.Lang:
					continue
				}
				break
			}
		}
	}
	for i := hi - 1; i >= lo; i-- {
		switch nodes[i].(type) {
		case *node.Glue, *node.Kern:
			nodes[i].SetBidiLevel(paragraphLevel)
		case *node.Penalty, *node.StartStop, *node.Lang:
			// Linebreak inserts penalties around its end-of-line glue;
			// they carry no visible width and shouldn't gate the reset,
			// and neither do the markers around a link or a span.
			continue
		default:
			// Glyph, Disc, Image, etc. — content boundary reached.
			return
		}
	}
}

// lineFurniture reports the range [lo, hi) of nodes that are paragraph
// content, as opposed to the linebreaker's own edge glues: the leftskip it
// puts at the start of every line and the line-end glue it puts at the end.
// Those two carry the per-row insets (Indent, IndentRight) and the
// alignment stretch, and they are physical by definition: a left inset
// belongs to the left edge whatever the paragraph direction. The reorder
// must therefore leave them in place, or an RTL paragraph would end up
// with its right-hand inset on the left (a float on the right, say, with
// the text running underneath it).
//
// Only the first and the last node are looked at. The paragraph's own fill
// glue from AppendLineEndAfter carries the same "lineend" origin, but it
// sits before the edge glue and is content: in an RTL paragraph it belongs
// at the visual line end, which is the left, and the reorder takes it there.
func lineFurniture(nodes []node.Node) (lo, hi int) {
	lo, hi = 0, len(nodes)
	if hi == 0 {
		return lo, hi
	}
	if isEdgeGlue(nodes[0], "leftskip") {
		lo = 1
	}
	if hi > lo && isEdgeGlue(nodes[hi-1], "lineend") {
		hi--
	}
	return lo, hi
}

// isEdgeGlue reports whether n is a glue the linebreaker stamped with the
// given origin.
func isEdgeGlue(n node.Node, origin string) bool {
	g, ok := n.(*node.Glue)
	if !ok || g.Attributes == nil {
		return false
	}
	o, _ := g.Attributes["origin"].(string)
	return o == origin
}

// bidiReorderVList walks every HList line in vl and applies UAX#9 L1 and
// L2-L4 per line. paragraphLevel is the embedding level of the paragraph
// base direction (0 for LTR, 1 for RTL); it is the value to which trailing
// whitespace gets reset by L1.
func bidiReorderVList(vl *node.VList, paragraphLevel uint8) {
	if vl == nil {
		return
	}
	var lines []*node.HList
	for n := vl.List; n != nil; n = n.Next() {
		if hl, ok := n.(*node.HList); ok {
			lines = append(lines, hl)
		}
	}
	bidiReorderLines(lines, paragraphLevel)
}

// bidiReorderLine reorders a single line, see bidiReorderLines.
func bidiReorderLine(line *node.HList, paragraphLevel uint8) {
	bidiReorderLines([]*node.HList{line}, paragraphLevel)
}

// bidiReorderLines reorders the contents of the lines of one paragraph per
// UAX#9 L1 (trailing-whitespace level reset) followed by L2-L4 (visual
// reorder). Operates at the *glyph* level: every node carries its own
// embedding level (assigned at shape time) and the algorithm reverses maximal
// contiguous sequences of nodes at level >= current, walking from the highest
// level down to 1. Nodes arrive in logical order (RTL run shaper output is
// reversed beforehand in shapeWithBidi) and leave in visual order.
// paragraphLevel is the paragraph base embedding level used by L1.
//
// A paragraph whose lines hold nothing above level 0 is left as it is. In any
// other, the markers of every line are taken out before the reorder and put
// back around the visual runs of what they enclose (bidiMarkers), which also
// gives each line its own pairs.
func bidiReorderLines(lines []*node.HList, paragraphLevel uint8) {
	var reorder bool
	for _, line := range lines {
		if line == nil || line.List == nil {
			continue
		}
		propagateBidiLevels(line)
		applyL1(line, paragraphLevel)
		for n := line.List; n != nil; n = n.Next() {
			if !isBidiMarker(n) && n.BidiLevel() > 0 {
				reorder = true
			}
		}
	}
	if !reorder {
		return
	}
	bm := newBidiMarkers(lines)
	for _, line := range lines {
		if line != nil && line.List != nil {
			bm.reorderLine(line)
		}
	}
}

// visualOrder applies L2-L4 to the nodes from lo to hi: it reverses maximal
// sequences at level >= current, from the highest level down through 1. It
// returns the logical index of the node at each visual position; the nodes
// outside lo and hi, the linebreaker's edge glues, stay where they are.
func visualOrder(nodes []node.Node, lo, hi int) []int {
	order := make([]int, len(nodes))
	levels := make([]uint8, len(nodes))
	var maxLevel uint8
	for i, n := range nodes {
		order[i] = i
		levels[i] = n.BidiLevel()
		if i >= lo && i < hi && levels[i] > maxLevel {
			maxLevel = levels[i]
		}
	}
	// Reversing the level array alongside the order keeps subsequent passes
	// consistent.
	for level := maxLevel; level >= 1; level-- {
		i := lo
		for i < hi {
			if levels[i] >= level {
				j := i
				for j < hi && levels[j] >= level {
					j++
				}
				for a, b := i, j-1; a < b; a, b = a+1, b-1 {
					order[a], order[b] = order[b], order[a]
					levels[a], levels[b] = levels[b], levels[a]
				}
				i = j
			} else {
				i++
			}
		}
	}
	return order
}

// reverseAtoms flips an atom slice in place and shifts Kernafter values so
// that the kerning between two glyphs stays attached to the same logical
// pair after a subsequent visual-order pass. HarfBuzz stores Kernafter on
// atom[i] meaning "kern between buffer position i and i+1". After reversing
// the array, the kern between visual pair (i, i+1) ends up between new
// atoms (N-1-i, N-2-i), so we need to shift Kernafter one position left.
func reverseAtoms(atoms []font.Atom) {
	n := len(atoms)
	if n < 2 {
		return
	}
	for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
		atoms[i], atoms[j] = atoms[j], atoms[i]
	}
	for i := 0; i < n-1; i++ {
		atoms[i].Kernafter = atoms[i+1].Kernafter
	}
	atoms[n-1].Kernafter = 0
}

func parseOpenTypeFeatures(featurelist any) []ot.Feature {
	fontfeatures := []ot.Feature{}
	switch t := featurelist.(type) {
	case string:
		for str := range strings.SplitSeq(t, ",") {
			if f, ok := ot.FeatureFromString(str); ok {
				fontfeatures = append(fontfeatures, f)
			}
		}
	case []string:
		for _, single := range t {
			for str := range strings.SplitSeq(single, ",") {
				if f, ok := ot.FeatureFromString(str); ok {
					fontfeatures = append(fontfeatures, f)
				}
			}
		}
	}
	return fontfeatures
}

// BuildNodelistFromString returns a node list containing glyphs from the string
// with the settings in ts. For the bidi algorithm str is a paragraph of its
// own with the direction of SettingDirection; Mknodes resolves the bidi levels
// over the whole paragraph instead.
func (fe *Document) BuildNodelistFromString(ts TypesettingSettings, str string) (node.Node, error) {
	return fe.buildNodelistFromString(ts, str, nil)
}

// buildNodelistFromString is BuildNodelistFromString with the bidi levels of
// the runes of str, one per rune. Without them, str is resolved on its own.
func (fe *Document) buildNodelistFromString(ts TypesettingSettings, str string, bidiLevels []uint8) (node.Node, error) {
	bag.Logger.Log(context.Background(), -8, "Document#BuildNodelistFromString")
	fontweight := FontWeight400
	fontstyle := FontStyleNormal
	var fontfamily *FontFamily
	var fontfamilyStack []*FontFamily
	fontsize := 12 * bag.Factor
	var col *color.Color
	var hyperlink document.Hyperlink
	var hasHyperlink bool
	// The text-decoration lines to draw, or TextDecorationLineNone, and how,
	// and the decorations propagated from the ancestors.
	decorationLine := TextDecorationLineNone
	decorationStyle := TextDecorationStyleSolid
	var decorationColor *color.Color
	var decorations []TextDecoration
	fontfeatures := make([]ot.Feature, 0, len(fe.DefaultFeatures))
	for _, f := range fe.DefaultFeatures {
		fontfeatures = append(fontfeatures, f)
	}
	preserveWhitespace := false
	whiteSpace := WhiteSpaceNormal
	letterSpacing := bag.ScaledPoint(0)
	wordSpacing := bag.ScaledPoint(0)
	var wordSpacingLimits *WordSpacing
	yoffset := bag.ScaledPoint(0)
	lineShift := bag.ScaledPoint(0)
	hscale := 1.0
	direction := DirectionLTR
	var textStructure *document.StructureElement
	hyphensMode := "" // CSS hyphens: "" (auto), "auto", "manual", "none"
	var hyphenCharacter *string
	var settingFontFeatures []ot.Feature
	for k, v := range ts {
		switch k {
		case SettingFontWeight:
			switch t := v.(type) {
			case int:
				fontweight = FontWeight(t)
			case FontWeight:
				fontweight = t
			default:
				bag.Logger.Error("Unknown type for SettingFontWeight", "type", fmt.Sprintf("%T", t))
			}
		case SettingFontFamily:
			fontfamily = v.(*FontFamily)
		case SettingFontFamilyStack:
			if s, ok := v.([]*FontFamily); ok {
				fontfamilyStack = s
			}
		case SettingSize:
			switch t := v.(type) {
			case int64:
				// assume it is sp
				fontsize = bag.ScaledPoint(t)
			case bag.ScaledPoint:
				fontsize = t
			default:
				bag.Logger.Error("Unknown type for SettingSize", "type", fmt.Sprintf("%T", t))
			}
		case SettingColor:
			switch t := v.(type) {
			case string:
				if c := fe.GetColor(t); c != nil {
					col = c
				}
			case *color.Color:
				fe.useColor(t)
				col = t
			}
		case SettingHyperlink:
			hyperlink = v.(document.Hyperlink)
			hasHyperlink = true
		case SettingDest:
			// handled after node list is built
		case SettingTextDecorationLine:
			// Underline, overline and line-through differ only in where the
			// rule sits; DecorationOffset knows the offsets.
			if line, ok := v.(TextDecorationLine); ok {
				decorationLine = line
			}
		case SettingTextDecorationStyle:
			if st, ok := v.(TextDecorationStyle); ok {
				decorationStyle = st
			}
		case SettingTextDecorationColor:
			if col, ok := v.(*color.Color); ok {
				decorationColor = col
			}
		case SettingTextDecorations:
			if d, ok := v.([]TextDecoration); ok {
				decorations = d
			}
		case SettingFontExpansion:
			// ignore
		case SettingStyle:
			fontstyle = v.(FontStyle)
		case SettingOpenTypeFeature:
			settingFontFeatures = parseOpenTypeFeatures(v)
		case SettingFontVariationSettings:
			// handled below when shaping
		case SettingMarginTop, SettingMarginRight, SettingMarginBottom, SettingMarginLeft, SettingPaddingRight, SettingPaddingBottom, SettingPaddingTop, SettingPaddingLeft, SettingShiftX:
			// ignore
		case SettingLetterSpacing:
			letterSpacing = v.(bag.ScaledPoint)
		case SettingWordSpacing:
			wordSpacing = v.(bag.ScaledPoint)
		case SettingWordSpacingLimits:
			ws := v.(WordSpacing)
			wordSpacingLimits = &ws
		case SettingHAlign, SettingHAlignLast, SettingLeading, SettingIndentLeft, SettingIndentLeftRows, SettingIndentRight, SettingIndentRightRows, SettingIndentStart, SettingIndentStartRows, SettingIndentLeftSteps, SettingIndentRightSteps, SettingTabSize, SettingTabSizeSpaces, SettingTabStops:
			// ignore
		case SettingBorderBottomWidth, SettingBorderLeftWidth, SettingBorderRightWidth, SettingBorderTopWidth:
			// ignore
		case SettingBorderBottomColor, SettingBorderLeftColor, SettingBorderRightColor, SettingBorderTopColor:
			// ignore
		case SettingBorderBottomStyle, SettingBorderLeftStyle, SettingBorderRightStyle, SettingBorderTopStyle:
			// ignore
		case SettingBorderBottomLeftRadius, SettingBorderBottomRightRadius, SettingBorderTopLeftRadius, SettingBorderTopRightRadius:
			// ignore
		case SettingBorderCollapse, SettingBorderSpacingHorizontal, SettingBorderSpacingVertical:
			// table properties, consumed by the table builder
		case SettingBackgroundColor, SettingBackgroundArea, SettingPrepend, SettingDebug, SettingHeight, SettingVAlign, SettingHangingPunctuation:
			// ignore
		case SettingElementID:
			// consumed where the element's box is built (FormatParagraph,
			// TableCell.build, TableRow.build); glyphs carry no identity.
		case SettingWidth, SettingBox, SettingPageBreakAfter, SettingPageBreakBefore:
			// ignore
		case SettingPreserveWhitespace:
			preserveWhitespace = v.(bool)
		case SettingWhiteSpace:
			if ws, ok := v.(WhiteSpace); ok {
				whiteSpace = ws
			}
		case SettingYOffset:
			yoffset = v.(bag.ScaledPoint)
		case SettingLineShift:
			lineShift = v.(bag.ScaledPoint)
		case SettingHorizontalScale:
			if f, ok := v.(float64); ok && f > 0 {
				hscale = f
			} else {
				bag.Logger.Error("SettingHorizontalScale needs a positive float64", "value", v)
			}
		case SettingDirection:
			if d, ok := v.(Direction); ok {
				direction = d
			}
		case SettingUnicodeBidi:
			// consumed by Mknodes for the bidi levels of the paragraph.
		case SettingStructure:
			if se, ok := v.(*document.StructureElement); ok {
				textStructure = se
			}
		case SettingLanguage:
			// consumed at the paragraph level (FormatParagraph) and at
			// sub-Text boundaries (Mknodes); the glyph builder ignores it.
		case SettingHyphens:
			if s, ok := v.(string); ok {
				hyphensMode = s
			}
		case SettingHyphenCharacter:
			if s, ok := v.(string); ok {
				hyphenCharacter = &s
			}
		case SettingSynthesizeStyle:
			// read with the font lookup below
		case SettingActualText:
			// consumed by Mknodes, which marks the glyphs of the Text
		case SettingHyphenPenalty, SettingLinebreakTolerance, SettingLinebreakEmergencyStretch, SettingRaggedStretch, SettingHalfLeading, SettingItalicCorrection, SettingLineModel, SettingBreaker, SettingRecordLineTrims:
			// consumed at the paragraph level (FormatParagraph); the glyph
			// builder ignores them.
		default:
			return nil, fmt.Errorf("Unknown setting %v", k)
		}
	}

	var fs *FontSource
	var err error
	synth := synthesisOf(ts)
	if fs, err = fontfamily.lookup(fontweight, fontstyle, synth); err != nil {
		return nil, err
	}
	bag.Logger.Log(context.Background(), -8, "GetFontSource", "fs", fs.Name)

	var settingVariations map[string]float64
	if settingsVars, ok := ts[SettingFontVariationSettings]; ok {
		if varMap, ok := settingsVars.(map[string]float64); ok {
			settingVariations = varMap
		}
	}

	fnt, primaryFontsize, fontfeatures, err := fe.shapeFontFor(fs, fontsize, fontfeatures, settingFontFeatures, settingVariations)
	if err != nil {
		if fs.Name == "" {
			bag.Logger.Error("Cannot load face", "location", fs.Location)
		} else {
			bag.Logger.Error("Cannot load face", "name", fs.Name)
		}
		return nil, err
	}
	fontsize = primaryFontsize
	// Under a background, a space remembers its font: a run of spaces alone
	// has no glyph to size the box from (see drawBackground).
	var bgSpace *spaceBox
	if ts[SettingBackgroundColor] != nil {
		bgSpace = &spaceBox{font: fnt, yoffset: yoffset + lineShift}
	}

	var head, cur node.Node
	// Insert a destination anchor if SettingDest is set.
	if destName, ok := ts[SettingDest]; ok {
		destStart := node.NewStartStop()
		destStart.Action = node.ActionDest
		destStart.Value = destName
		head = destStart
	}
	var hyperlinkStart, hyperlinkStop *node.StartStop
	if hasHyperlink {
		hyperlinkStart = node.NewStartStop()
		hyperlinkStart.Action = node.ActionHyperlink
		hyperlinkStart.Value = &hyperlink
		if head != nil {
			node.InsertAfter(head, head, hyperlinkStart)
		} else {
			head = hyperlinkStart
		}
	}
	if decorationLine != TextDecorationLineNone {
		// Clip, so the append never writes into the settings' slice.
		decorations = append(slices.Clip(decorations), TextDecoration{Line: decorationLine, Style: decorationStyle, Color: decorationColor})
	}
	// One start marker per line of each decoration: the lines differ in
	// offset, and the decorations in style and colour. The stop markers at the
	// end of the run point back to them, which is how postLinebreak pairs
	// them while several lines are open at once.
	var decorationStarts []*node.StartStop
	// markers is the last of the markers in front of the glyphs, which the
	// glyph loop starts inserting after.
	var markers node.Node
	if head != nil {
		markers = node.Tail(head)
	}
	for _, d := range decorations {
		for _, line := range textDecorationLines {
			if d.Line&line == 0 {
				continue
			}
			decorationStart := node.NewStartStop()
			decorationStart.SetAttribute("decoration", line)
			decorationStart.SetAttribute("decorationpos", DecorationOffset(line, fontsize))
			decorationStart.SetAttribute("decorationlw", fontsize/20)
			decorationStart.SetAttribute("decorationstyle", d.Style)
			if d.Color != nil {
				decorationStart.SetAttribute("decorationcolor", d.Color)
			} else if col != nil {
				// CSS text-decoration-color defaults to currentColor. Glyphs
				// are filled but the rule is stroked, and stroking has its own
				// colour state that nobody sets, so without an explicit colour
				// the rule would come out in the PDF default black. Hand the
				// run's text colour to the drawing instead.
				decorationStart.SetAttribute("decorationcolor", col)
			}
			decorationStart.SetAttribute("SettingTextDecorationLine", line)
			if markers != nil {
				head = node.InsertAfter(head, markers, decorationStart)
			} else {
				head = decorationStart
			}
			markers = decorationStart
			decorationStart.Action = node.ActionUserSetting
			decorationStarts = append(decorationStarts, decorationStart)
		}
	}
	// The colour operator has to precede the glyphs, so it is the node the
	// glyph loop starts inserting after. Keep it separate from head: head is
	// the front of the list, which may already be a decoration or hyperlink
	// marker that must stay there.
	var colStart *node.StartStop
	if col != nil {
		colStart = node.NewStartStop()
		colStart.Position = node.PDFOutputPage
		colStart.ShipoutCallback = func(n node.Node) string {
			return col.PDFStringNonStroking() + " "
		}
		if col.Transparency != 0 {
			// The layers of a color glyph set their own alpha.
			colStart.SetAttribute("transparency", col.Transparency)
		}
		if markers != nil {
			head = node.InsertAfter(head, markers, colStart)
		} else {
			head = colStart
		}
		markers = colStart
	}
	// Reconcile the white-space mode with the older SettingPreserveWhitespace
	// boolean. The boolean is still set directly — the leader-pattern builder
	// uses it to keep a thin space thin — and means the same as `pre`. Done
	// here rather than in the settings loop because a map has no order.
	switch {
	case whiteSpace.keepsSpaceWidth():
		preserveWhitespace = true
	case preserveWhitespace:
		whiteSpace = WhiteSpacePre
	}
	// `pre` and `nowrap` do not wrap, so a soft hyphen must not offer a break
	// either. Pattern hyphenation is suppressed a layer up, where the run's
	// hyphenator is chosen.
	if !whiteSpace.breaksAtSpace() {
		hyphensMode = "none"
	}

	cur = markers
	scaled := func(wd bag.ScaledPoint) bag.ScaledPoint {
		if hscale == 1 {
			return wd
		}
		return bag.MultiplyFloat(wd, hscale)
	}
	var glyphScale float64
	if hscale != 1 {
		glyphScale = hscale
	}
	var lastglue node.Node
	// The Discs of soft hyphens, and the ligatures a soft hyphen is inside
	// of, see softHyphenAtoms. After the loop the ligatures get their Disc
	// and the lines after the Discs are shaped anew.
	var softHyphenDiscs []*node.Disc
	type softHyphenLigature struct {
		g *node.Glyph
		k int // characters of g before the soft hyphen
	}
	var softHyphenLigatures []softHyphenLigature
	// When a CSS prioritised font-family list resolves to two or more
	// families, or the family is a composite face of several sources
	// (@font-face rules with unicode-range), the input is segmented along
	// grapheme-cluster boundaries by coverage, each segment is shaped with
	// its own face, and the per-atom font is recorded in atomFonts.
	// Single-face inputs keep the original single-shape path.
	shaping := &font.Shaping{Features: fontfeatures, LetterSpacing: letterSpacing, Hyphen: hyphenCharacter}
	if len(fontfamilyStack) == 0 || fontfamilyStack[0] != fontfamily {
		// A single family can still be a composite face of several
		// sources, which coverage splits the text between. A stack that
		// does not start with the family is one an enclosing text set, and
		// a family set further in replaces it.
		fontfamilyStack = []*FontFamily{fontfamily}
	}
	atoms, atomLevels, atomFonts, atomShapings := fe.shapeForBuild(fnt, fs, str, bidiLevels, shaping, direction, fontfamilyStack, fontweight, fontstyle, synth, fontsize, fontfeatures, settingFontFeatures, settingVariations)
	// inkGlyph returns the glyph of space atom i if it paints anything, the
	// stripe a color font runs through its word spaces for one, and nil for
	// the empty space glyph of an ordinary font. The shaped glyph counts:
	// contextual alternates may have put a variant with ink in.
	inkGlyph := func(i int, r font.Atom) *node.Glyph {
		atomFnt := atomFonts[i]
		if !atomFnt.GlyphHasInk(r.Codepoint) {
			return nil
		}
		n := node.NewGlyph()
		n.Codepoint = r.Codepoint
		n.Components = r.Components
		n.Font = atomFnt
		n.Shaping = atomShapings[i]
		n.Width = scaled(r.Advance)
		n.HorizontalScale = glyphScale
		n.Height = atomFnt.Size - atomFnt.Depth
		n.Depth = atomFnt.Depth
		n.YOffset = yoffset + lineShift + atomFnt.Depth - fnt.Depth
		n.LineShift = lineShift
		return n
	}
	// inkLeader shows glyph g once at the start of glue gl. The glue does
	// not shrink below the glyph, and what it stretches stays empty, as a
	// browser draws a space in justified text.
	inkLeader := func(gl *node.Glue, g *node.Glyph) {
		gl.Leader = node.Hpack(g)
		gl.LeaderType = node.LeaderSingle
		gl.Shrink = 0
	}
	for i, r := range atoms {
		atomFnt := atomFonts[i]
		level := atomLevels[i]
		// Capture cur before processing so we can tag all newly-inserted
		// nodes with this atom's bidi level after the branches run.
		prevCur := cur
		if r.IsSpace {
			if preserveWhitespace {
				switch r.Components {
				case " ", "\u00A0":
					// Real glyph advance, not fnt.Space (TeX inter-word
					// glue default of size*333/1000), so monospace ASCII
					// art and code blocks line up column-for-column.
					var g node.Node
					ink := inkGlyph(i, r)
					if whiteSpace.breaksAtSpace() {
						// pre-wrap: the width is fixed but the position is
						// still a legal breakpoint, which a Rule is not.
						gl := node.NewGlue()
						gl.Width = scaled(fnt.SpaceChar.Advance) + letterSpacing + wordSpacing
						if ink != nil {
							inkLeader(gl, ink)
						}
						g = gl
					} else if ink != nil {
						// pre: a space with ink is a glyph like any other.
						ink.Width = scaled(fnt.SpaceChar.Advance) + letterSpacing + wordSpacing
						g = ink
					} else {
						r := node.NewRule()
						r.Width = scaled(fnt.SpaceChar.Advance) + letterSpacing + wordSpacing
						g = r
					}
					head = node.InsertAfter(head, cur, g)
					cur = g
					lastglue = g
				case "\t":
					g := tabGlue(ts, fnt, scaled)
					head = node.InsertAfter(head, cur, g)
					cur = g
					lastglue = g
				case "\n":
					// Forced line break. Each "\n" emits one HardBreak;
					// consecutive newlines therefore produce consecutive
					// forced breaks, which the line breaker renders as
					// empty lines between them — that is how blank lines
					// in plain-text source come through.
					br := node.NewHardBreak()
					head = node.InsertAfter(head, cur, br)
					cur = br
					lastglue = br
				default:
					// Unicode whitespace other than U+0020 / U+00A0 /
					// tab / newline, e.g. U+2009 THIN SPACE, U+2002 EN
					// SPACE, U+2003 EM SPACE. The shaper has already
					// looked up the font's own glyph advance; emit a
					// rigid Rule of that width so the visible gap
					// matches the codepoint, not the TeX inter-word
					// fnt.Space default. The rule renders nothing, so a
					// glyph with ink is set as a glyph instead.
					var g node.Node
					if ink := inkGlyph(i, r); ink != nil {
						ink.Width = scaled(r.Advance) + letterSpacing
						g = ink
					} else {
						rule := node.NewRule()
						rule.Width = scaled(r.Advance) + letterSpacing
						g = rule
					}
					head = node.InsertAfter(head, cur, g)
					cur = g
					lastglue = g
				}
			} else if _, ok := ts[SettingTabStops]; ok && r.Components == "\t" {
				if !whiteSpace.breaksAtSpace() {
					// nowrap: no break at the tab either, as for a space
					p := node.NewPenalty()
					p.Penalty = 10000
					head = node.InsertAfter(head, cur, p)
					cur = p
				}
				g := tabGlue(ts, fnt, scaled)
				head = node.InsertAfter(head, cur, g)
				cur = g
				lastglue = g
			} else if fixed, breakable := fixedWidthSpace(r.Components); fixed {
				// U+2009 THIN SPACE, U+2003 EM SPACE and their kin are not
				// word separators (CSS Text 3 §4.1.1): they keep the width
				// of their glyph, do not stretch or shrink, and do not
				// collapse with a space next to them. A line may break after
				// one unless UAX #14 makes it glue (U+2007, U+202F), which
				// gets the infinite penalty of a no-break space.
				if !breakable || !whiteSpace.breaksAtSpace() {
					p := node.NewPenalty()
					p.Penalty = 10000
					head = node.InsertAfter(head, cur, p)
					cur = p
				}
				g := node.NewGlue()
				g.Attributes = node.H{"origin": "fixed-width space"}
				g.Width = scaled(r.Advance) + letterSpacing
				if ink := inkGlyph(i, r); ink != nil {
					inkLeader(g, ink)
				}
				head = node.InsertAfter(head, cur, g)
				cur = g
				// A space after it is a space of its own.
				lastglue = nil
			} else {
				if r.Components == "\n" {
					// Forced line break. The line breaker handles
					// alignment via per-paragraph LineStartGlue /
					// LineEndGlue, so no in-line stretch glue is
					// emitted here — that lets the alignment
					// configuration "own" line stretching unambiguously
					// (no more in-line fill glue competing with
					// per-line glue, and no more alignment lookup in
					// the atom loop). Each "\n" emits one HardBreak;
					// consecutive newlines therefore produce empty
					// HBoxes between them — that is how a blank line
					// in plain-text source comes through.
					br := node.NewHardBreak()
					head = node.InsertAfter(head, cur, br)
					cur = br
					// lastglue stays untouched: the type-switch in the
					// default-space block below recognises HardBreak
					// via cur and skips the leading space insert.
				}

				if lastglue == nil {
					switch cur.(type) {
					case *node.HardBreak:
						// A HardBreak already terminates the line and
						// consumes adjacent whitespace — do not insert
						// the default-space glue.
					default:
						if r.NoBreak || !whiteSpace.breaksAtSpace() {
							// NBSP, or white-space: nowrap — the space keeps its
							// normal elastic width but must not offer a break, so
							// it gets the same infinite penalty in front of it.
							p := node.NewPenalty()
							p.Penalty = 10000
							head = node.InsertAfter(head, cur, p)
							cur = p
						}
						g := node.NewGlue()
						g.Attributes = node.H{"origin": "lastglue=nil"}
						// CSS Text 3 §7.2: letter-spacing follows a space too.
						g.Width, g.Stretch, g.Shrink = wordSpace(fnt, scaled, wordSpacingLimits)
						g.Width += letterSpacing + wordSpacing
						if ink := inkGlyph(i, r); ink != nil {
							inkLeader(g, ink)
						}
						head = node.InsertAfter(head, cur, g)
						cur = g
						lastglue = g
					}
				}
			}
		} else if r.Components == "\u200B" {
			// Zero width space (U+200B). CSS Text 3 §5.1: no width, but a
			// soft wrap opportunity. A glue without width, stretch or shrink
			// is a legal breakpoint after a glyph. `pre` and `nowrap` do not
			// wrap, so the glue gets an infinite penalty in front of it, as a
			// no-break space does. The glue stays in either case: xts marks
			// an empty paragraph with a lone zero width space.
			if !whiteSpace.breaksAtSpace() {
				p := node.NewPenalty()
				p.Penalty = 10000
				head = node.InsertAfter(head, cur, p)
				cur = p
			}
			g := node.NewGlue()
			g.Attributes = node.H{"origin": "zwsp"}
			head = node.InsertAfter(head, cur, g)
			cur = g
			// A space after the zero width space still counts.
			lastglue = nil
		} else if r.Components == "­" {
			// Soft hyphen (U+00AD). CSS Text 3 §6:
			//   * `hyphens: none`   → never break here, drop the codepoint
			//   * `hyphens: manual` → only break here (no pattern breaks)
			//   * `hyphens: auto`   → break here AND at language patterns
			// In all break-allowed modes we emit a Disc node so the line
			// breaker treats the position as a discretionary breakpoint
			// with the font's hyphenchar as the visible material.
			if hyphensMode != "none" {
				// The glyph before and the hyphen are shaped together,
				// so the font kerns them (bag#109).
				before, kerns := cur, 0
				for before != nil && before.Type() == node.TypeKern {
					before = before.Prev()
					kerns++
				}
				if g, ok := before.(*node.Glyph); ok {
					if disc := discReplacing(g, kerns); disc != nil {
						head = node.InsertBefore(head, g, disc)
						softHyphenDiscs = append(softHyphenDiscs, disc)
						lastglue = nil
						continue
					}
				}
				disc := node.NewDisc()
				run := node.NewGlyph()
				run.Font = fnt
				run.Shaping = shaping
				run.HorizontalScale = glyphScale
				disc.Pre = newHyphen(fnt, run)
				head = node.InsertAfter(head, cur, disc)
				cur = disc
				softHyphenDiscs = append(softHyphenDiscs, disc)
				lastglue = nil
			}
		} else {
			n := node.NewGlyph()
			n.Hyphenate = r.Hyphenate
			n.UnsafeToBreak = r.UnsafeToBreak
			n.Codepoint = r.Codepoint
			n.Components = r.Components
			// A soft hyphen inside a ligature: the glyph sets the
			// characters around it, the ligature is split if the line
			// breaks there.
			if at := strings.Index(r.Components, "\u00ad"); at >= 0 {
				n.Components = strings.ReplaceAll(r.Components, "\u00ad", "")
				if k := utf8.RuneCountInString(r.Components[:at]); hyphensMode != "none" && k > 0 {
					softHyphenLigatures = append(softHyphenLigatures, softHyphenLigature{n, k})
				}
			}
			n.Font = atomFnt
			n.Shaping = atomShapings[i]
			n.Width = scaled(r.Advance)
			n.HorizontalScale = glyphScale
			n.Height = r.Height
			n.Depth = r.Depth
			// Apply GPOS positioning offsets for mark attachment.
			// Baseline correction for fallback faces: the atom's Y comes
			// from the run's shape() and is relative to that face's
			// baseline; shift by (atomFnt.depth - primary.depth) so the
			// glyph sits on the primary's baseline. Visually this keeps
			// emoji and CJK characters aligned with the surrounding Latin.
			// For single-family runs atomFnt == fnt so the delta is zero.
			n.XOffset = scaled(r.XOffset)
			baselineShift := bag.ScaledPoint(0)
			if atomFnt != fnt {
				baselineShift = atomFnt.Depth - fnt.Depth
			}
			n.YOffset = yoffset + lineShift + r.YOffset + baselineShift
			n.LineShift = lineShift
			head = node.InsertAfter(head, cur, n)
			cur = n
			lastglue = nil

			if r.Kernafter != 0 {
				k := node.NewKern()
				k.Kern = scaled(r.Kernafter)
				head = node.InsertAfter(head, cur, k)
				cur = k
			}
			if letterSpacing != 0 {
				k := node.NewKern()
				k.Kern = letterSpacing
				head = node.InsertAfter(head, cur, k)
				cur = k
			}
		}
		// Tag every node added in this iteration with the bidi level. Walk
		// from the first newly-inserted node (prevCur.Next, or head if the
		// list was empty) up to and including cur.
		var startNode node.Node
		if prevCur != nil {
			startNode = prevCur.Next()
		} else {
			startNode = head
		}
		for n := startNode; n != nil; n = n.Next() {
			n.SetBidiLevel(level)
			if bgSpace != nil && (r.IsSpace || r.Components == "\t") {
				switch n.(type) {
				case *node.Glue, *node.Rule:
					n.SetAttribute(attrSpaceBox, bgSpace)
				}
			}
			if n == cur {
				break
			}
		}
	}
	for _, l := range softHyphenLigatures {
		if l.g.BidiLevel()%2 == 0 {
			if d := splitLigature(l.g, l.k, fnt); d != nil {
				softHyphenDiscs = append(softHyphenDiscs, d)
			}
		}
	}
	for _, d := range softHyphenDiscs {
		shapeLineStartAgain(d)
	}
	if col != nil {
		stop := node.NewStartStop()
		// The shipout ignores the start of a pair without an action; the
		// bidi reorder needs it to keep the colour on its glyphs.
		stop.StartNode = colStart
		stop.Position = node.PDFOutputPage
		stop.ShipoutCallback = func(n node.Node) string {
			return document.ColorEnd(col)
		}
		node.InsertAfter(head, cur, stop)
		cur = stop
	}
	for i := len(decorationStarts) - 1; i >= 0; i-- {
		decorationStop := node.NewStartStop()
		decorationStop.StartNode = decorationStarts[i]
		decorationStop.SetAttribute("decoration", TextDecorationLineNone)
		head = node.InsertAfter(head, cur, decorationStop)
		cur = decorationStop
	}
	if hasHyperlink {
		hyperlinkStop = node.NewStartStop()
		hyperlinkStop.StartNode = hyperlinkStart
		head = node.InsertAfter(head, cur, hyperlinkStop)
		cur = hyperlinkStop
	}
	if textStructure != nil {
		setTextStructure(head, textStructure)
	}

	return head, nil
}

// setTextStructure gives every glyph in the list, also in the hyphenation
// material of a discretionary, the structure element se, see
// SettingStructure.
func setTextStructure(list node.Node, se *document.StructureElement) {
	for n := list; n != nil; n = n.Next() {
		switch v := n.(type) {
		case *node.Glyph:
			v.SetAttribute(document.AttrTextStructure, se)
		case *node.Disc:
			setTextStructure(v.Pre, se)
			setTextStructure(v.Post, se)
			setTextStructure(v.Replace, se)
		}
	}
}

// tabGlue returns the glue for a tab, SettingTabSize or SettingTabSizeSpaces
// wide. With tab stops the line breaker gives it another width when it
// reaches one; without, it is ordinary glue as it always was. A width
// counted in spaces is counted in the run's spaces as rendered, so scaled
// tells it the run's horizontal scale.
func tabGlue(ts TypesettingSettings, fnt *font.Font, scaled func(bag.ScaledPoint) bag.ScaledPoint) *node.Glue {
	g := node.NewGlue()
	g.Attributes = node.H{"origin": "tab"}
	if _, ok := ts[SettingTabStops]; ok {
		g.Subtype = node.GlueTab
	}
	hasTabsize := false
	if wd, ok := ts[SettingTabSize]; ok {
		if tabsize, ok := wd.(bag.ScaledPoint); ok && tabsize > 0 {
			hasTabsize = true
			g.Width = bag.ScaledPoint(tabsize)
		}
	}
	if tw, ok := ts[SettingTabSizeSpaces]; ok && !hasTabsize {
		if nspaces, ok := tw.(int); ok {
			g.Width = scaled(bag.ScaledPoint(nspaces) * fnt.Space)
			hasTabsize = true
		}
	}
	if !hasTabsize {
		g.Width = scaled(4 * fnt.Space)
	}
	return g
}

// leaderPattern builds the box a leader glue repeats from the string str.
func (fe *Document) leaderPattern(ts TypesettingSettings, str string) (*node.HList, error) {
	// Pattern whitespace must keep its exact widths: a thin space inside
	// "  .  " has to render as a thin space, not collapse to the TeX
	// inter-word fnt.Space glue. The preserve-whitespace branch in
	// BuildNodelistFromString uses the atom's shaper-provided Advance
	// instead of the font-wide Space default.
	ts[SettingPreserveWhitespace] = true
	nl, err := fe.BuildNodelistFromString(ts, str)
	if err != nil || nl == nil {
		return nil, err
	}
	return node.Hpack(nl), nil
}

// isParagraphIndentSetting reports whether k is one of the indent settings
// paragraphOptions reads off the paragraph itself. They are not passed down
// to child texts: an inline child has no lines of its own to indent, and a
// copy on the child would outlive the pass that derived it, which matters
// for a float's band (htmlbag) that is recomputed on every pass.
func isParagraphIndentSetting(k SettingType) bool {
	switch k {
	case SettingIndentLeft, SettingIndentLeftRows, SettingIndentRight, SettingIndentRightRows, SettingIndentStart, SettingIndentStartRows, SettingIndentLeftSteps, SettingIndentRightSteps:
		return true
	}
	return false
}

// Mknodes creates a list of nodes which which can be formatted to a given
// width. The returned head and the tail are the beginning and the end of the
// node list.
//
// ts is a paragraph for the bidi algorithm: its levels are resolved once over
// the text of ts and all its child texts, with the direction of
// SettingDirection (left to right when it is not set), see newParagraphBidi.
func (fe *Document) Mknodes(ts *Text) (head node.Node, tail node.Node, err error) {
	bag.Logger.Log(context.Background(), -8, "Document#Mknodes")
	if len(ts.Items) == 0 {
		return nil, nil, nil
	}
	dir, _ := ts.Settings[SettingDirection].(Direction)
	pb := newParagraphBidi(ts, dir)
	head, tail, err = fe.mknodes(ts, pb, true)
	if err == nil && !pb.done() {
		// collectBidiText and mknodes walk the items differently. The
		// strings after the difference were resolved on their own.
		bag.Logger.Warn("Mknodes: bidi text and node list differ, bidi levels resolved per string")
	}
	return head, tail, err
}

// holdsDest reports whether the node list l or a list in it holds a
// destination called name.
func holdsDest(l node.Node, name any) bool {
	for n := l; n != nil; n = n.Next() {
		switch v := n.(type) {
		case *node.StartStop:
			if v.Action == node.ActionDest && sameDest(v.Value, name) {
				return true
			}
		case *node.HList:
			if holdsDest(v.List, name) {
				return true
			}
		case *node.VList:
			if holdsDest(v.List, name) {
				return true
			}
		}
	}
	return false
}

// sameDest reports whether a and b name the same destination, a string or a
// number.
func sameDest(a, b any) bool {
	switch x := a.(type) {
	case string:
		y, ok := b.(string)
		return ok && x == y
	case int:
		y, ok := b.(int)
		return ok && x == y
	}
	return false
}

// mknodes builds the nodes of ts, see Mknodes. pb holds the bidi levels of
// the paragraph ts belongs to; every item takes the levels of its runes.
// top is true for the Text Mknodes is called with.
func (fe *Document) mknodes(ts *Text, pb *paragraphBidi, top bool) (head node.Node, tail node.Node, err error) {
	if len(ts.Items) == 0 {
		return nil, nil, nil
	}
	// The strings and child texts inherit the settings of this text; they
	// are only read below, so the map is shared. A copy is made when
	// SettingDest has to be dropped from it.
	newSettings := ts.Settings
	var nl, end node.Node
	var hyperlinkStartNode *node.StartStop
	// endLink ends the link hyperlinkStartNode started.
	endLink := func() {
		endHL := node.NewStartStop()
		endHL.Action = node.ActionNone
		endHL.StartNode = hyperlinkStartNode
		hyperlinkStartNode = nil
		head = node.InsertAfter(head, tail, endHL)
		tail = endHL
	}
	var hyperlinkDest string

	// Insert a destination anchor if SettingDest is set on this text block.
	// The strings below must not repeat it, so they get a copy of the
	// settings without the destination. A prepended list marker that holds
	// the destination already, built with the settings of its item, keeps
	// the only one: the destination stays where the item visibly begins.
	if destName, ok := ts.Settings[SettingDest]; ok {
		if prep, ok := ts.Settings[SettingPrepend].(node.Node); !ok || !holdsDest(prep, destName) {
			destStart := node.NewStartStop()
			destStart.Action = node.ActionDest
			destStart.Value = destName
			head = node.InsertAfter(head, tail, destStart)
			tail = destStart
		}
		newSettings = maps.Clone(ts.Settings)
		delete(newSettings, SettingDest)
	}

	// Prepend custom nodes (e.g., list markers) before processing items.
	if prep, ok := ts.Settings[SettingPrepend]; ok {
		if pn, ok := prep.(node.Node); ok {
			cp := node.CopyList(pn)
			if lv := pb.take(1); lv != nil {
				for n := cp; n != nil; n = n.Next() {
					n.SetBidiLevel(lv[0])
				}
			}
			head = node.InsertAfter(head, tail, cp)
			tail = node.Tail(cp)
		}
	}
	// An override of the whole paragraph, see collectBidiText.
	var paragraphClosing string
	if top {
		var open string
		open, paragraphClosing = paragraphControls(ts)
		pb.take(utf8.RuneCountInString(open))
	}

	for _, itm := range ts.Items {
		switch t := itm.(type) {
		case string:
			if hyperlinkStartNode != nil {
				endLink()
			}

			strLevels := pb.take(utf8.RuneCountInString(t))
			nl, err = fe.buildNodelistFromString(newSettings, t, strLevels)
			if err != nil {
				return nil, nil, err
			}

			if nl != nil {
				head = node.InsertAfter(head, tail, nl)
				tail = node.Tail(nl)
			}
		case *Text:
			// Leader: create pattern HList + leader Glue instead of recursing.
			if leaderStr, ok := t.Settings[SettingLeader]; ok {
				leaderLevel := pb.take(1)
				for k, v := range newSettings {
					if _, found := t.Settings[k]; !found {
						t.Settings[k] = v
					}
				}
				delete(t.Settings, SettingLeader)
				pattern, err := fe.leaderPattern(t.Settings, leaderStr.(string))
				if err != nil {
					return nil, nil, err
				}
				if pattern != nil {
					g := node.NewGlue()
					g.Stretch = bag.Factor
					g.StretchOrder = node.StretchFilll
					g.Leader = pattern
					g.LeaderType = node.LeaderAligned
					if leaderLevel != nil {
						g.SetBidiLevel(leaderLevel[0])
					}
					head = node.InsertAfter(head, tail, g)
					tail = g
				}
				continue
			}
			// A text without the link of the one before it ends the link.
			if hyperlinkStartNode != nil {
				if hlSetting, ok := t.Settings[SettingHyperlink]; !ok || hlSetting.(document.Hyperlink).URI != hyperlinkDest {
					endLink()
				}
			}
			if hyperlinkStartNode == nil {
				// we are within a hyperlink, so lets remove all startstop
				if hlSetting, ok := t.Settings[SettingHyperlink]; ok {
					hl := hlSetting.(document.Hyperlink)
					// insert a startstop with the hyperlink
					hyperlinkDest = hl.URI
					startHL := node.NewStartStop()
					startHL.Action = node.ActionHyperlink
					startHL.Value = &hl
					hyperlinkStartNode = startHL
					head = node.InsertAfter(head, tail, startHL)
					tail = startHL
				}
			}
			// copy current settings to the child if not already set.
			for k, v := range newSettings {
				if _, found := t.Settings[k]; !found && !isParagraphIndentSetting(k) && !isInlineEdgeSetting(k) && k != SettingActualText && k != SettingUnicodeBidi {
					t.Settings[k] = v
				}
			}
			// We must not let the child re-emit its own hyperlink,
			// prepend (list marker) or destination during the recursive
			// Mknodes/BuildNodelistFromString call below: the surrounding
			// start/stop already brackets it. Deleting them outright,
			// however, would destructively consume the caller's Text.
			// Table layout calls FormatParagraph several times on the
			// same cell Text (minWidth + maxWidth measurement passes, then
			// the real build); after the first pass the child would have
			// lost its hyperlink, so no Link annotation reaches the page.
			// Snapshot the three settings here and restore them right
			// after the recursion so the Text stays re-formattable.
			savedHyperlink, hadHyperlink := t.Settings[SettingHyperlink]
			savedPrepend, hadPrepend := t.Settings[SettingPrepend]
			savedDest, hadDest := t.Settings[SettingDest]
			delete(t.Settings, SettingHyperlink)
			delete(t.Settings, SettingPrepend)
			delete(t.Settings, SettingDest)
			// The child's own destination, such as an id on an inline
			// element, goes in front of its nodes here, as the hyperlink
			// above does. newSettings never carries one, so it is not
			// inherited from this text.
			if hadDest {
				destStart := node.NewStartStop()
				destStart.Action = node.ActionDest
				destStart.Value = savedDest
				head = node.InsertAfter(head, tail, destStart)
				tail = destStart
			}

			// Per-run language switch. If the child Text carries an explicit
			// SettingLanguage that differs from the surrounding context, emit
			// node.Lang markers around its node list so the Hyphenate walker
			// swaps patterns for the run and restores the parent's patterns
			// afterwards. Settings inheritance has already happened above, so
			// child-without-explicit-lang inherits the parent's value and the
			// pointers compare equal here — no spurious switch is emitted.
			parentLang, _ := newSettings[SettingLanguage].(*lang.Lang)
			childLang, _ := t.Settings[SettingLanguage].(*lang.Lang)
			needsLangSwitch := childLang != nil && childLang != parentLang

			if needsLangSwitch {
				opener := node.NewLang()
				opener.Lang = childLang
				head = node.InsertAfter(head, tail, opener)
				tail = opener
			}

			// Inline background. Only a child Text whose colour differs from
			// the surrounding one gets a box behind its glyphs; the
			// paragraph's own colour is painted by prepareParagraph. The pair
			// of markers is resolved after line breaking, once it is known
			// which lines the child spans (see postLinebreakBackground).
			// Inheritance above copied the parent's colour into a child
			// without one, so such a child compares equal here. inlineBox
			// puts the markers in the list.
			parentBG := fe.backgroundColorOf(newSettings[SettingBackgroundColor])
			childBG := fe.backgroundColorOf(t.Settings[SettingBackgroundColor])
			var bgStart *node.StartStop
			if childBG != nil && !sameColor(childBG, parentBG) {
				bgStart = fe.inlineBackgroundStart(t, childBG)
			}

			// The bidi control characters around the child are in the
			// text of the paragraph only, see collectBidiText.
			open, closing := bidiControls(t, DirectionLTR)
			pb.take(utf8.RuneCountInString(open))
			from := pb.position()
			nl, end, err = fe.mknodes(t, pb, false)
			to := pb.position()
			pb.take(utf8.RuneCountInString(closing))
			// Restore the settings consumed above so a later
			// re-formatting of the same Text (table measurement passes)
			// still sees them.
			if hadHyperlink {
				t.Settings[SettingHyperlink] = savedHyperlink
			}
			if hadPrepend {
				t.Settings[SettingPrepend] = savedPrepend
			}
			if hadDest {
				t.Settings[SettingDest] = savedDest
			}
			if err != nil {
				return nil, nil, err
			}
			// The margin and the padding of the child go once around all
			// of its content, not around each of its strings: they belong
			// to the start of its first box and the end of its last one.
			// Each takes the bidi level of the text at its edge, so the
			// line reorder does not cut the run there.
			if actual, ok := t.Settings[SettingActualText].(string); ok {
				markActualText(nl, end, actual)
			}
			firstLevel, lastLevel, ok := pb.edgeLevels(from, to)
			if !ok && nl != nil {
				firstLevel, lastLevel = nl.BidiLevel(), end.BidiLevel()
			}
			edgeStart, edgeEnd := inlineBoxEdges(t.Settings)
			if bh, bt := inlineBox(nl, end, edgeStart, edgeEnd, bgStart, firstLevel, lastLevel); bh != nil {
				head = node.InsertAfter(head, tail, bh)
				tail = bt
			}

			if needsLangSwitch {
				// Restore the surrounding language. If the parent had no
				// explicit SettingLanguage, the document default is what
				// FormatParagraph started with — that's the language the
				// run after this child should be hyphenated under.
				closerLang := parentLang
				if closerLang == nil {
					closerLang = fe.Doc.DefaultLanguage
				}
				if closerLang != nil {
					closer := node.NewLang()
					closer.Lang = closerLang
					head = node.InsertAfter(head, tail, closer)
					tail = closer
				}
			}
		case node.Node:
			// A node beside a link is not part of it: the link is a Text.
			if hyperlinkStartNode != nil {
				endLink()
			}
			// Insert a fresh copy, never the shared node object from
			// te.Items. Table layout formats each cell's Text several times
			// (min-width, max-width, build); reusing the identical node
			// pointer let InsertAfter drag the previous pass's stale
			// Prev/Next chain back into the list, which duplicated the first
			// glyph after a <br> and truncated the rest. Copying per pass is
			// consistent with the string and *Text branches, which also
			// build fresh nodes every pass. Copy() clones the node's
			// Attributes, so origin markers / structure tags survive.
			c := t.Copy()
			if vl, ok := c.(*node.VList); ok {
				c = baselineBox(vl)
			}
			if lv := pb.take(1); lv != nil {
				c.SetBidiLevel(lv[0])
			}
			head = node.InsertAfter(head, tail, c)
			tail = c
		case *Table:
			s := node.NewStartStop()
			s.Attributes = node.H{"table": t}
			head = node.InsertAfter(head, tail, s)
			tail = s
		default:
			return nil, nil, fmt.Errorf("Mknodes: unknown item type %T", t)
		}
	}
	if hyperlinkStartNode != nil {
		endLink()
	}
	pb.take(utf8.RuneCountInString(paragraphClosing))
	return head, tail, nil
}

// paragraphFont is the font of te itself, the paragraph's root inline box,
// when te sets SettingRecordLineTrims (see textFont).
func (fe *Document) paragraphFont(te *Text) *font.Font {
	if rec, _ := te.Settings[SettingRecordLineTrims].(bool); !rec {
		return nil
	}
	fnt, err := fe.textFont(te)
	if err != nil {
		bag.Logger.Error("Cannot load the paragraph's face for its line trims", "error", err)
	}
	return fnt
}

// textFont is the font of te itself: its family, weight and style under its
// synthesis setting and variations, at its size, as its own glyphs get it,
// loading the face if no glyph has. Nil when te names no family or size.
func (fe *Document) textFont(te *Text) (*font.Font, error) {
	ff, _ := te.Settings[SettingFontFamily].(*FontFamily)
	var size bag.ScaledPoint
	switch t := te.Settings[SettingSize].(type) {
	case bag.ScaledPoint:
		size = t
	case int64:
		size = bag.ScaledPoint(t)
	}
	if ff == nil || size == 0 {
		return nil, nil
	}
	weight := FontWeight400
	switch t := te.Settings[SettingFontWeight].(type) {
	case FontWeight:
		weight = t
	case int:
		weight = FontWeight(t)
	}
	style, _ := te.Settings[SettingStyle].(FontStyle)
	fs, err := ff.GetFontSourceFor(weight, style, te.Settings)
	if err != nil || fs == nil {
		return nil, nil
	}
	variations, _ := te.Settings[SettingFontVariationSettings].(map[string]float64)
	fnt, _, err := fe.sourceFont(fs, size, variations)
	if err != nil {
		return nil, err
	}
	return fnt, nil
}

// baselineBox puts vl, a box in running text, on the baseline of its line:
// its bottom at the depth below it, as TeX sets a vbox in a paragraph. A
// VList in an HList hangs from the top of the HList, which is what the cells
// of a table row want; in a line it would hang from the top of the tallest
// item. The HList carries vl's size, so the line sees the same box.
func baselineBox(vl *node.VList) *node.HList {
	hl := node.NewHList()
	hl.List = vl
	hl.Width = vl.Width
	hl.Height = vl.Height
	hl.Depth = vl.Depth
	return hl
}
