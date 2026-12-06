package frontend

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/dihedron/galley/pkg/text/lang"
	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/document"
	"github.com/dihedron/galley/pkg/typeset/font"
	"github.com/dihedron/galley/pkg/typeset/node"
)

var (
	patternDirsMu sync.Mutex
	patternDirs   []string
)

// AddPatternDir names a directory with hyphenation pattern files, <tag>.txt
// with the lower-case tag, as in patterns/ in the repository (see its
// README.md for the licence of each set). The library embeds none: a language
// with no file in any named directory is set without hyphenation. The first
// directory that has a file wins. Call it before the first document is made.
func AddPatternDir(dir string) {
	patternDirsMu.Lock()
	patternDirs = append(patternDirs, dir)
	patternDirsMu.Unlock()
	resetSharedLangs()
}

// validTag reports whether s can be the name of a pattern file: lower-case
// letters, digits and single hyphens, as a tag is. The tag of a document is
// outside data, and it must never name a path.
func validTag(s string) bool {
	if s == "" || s[0] == '-' || s[len(s)-1] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
		case c == '-' && s[i-1] != '-':
		default:
			return false
		}
	}
	return true
}

// patternData returns the patterns of the set called name, read from the
// first pattern directory that has it. It is empty for a name that is not a
// valid tag, "" and a set that is not found.
func patternData(name string) string {
	if !validTag(name) {
		return ""
	}
	patternDirsMu.Lock()
	dirs := slices.Clone(patternDirs)
	patternDirsMu.Unlock()
	for _, d := range dirs {
		if b, err := os.ReadFile(filepath.Join(d, name+".txt")); err == nil {
			return string(b)
		}
	}
	return ""
}

// patternSet returns the name of the patterns for a language tag, and whether
// there are any in the pattern directories. The tag is a BCP 47 tag
// ("it-IT") or its POSIX form ("it_IT"), in any case. The longest match wins:
// "en-US" has patterns of its own, "en-AU" falls back to "en", "de-AT" to
// "de".
func patternSet(tag string) (string, bool) {
	key := strings.ReplaceAll(strings.ToLower(tag), "_", "-")
	sharedLangsMu.Lock()
	name, ok := patternSets[key]
	sharedLangsMu.Unlock()
	if !ok {
		name = findPatternSet(key)
		sharedLangsMu.Lock()
		patternSets[key] = name
		sharedLangsMu.Unlock()
	}
	return name, name != ""
}

// findPatternSet walks a normalised tag up to its language and returns the
// first name that has a pattern file.
func findPatternSet(tag string) string {
	for tag != "" {
		if patternData(tag) != "" {
			return tag
		}
		i := strings.LastIndexByte(tag, '-')
		if i < 0 {
			break
		}
		tag = tag[:i]
	}
	return ""
}

// IsHyphenationSupported reports whether hyphenation patterns are available
// for the given BCP 47 language tag: its own, or those of its language.
func IsHyphenationSupported(langname string) bool {
	_, ok := patternSet(langname)
	return ok
}

// newNoopLang returns a language object whose Hyphenate() never produces any
// breakpoints. Used for languages without TeX patterns (Arabic, Hebrew, CJK,
// …) and for runs whose CSS `hyphens` property forbids automatic hyphenation.
// The empty pattern set is the natural no-op: doHyphenate finds no matching
// substring patterns, so no break positions are emitted.
func newNoopLang(langname string) (*lang.Lang, error) {
	l, err := sharedLang("")
	if err != nil {
		return nil, err
	}
	l.Name = langname
	return l, nil
}

var (
	sharedLangsMu sync.Mutex
	// sharedLangs holds each pattern set parsed once, by its name, "" being
	// the empty set. AddPatternDir empties it.
	sharedLangs = map[string]*lang.Lang{}
	// patternSets holds the set each normalised tag found, "" for none.
	patternSets = map[string]string{}
)

// resetSharedLangs forgets the parsed sets, after the directories changed.
func resetSharedLangs() {
	sharedLangsMu.Lock()
	clear(sharedLangs)
	clear(patternSets)
	sharedLangsMu.Unlock()
}

// sharedLang returns a Lang of the caller's own over the patterns named vn,
// parsing them on their first use.
func sharedLang(vn string) (*lang.Lang, error) {
	sharedLangsMu.Lock()
	defer sharedLangsMu.Unlock()
	l, ok := sharedLangs[vn]
	if !ok {
		var err error
		if l, err = lang.NewFromReader(strings.NewReader(patternData(vn))); err != nil {
			return nil, err
		}
		sharedLangs[vn] = l
	}
	return l.Copy(), nil
}

// GetLanguageCached returns the language object for langname using
// fe.Doc.Languages as a per-document cache. Use this from style-resolution
// code that may request the same language many times, so the document holds
// one language object per tag. Cached entries are keyed by the original tag
// (case preserved); GetLanguage normalisation still applies on miss.
func (fe *Document) GetLanguageCached(langname string) (*lang.Lang, error) {
	if l, ok := fe.Doc.Languages[langname]; ok {
		return l, nil
	}
	l, err := GetLanguage(langname)
	if err != nil {
		return nil, err
	}
	if fe.Doc.Languages == nil {
		fe.Doc.Languages = make(map[string]*lang.Lang)
	}
	fe.Doc.Languages[langname] = l
	return l, nil
}

// GetLanguage returns a language object for the given BCP 47 tag ("it-IT")
// or its POSIX form ("it_IT"), in any case; see patternSet for how the tag
// finds its patterns.
//
// For tags without TeX hyphenation patterns the function returns a no-op
// language (see newNoopLang) and no error, and logs a warning. This matches
// CSS Text 3 §6 hyphenation: a UA without matching patterns must not
// hyphenate. Callers that need to verify pattern availability should consult
// IsHyphenationSupported first.
func GetLanguage(langname string) (*lang.Lang, error) {
	vn, ok := patternSet(langname)
	if !ok {
		bag.Logger.Warn("No hyphenation patterns; using no-op hyphenator", "name", langname)
		return newNoopLang(langname)
	}
	bag.Logger.Debug("Load language from memory", "name", langname)
	l, err := sharedLang(vn)
	if err != nil {
		return nil, err
	}
	l.Name = langname
	return l, nil
}

// glyphChars is the number of characters a glyph sets: those of its
// Components, more than one for a ligature, or its one codepoint.
func glyphChars(g *node.Glyph) int {
	if g.Components == "" {
		return 1
	}
	return utf8.RuneCountInString(g.Components)
}

func insertBreakpoints(l *lang.Lang, word *strings.Builder, wordstart node.Node, fnt *font.Font) {
	if word.Len() == 0 {
		return
	}
	str := word.String()
	word.Reset()
	// The points count characters, and a ligature glyph sets several of
	// them, so the walk counts characters too. chars is the number of
	// characters up to cur.
	cur := wordstart
	chars, at := 0, 0
	var before, split node.Node
	for _, step := range l.Hyphenate(str) {
		at += step
		for cur != nil && chars < at {
			if g, ok := cur.(*node.Glyph); ok {
				chars += glyphChars(g)
				before = cur
			}
			cur = cur.Next()
		}
		if cur == nil {
			break
		}
		if chars != at {
			// The point is inside the ligature before: a Disc sets it
			// apart if the word breaks there, once for each ligature.
			if g, ok := before.(*node.Glyph); ok && before != split {
				splitLigature(g, glyphChars(g)-(chars-at), fnt)
				split = before
			}
			continue
		}
		if g, ok := before.(*node.Glyph); ok && before != split {
			insertDiscAfter(g, fnt)
			continue
		}
		// A point right after a ligature that a Disc sets apart: that
		// Disc replaces it already.
		if cur.Type() == node.TypeKern {
			cur = cur.Next()
		}
		disc := node.NewDisc()
		disc.Pre = newHyphen(fnt, before)
		node.InsertBefore(wordstart, cur, disc)
	}
}

// insertDiscAfter puts a Disc for a break after the glyph g into the list.
// The text shaper kerns g against the glyph after it, which a break moves to
// the next line, and does not kern g against the hyphen, which it did not
// see. As TeX does, a break replaces g and the kerns after it with g and the
// hyphen shaped together: the line ends with the kern of the font between
// them, and the kern to the next glyph goes (bag#109). Without the hyphen
// in g's font, and in right to left text, which the shaper returns in
// visual order, g stays and only its kerns go.
func insertDiscAfter(g *node.Glyph, fnt *font.Font) {
	kerns := 0
	for n := g.Next(); n != nil && n.Type() == node.TypeKern; n = n.Next() {
		kerns++
	}
	if disc := discReplacing(g, kerns); disc != nil {
		node.InsertBefore(g.Prev(), g, disc)
		return
	}
	disc := node.NewDisc()
	disc.SetBidiLevel(g.BidiLevel())
	disc.Pre = newHyphen(fnt, g)
	var at node.Node = g
	if g.BidiLevel()%2 == 0 {
		disc.ReplaceCount = kerns
	} else if kerns > 0 {
		// As before: after the kern of g to the next glyph.
		at = g.Next()
	}
	node.InsertAfter(at, at, disc)
}

// discReplacing returns the Disc that goes before g for a break after g and
// replaces g and the kerns after it, or nil when g is right to left, starts
// the list or the hyphen cannot be shaped with g, see insertDiscAfter.
func discReplacing(g *node.Glyph, kerns int) *node.Disc {
	if g.BidiLevel()%2 != 0 || g.Prev() == nil {
		return nil
	}
	pre := hyphenated(g, g.Components)
	if pre == nil {
		return nil
	}
	disc := node.NewDisc()
	disc.SetBidiLevel(g.BidiLevel())
	disc.Pre = pre
	disc.ReplaceCount = 1 + kerns
	return disc
}

// hyphenated returns the glyphs of text followed by the hyphen of g's run,
// shaped together in the font of g the way its run was, so the font kerns
// the last glyph against the hyphen. It is nil when the run has no hyphen,
// text is empty or the font has no glyph for it or the hyphen.
func hyphenated(g *node.Glyph, text string) node.Node {
	if g.Font == nil || text == "" {
		return nil
	}
	hyphen := g.Font.Hyphenchar.Components
	if g.Shaping != nil && g.Shaping.Hyphen != nil {
		hyphen = *g.Shaping.Hyphen
	}
	if hyphen == "" {
		return nil
	}
	if shaped := shapeLike(g, text+hyphen, false); allGlyphsKnown(shaped) {
		return shaped
	}
	return nil
}

// newHyphen is the list of glyphs that ends a line after the glyph before: the
// Hyphen of its run, shaped as the run, or else the font's Hyphenchar. A Hyphen
// the font has no glyph for gets Hyphenchar too, Font.Shape reports it.
func newHyphen(fnt *font.Font, before node.Node) node.Node {
	if g, ok := before.(*node.Glyph); ok && g.Font != nil && g.Shaping != nil && g.Shaping.Hyphen != nil {
		if *g.Shaping.Hyphen == "" {
			return nil
		}
		if shaped := shapeLike(g, *g.Shaping.Hyphen, false); allGlyphsKnown(shaped) {
			return shaped
		}
	}
	hyphen := node.NewGlyph()
	if fnt != nil {
		hyphen.Font = fnt
		hyphen.Width = fnt.Hyphenchar.Advance
		hyphen.Components = fnt.Hyphenchar.Components
		hyphen.Codepoint = fnt.Hyphenchar.Codepoint
	}
	// The hyphen ends the line after the glyph before the break, so it
	// takes that glyph's scale when a word spans two runs.
	if g, ok := before.(*node.Glyph); ok && g.HorizontalScale != 0 && g.HorizontalScale != 1 {
		hyphen.Width = bag.MultiplyFloat(hyphen.Width, g.HorizontalScale)
		hyphen.HorizontalScale = g.HorizontalScale
	}
	// The hyphen belongs to the element of the word it breaks.
	if g, ok := before.(*node.Glyph); ok {
		if se, ok := g.Attributes[document.AttrTextStructure]; ok {
			hyphen.SetAttribute(document.AttrTextStructure, se)
		}
	}
	return hyphen
}

// allGlyphsKnown reports whether the list has glyphs and none is .notdef.
func allGlyphsKnown(list node.Node) bool {
	for n := list; n != nil; n = n.Next() {
		if g, ok := n.(*node.Glyph); ok && g.Codepoint == 0 {
			return false
		}
	}
	return list != nil
}

// splitLigature puts a Disc before the ligature g that breaks the word after
// the first k characters of g, as TeX does (bag#90): the line ends with
// those characters and a hyphen, the next one starts with the rest, and g is
// dropped. Without a break g stays. Both parts are shaped anew the way g's
// run was, so they can be ligatures of their own.
func splitLigature(g *node.Glyph, k int, fnt *font.Font) {
	// A Disc before the first node of the list would need a new head.
	if g.Prev() == nil || g.Font == nil {
		return
	}
	r := []rune(g.Components)
	// Pre is followed by the hyphen, so it takes the letter spacing after
	// its last glyph. After Post the letter spacing of g follows in the
	// list.
	// Pre and the hyphen are shaped together, so the font kerns them
	// (bag#109).
	pre := hyphenated(g, string(r[:k]))
	if pre == nil {
		pre = shapeLike(g, string(r[:k]), true)
		if tail := node.Tail(pre); tail != nil {
			if hyphen := newHyphen(fnt, tail); hyphen != nil {
				tail.SetNext(hyphen)
				hyphen.SetPrev(tail)
			}
		}
	}
	post := shapeLike(g, string(r[k:]), false)
	if pre == nil || post == nil {
		return
	}
	disc := node.NewDisc()
	disc.Pre = pre
	disc.Post = post
	disc.ReplaceCount = 1
	disc.SetBidiLevel(g.BidiLevel())
	node.InsertBefore(g.Prev(), g, disc)
}

// shapeLike shapes text in the font of g with the features, variations and
// letter spacing of its run and returns the glyphs, which take the scale,
// offsets and attributes of g. spaceAfter adds the letter spacing after the
// last glyph too.
func shapeLike(g *node.Glyph, text string, spaceAfter bool) node.Node {
	scaled := func(wd bag.ScaledPoint) bag.ScaledPoint {
		if g.HorizontalScale == 0 || g.HorizontalScale == 1 {
			return wd
		}
		return bag.MultiplyFloat(wd, g.HorizontalScale)
	}
	sh := g.Shaping
	if sh == nil {
		sh = &font.Shaping{}
	}
	var head, cur node.Node
	add := func(n node.Node) {
		n.SetBidiLevel(g.BidiLevel())
		head = node.InsertAfter(head, cur, n)
		cur = n
	}
	atoms := g.Font.Shape(text, sh.Features)
	for i, a := range atoms {
		n := g.Copy().(*node.Glyph)
		n.Codepoint = a.Codepoint
		n.Components = a.Components
		n.Width = scaled(a.Advance)
		n.Height = a.Height
		n.Depth = a.Depth
		n.XOffset = scaled(a.XOffset)
		add(n)
		last := i == len(atoms)-1
		if a.Kernafter != 0 && !last {
			k := node.NewKern()
			k.Kern = scaled(a.Kernafter)
			add(k)
		}
		if sh.LetterSpacing != 0 && (!last || spaceAfter) {
			k := node.NewKern()
			k.Kern = sh.LetterSpacing
			add(k)
		}
	}
	return head
}

// Hyphenate inserts hyphenation points in to the list.
func Hyphenate(nodelist node.Node, defaultLang *lang.Lang) {
	// hyphenation points should be inserted when a language changes or when
	// the word ends (with a comma or a space for example).
	curlang := defaultLang
	var wordboundary bool

	var wordstart node.Node
	var b strings.Builder
	var curfont *font.Font
	// The nodes a soft hyphen's Disc replaces end the word before it.
	var endAfter int

	for e := nodelist; e != nil; e = e.Next() {
		switch v := e.(type) {
		case *node.Glyph:
			curfont = v.Font
			if wordstart == nil && v.Hyphenate {
				b.Reset()
				wordstart = e
			}
			if wordstart != nil && !v.Hyphenate {
				wordboundary = true
			}

			if v.Hyphenate {
				if v.Components != "" {
					b.WriteString(v.Components)
				} else {
					b.WriteRune(rune(v.Codepoint))
				}
			}
		case *node.Glue:
			wordboundary = true
		case *node.Lang:
			curlang = v.Lang
			wordboundary = true
		case *node.Kern:
			wordboundary = false
		case *node.Disc:
			if v.ReplaceCount > 0 {
				endAfter = v.ReplaceCount
				continue
			}
			wordboundary = true
		default:
			wordboundary = true

		}
		if endAfter > 0 {
			endAfter--
			if endAfter == 0 {
				wordboundary = true
			}
		}
		if wordboundary {
			insertBreakpoints(curlang, &b, wordstart, curfont)
			wordstart = nil
			wordboundary = false
		}
	}
	if wordstart != nil {
		insertBreakpoints(curlang, &b, wordstart, curfont)
	}
}
