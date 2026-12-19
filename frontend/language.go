package frontend

import (
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/document"
	"github.com/boxesandglue/boxesandglue/backend/font"
	"github.com/boxesandglue/boxesandglue/backend/lang"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

//go:generate rake genpatterns

var languagecodeVarname = map[string]string{
	"bg":    "bg",
	"ca":    "ca",
	"cs":    "cs",
	"cy":    "cy",
	"da":    "da",
	"de":    "de",
	"el":    "el",
	"en":    "en",
	"en_gb": "engb",
	"en_us": "enus",
	"eo":    "eo",
	"es":    "es",
	"et":    "et",
	"eu":    "eu",
	"fi":    "fi",
	"fr":    "fr",
	"ga":    "ga",
	"gl":    "gl",
	"grc":   "grc",
	"gu":    "gu",
	"hi":    "hi",
	"hr":    "hr",
	"hu":    "hu",
	"hy":    "hy",
	"id":    "id",
	"is":    "is",
	"it":    "it",
	"ku":    "ku",
	"kn":    "kn",
	"lt":    "lt",
	"ml":    "ml",
	"lv":    "lv",
	"nb":    "nb",
	"nl":    "nl",
	"nn":    "nn",
	"no":    "no",
	"pl":    "pl",
	"pt":    "pt",
	"ro":    "ro",
	"ru":    "ru",
	"sk":    "sk",
	"sl":    "sl",
	"sc":    "sc",
	"sv":    "sv",
	"tr":    "tr",
	"uk":    "uk",
}

// IsHyphenationSupported reports whether hyphenation patterns are available
// for the given BCP47 language tag. The check is conservative: only the
// canonical codes listed in languagecodeVarname (and their primary subtag
// fallbacks) qualify.
func IsHyphenationSupported(langname string) bool {
	newLangname := strings.ToLower(langname)
	if _, ok := languagecodeVarname[newLangname]; ok {
		return true
	}
	if split := strings.Split(newLangname, "_"); len(split) > 1 {
		if _, ok := languagecodeVarname[split[0]]; ok {
			return true
		}
	}
	return false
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
	// sharedLangs holds each pattern set parsed once, by its name in
	// hyphenationpatterns, "" being the empty set.
	sharedLangs = map[string]*lang.Lang{}
)

// sharedLang returns a Lang of the caller's own over the patterns named vn,
// parsing them on their first use.
func sharedLang(vn string) (*lang.Lang, error) {
	sharedLangsMu.Lock()
	defer sharedLangsMu.Unlock()
	l, ok := sharedLangs[vn]
	if !ok {
		var err error
		if l, err = lang.NewFromReader(strings.NewReader(hyphenationpatterns[vn])); err != nil {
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

// GetLanguage returns a language object for the given BCP47 tag. Tags can be
// the primary subtag ("de") or a primary+region composite ("de_DE", "en_US").
//
// For tags without TeX hyphenation patterns the function returns a no-op
// language (see newNoopLang). This matches CSS Text 3 §6 hyphenation: a UA
// without matching patterns must not hyphenate. Callers that need to verify
// pattern availability should consult IsHyphenationSupported first.
func GetLanguage(langname string) (*lang.Lang, error) {
	newLangname := strings.ToLower(langname)
	vn, ok := languagecodeVarname[newLangname]
	if !ok {
		if split := strings.Split(newLangname, "_"); len(split) > 1 {
			newLangname = split[0]
			vn, ok = languagecodeVarname[newLangname]
		}
	}
	if !ok {
		bag.Logger.Debug("No hyphenation patterns; using no-op hyphenator", "name", langname)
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
	// The line after a break starts with the glyphs after the Disc shaped
	// anew. That goes after all points of the word are in: the glyphs
	// shaped anew end at the next Disc.
	var discs []*node.Disc
	defer func() {
		for _, d := range discs {
			shapeLineStartAgain(d)
		}
	}()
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
				if d := splitLigature(g, glyphChars(g)-(chars-at), fnt); d != nil {
					discs = append(discs, d)
				}
				split = before
			}
			continue
		}
		if g, ok := before.(*node.Glyph); ok && before != split {
			discs = append(discs, insertDiscAfter(g, fnt))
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
		discs = append(discs, disc)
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
func insertDiscAfter(g *node.Glyph, fnt *font.Font) *node.Disc {
	kerns := 0
	for n := g.Next(); n != nil && n.Type() == node.TypeKern; n = n.Next() {
		kerns++
	}
	if disc := discReplacing(g, kerns); disc != nil {
		node.InsertBefore(g.Prev(), g, disc)
		return disc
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
	return disc
}

// discReplacing returns the Disc that goes before g for a break after g and
// replaces g and the kerns after it, or nil when g is right to left, starts
// the list or the hyphen cannot be shaped with g, see insertDiscAfter. When
// the shaper flags g as depending on the glyphs before it, they are shaped
// along as context (wordBefore).
func discReplacing(g *node.Glyph, kerns int) *node.Disc {
	if g.BidiLevel()%2 != 0 || g.Prev() == nil {
		return nil
	}
	var before string
	if g.UnsafeToBreak {
		before = wordBefore(g)
	}
	pre := hyphenated(g, before, g.Components)
	if pre == nil {
		return nil
	}
	disc := node.NewDisc()
	disc.SetBidiLevel(g.BidiLevel())
	disc.Pre = pre
	disc.ReplaceCount = 1 + kerns
	return disc
}

// sameRun reports whether a and b were shaped in one run: same font,
// shaping, scale and direction.
func sameRun(a, b *node.Glyph) bool {
	return a.Font == b.Font && a.Shaping == b.Shaping &&
		a.HorizontalScale == b.HorizontalScale && a.BidiLevel() == b.BidiLevel()
}

// wordBefore returns the characters of the glyphs before g in its run, back
// to the start of the word: the text the shaper saw before g. A Disc in
// between is passed, the glyphs it replaces are still in the list.
func wordBefore(g *node.Glyph) string {
	var parts []string
walk:
	for p := g.Prev(); p != nil; p = p.Prev() {
		switch v := p.(type) {
		case *node.Kern, *node.Disc:
		case *node.Glyph:
			if v.Components == "" || !sameRun(v, g) {
				break walk
			}
			parts = append(parts, v.Components)
		default:
			break walk
		}
	}
	slices.Reverse(parts)
	return strings.Join(parts, "")
}

// wordAfter returns the characters of the glyphs after g in its run, up to
// the end of the word, see wordBefore.
func wordAfter(g *node.Glyph) string {
	var b strings.Builder
walk:
	for n := g.Next(); n != nil; n = n.Next() {
		switch v := n.(type) {
		case *node.Kern, *node.Disc:
		case *node.Glyph:
			if v.Components == "" || !sameRun(v, g) {
				break walk
			}
			b.WriteString(v.Components)
		default:
			break walk
		}
	}
	return b.String()
}

// shapeLineStartAgain makes the line after a break at d start as if the
// text started there, as HarfBuzz, browsers and TeX set it: the glyphs after
// the nodes d replaces, up to the first one that is safe to break before,
// are shaped anew, with the rest of the word as context, and become Post
// (after the rest of a ligature d sets apart). Nothing changes when the
// first glyph is safe to break before or shaping anew gives the same
// glyphs. Right to left text is left as it is.
func shapeLineStartAgain(d *node.Disc) {
	if d == nil || d.BidiLevel()%2 != 0 {
		return
	}
	var h node.Node = d.Next()
	for i := 0; i < d.ReplaceCount && h != nil; i++ {
		h = h.Next()
	}
	first, ok := h.(*node.Glyph)
	if !ok || !first.UnsafeToBreak || first.Font == nil {
		return
	}
	var text strings.Builder
	var old, pending []node.Node
	last := first
segment:
	for n := node.Node(first); n != nil; n = n.Next() {
		switch v := n.(type) {
		case *node.Kern:
			pending = append(pending, v)
		case *node.Glyph:
			if !sameRun(v, first) || (v != first && !v.UnsafeToBreak) {
				break segment
			}
			if v.Components == "" {
				return
			}
			old = append(old, pending...)
			old = append(old, v)
			pending = pending[:0]
			text.WriteString(v.Components)
			last = v
		default:
			break segment
		}
	}
	template := first
	var postText strings.Builder
	for n := d.Post; n != nil; n = n.Next() {
		if g, ok := n.(*node.Glyph); ok {
			if postText.Len() == 0 {
				template = g
			}
			postText.WriteString(g.Components)
		}
	}
	postText.WriteString(text.String())
	// The rest of the word is shaped along as context and left out.
	post := keepChars(shapeLike(template, postText.String()+wordAfter(last), false), utf8.RuneCountInString(postText.String()))
	if !allGlyphsKnown(post) {
		return
	}
	if d.Post == nil && sameGlyphs(post, old) {
		return
	}
	d.Post = post
	d.ReplaceCount += len(old)
}

// sameGlyphs reports whether list has the glyphs and kerns of nodes, by
// glyph, width and kern.
func sameGlyphs(list node.Node, nodes []node.Node) bool {
	i := 0
	for n := list; n != nil; n, i = n.Next(), i+1 {
		if i >= len(nodes) {
			return false
		}
		switch v := n.(type) {
		case *node.Glyph:
			o, ok := nodes[i].(*node.Glyph)
			if !ok || o.Codepoint != v.Codepoint || o.Width != v.Width {
				return false
			}
		case *node.Kern:
			o, ok := nodes[i].(*node.Kern)
			if !ok || o.Kern != v.Kern {
				return false
			}
		default:
			return false
		}
	}
	return i == len(nodes)
}

// hyphenated returns the glyphs of text followed by the hyphen of g's run,
// shaped together in the font of g the way its run was, so the font kerns
// the last glyph against the hyphen. before is the text in front of text
// that the shaper needs as context, such as the capitals that make calt
// choose a capital ß; its glyphs are shaped along and left out. It is nil
// when the run has no hyphen, text is empty, the font has no glyph for it
// or the hyphen, or a glyph spans before and text.
func hyphenated(g *node.Glyph, before, text string) node.Node {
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
	shaped := shapeLike(g, before+text+hyphen, false)
	if before != "" {
		shaped = dropChars(shaped, utf8.RuneCountInString(before))
	}
	if allGlyphsKnown(shaped) {
		return shaped
	}
	return nil
}

// dropChars returns list without the glyphs of its first n characters and
// the kerns after them, nil when a glyph sets characters on both sides.
func dropChars(list node.Node, n int) node.Node {
	chars, cur := 0, list
	for cur != nil && chars < n {
		if g, ok := cur.(*node.Glyph); ok {
			chars += glyphChars(g)
		}
		cur = cur.Next()
	}
	if chars != n {
		return nil
	}
	for cur != nil && cur.Type() == node.TypeKern {
		cur = cur.Next()
	}
	if cur != nil {
		cur.SetPrev(nil)
	}
	return cur
}

// keepChars returns the glyphs of the first n characters of list and the
// kerns between them, nil when a glyph sets characters on both sides.
func keepChars(list node.Node, n int) node.Node {
	chars := 0
	var last node.Node
	for cur := list; cur != nil && chars < n; cur = cur.Next() {
		if g, ok := cur.(*node.Glyph); ok {
			chars += glyphChars(g)
			last = cur
		}
	}
	if chars != n || last == nil {
		return nil
	}
	last.SetNext(nil)
	return list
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
func splitLigature(g *node.Glyph, k int, fnt *font.Font) *node.Disc {
	// A Disc before the first node of the list would need a new head.
	if g.Prev() == nil || g.Font == nil {
		return nil
	}
	r := []rune(g.Components)
	// The glyphs before g that g depends on are shaped along with its first
	// part, see discReplacing.
	var before string
	if g.UnsafeToBreak {
		before = wordBefore(g)
	}
	// Pre is followed by the hyphen, so it takes the letter spacing after
	// its last glyph. After Post the letter spacing of g follows in the
	// list.
	// Pre and the hyphen are shaped together, so the font kerns them
	// (bag#109).
	pre := hyphenated(g, before, string(r[:k]))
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
		return nil
	}
	disc := node.NewDisc()
	disc.Pre = pre
	disc.Post = post
	disc.ReplaceCount = 1
	disc.SetBidiLevel(g.BidiLevel())
	node.InsertBefore(g.Prev(), g, disc)
	return disc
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
		n.UnsafeToBreak = a.UnsafeToBreak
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
