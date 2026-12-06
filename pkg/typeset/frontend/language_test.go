package frontend

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/dihedron/galley/pkg/text/hyphenation"
	"github.com/dihedron/galley/pkg/text/lang"
	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/document"
	"github.com/dihedron/galley/pkg/typeset/font"
	"github.com/dihedron/galley/pkg/typeset/node"
)

func TestLoadLang(t *testing.T) {
	testdata := []struct {
		req  string
		want string
	}{
		{"en", "en"},
		{"en_US", "en_US"},
		{"de", "de"},
		{"de_DE", "de_DE"},
	}

	for _, tc := range testdata {
		l, err := GetLanguage(tc.req)
		if err != nil {
			t.Error(err)
		}
		if l == nil {
			t.Errorf("d.GetLanguage(%q) = nil, want lang", tc.req)
		}
		if l.Name != tc.want {
			t.Errorf("d.GetLanguage(%q) Name = %q, want %q", tc.req, l.Name, tc.want)
		}
	}
}

// TestNoOpLanguage exercises the CSS Text 3 §6 contract: tags without TeX
// hyphenation patterns must resolve without error and never produce break
// points. Arabic, Hebrew, CJK, and any custom non-listed tag fall in here.
func TestNoOpLanguage(t *testing.T) {
	testdata := []string{"ar", "he", "ja", "zh", "made-up-tag", "x-test"}
	for _, tag := range testdata {
		l, err := GetLanguage(tag)
		if err != nil {
			t.Fatalf("GetLanguage(%q) returned error: %v", tag, err)
		}
		if l == nil {
			t.Fatalf("GetLanguage(%q) returned nil", tag)
		}
		if l.Name != tag {
			t.Errorf("GetLanguage(%q).Name = %q, want %q", tag, l.Name, tag)
		}
		// A typical word in a Latin-pattern language would have several
		// breakpoints; with a no-op hyphenator we expect the empty slice.
		if pos := l.Hyphenate("supercalifragilistic"); len(pos) != 0 {
			t.Errorf("GetLanguage(%q).Hyphenate produced %d breakpoints, want 0",
				tag, len(pos))
		}
	}
}

// TestIsHyphenationSupported documents which tags qualify as "auto-hyphenable"
// without falling through to the no-op sentinel.
func TestIsHyphenationSupported(t *testing.T) {
	for _, tag := range []string{"en", "EN", "en_US", "de", "de_DE"} {
		if !IsHyphenationSupported(tag) {
			t.Errorf("IsHyphenationSupported(%q) = false, want true", tag)
		}
	}
	for _, tag := range []string{"ar", "he", "ja", "zh", "klingon", ""} {
		if IsHyphenationSupported(tag) {
			t.Errorf("IsHyphenationSupported(%q) = true, want false", tag)
		}
	}
}

func TestHyphenate(t *testing.T) {
	str := ` computer.`
	var head, cur node.Node
	for _, r := range str {
		if r == ' ' {
			n := node.NewGlue()
			n.Width = 5 * bag.Factor
			head = node.InsertAfter(head, cur, n)
			cur = n
		} else {
			n := node.NewGlyph()
			n.Hyphenate = unicode.IsLetter(r)
			n.Codepoint = 123
			n.Components = string(r)
			n.Width = 5 * bag.Factor
			head = node.InsertAfter(head, cur, n)
			cur = n
		}
	}

	var dummy bytes.Buffer
	doc := document.NewDocument(&dummy)
	l, err := doc.LoadPatternFile(filepath.Join("testdata", "hyph-en-us.pat.txt"), "dummylang")
	if err != nil {
		t.Errorf("unexpected error %v", err)
	}
	Hyphenate(head, l)
	data := []node.Type{
		node.TypeGlue, node.TypeGlyph, node.TypeGlyph, node.TypeGlyph, node.TypeDisc, node.TypeGlyph, node.TypeGlyph, node.TypeGlyph, node.TypeGlyph, node.TypeGlyph,
	}

	for i, nt := range data {
		if want, got := nt, head.Type(); want != got {
			t.Errorf("head.Type() = %d, want %d (pos %d)", got, want, i)
		}
		head = head.Next()
	}
}

// A word that spans two runs with different scales gets a hyphen in the
// scale of the glyph before the break, the one the hyphen follows on the
// line. A kern between the two glyphs does not count as the glyph.
func TestHyphenTakesScaleOfGlyphBeforeBreak(t *testing.T) {
	for _, tc := range []struct{ first, second, want float64 }{
		{0.8, 0, 0.8},
		{0, 1.2, 0},
	} {
		var head, cur node.Node
		for i, r := range "computer" {
			n := node.NewGlyph()
			n.Hyphenate = true
			n.Codepoint = 123
			n.Components = string(r)
			n.Width = 5 * bag.Factor
			n.HorizontalScale = tc.first
			if i >= 3 {
				n.HorizontalScale = tc.second
			}
			head = node.InsertAfter(head, cur, n)
			cur = n
			if i == 2 {
				k := node.NewKern()
				k.Kern = bag.Factor
				head = node.InsertAfter(head, cur, k)
				cur = k
			}
		}
		var dummy bytes.Buffer
		doc := document.NewDocument(&dummy)
		l, err := doc.LoadPatternFile(filepath.Join("testdata", "hyph-en-us.pat.txt"), "dummylang")
		if err != nil {
			t.Fatal(err)
		}
		Hyphenate(head, l)
		var disc *node.Disc
		for n := head; n != nil; n = n.Next() {
			if d, ok := n.(*node.Disc); ok {
				disc = d
				break
			}
		}
		if disc == nil {
			t.Fatal("no hyphenation point in computer")
		}
		if g, ok := disc.Pre.(*node.Glyph); !ok || g.HorizontalScale != tc.want {
			t.Errorf("com|puter at %g|%g: hyphen %v, want scale %g", tc.first, tc.second, disc.Pre, tc.want)
		}
	}
}

// hyphenatedBy is what hyphenation's own minimums give for word, as the
// distances Lang.Hyphenate returns.
func hyphenatedBy(t *testing.T, patterns string, left, right int, word string) []int {
	t.Helper()
	hl, err := hyphenation.New(strings.NewReader(patterns))
	if err != nil {
		t.Fatal(err)
	}
	hl.Leftmin, hl.Rightmin = left, right
	points := hl.Hyphenate(word)
	for i := len(points) - 1; i > 0; i-- {
		points[i] -= points[i-1]
	}
	return points
}

var minimumWords = []string{"a", "an", "computer", "developers", "hyphenation", "extraordinary", "supercalifragilistic", "naïveté"}

func TestHyphenateBreaksAsThePatternsOwnMinimumsDid(t *testing.T) {
	for _, m := range []struct{ left, right int }{{-1, -1}, {0, 0}, {1, 1}, {2, 3}, {3, 2}, {4, 4}, {10, 10}} {
		l, err := GetLanguage("en")
		if err != nil {
			t.Fatal(err)
		}
		l.Lefthyphenmin, l.Righthyphenmin = m.left, m.right
		for _, word := range minimumWords {
			want := hyphenatedBy(t, patternData("en"), m.left, m.right, word)
			if got := l.Hyphenate(word); !slices.Equal(got, want) {
				t.Errorf("%q at minimums %d and %d: %v, want %v", word, m.left, m.right, got, want)
			}
		}
	}
}

func hyphenationPoints(l *lang.Lang, word string) []int {
	var points []int
	at := 0
	for _, step := range l.Hyphenate(word) {
		at += step
		points = append(points, at)
	}
	return points
}

// The minimums are exact: hy-phen is two characters before the hyphen.
func TestHyphenateMinimumsCountCharacters(t *testing.T) {
	l, err := GetLanguage("en")
	if err != nil {
		t.Fatal(err)
	}
	if got, want := hyphenationPoints(l, "hyphenation"), []int{2, 6, 7}; !slices.Equal(got, want) {
		t.Errorf("default minimums: %v, want %v", got, want)
	}
	l.Righthyphenmin = 4
	if got, want := hyphenationPoints(l, "hyphenation"), []int{2, 6, 7}; !slices.Equal(got, want) {
		t.Errorf("minimums 2, 4: %v, want %v", got, want)
	}
	l.Righthyphenmin = 5
	if got, want := hyphenationPoints(l, "hyphenation"), []int{2, 6}; !slices.Equal(got, want) {
		t.Errorf("minimums 2, 5: %v, want %v", got, want)
	}
}

func TestHyphenateWordMinimum(t *testing.T) {
	l, err := GetLanguage("en")
	if err != nil {
		t.Fatal(err)
	}
	l.Wordhyphenmin = 11
	if got := hyphenationPoints(l, "hyphenation"); len(got) == 0 {
		t.Errorf("a word of the minimum length has no points")
	}
	l.Wordhyphenmin = 12
	if got := hyphenationPoints(l, "hyphenation"); len(got) != 0 {
		t.Errorf("a shorter word has the points %v", got)
	}
}

// Nonspacing marks and punctuation take no part in the counts.
func TestHyphenateMinimumsSkipMarksAndPunctuation(t *testing.T) {
	l, err := GetLanguage("en")
	if err != nil {
		t.Fatal(err)
	}
	l.Lefthyphenmin, l.Righthyphenmin = 2, 2
	l.Wordhyphenmin = 11
	marked := "hyphenatio\u0301n"
	if got := hyphenationPoints(l, marked); len(got) == 0 {
		t.Errorf("the word has no points")
	}
	l.Wordhyphenmin = 12
	if got := hyphenationPoints(l, marked); len(got) != 0 {
		t.Errorf("the mark counted: %v", got)
	}
}

// Two documents' languages share their patterns, and each hyphenates by its
// own minimums even while the other does.
func TestTwoLanguagesHyphenateAtOnceByTheirOwnMinimums(t *testing.T) {
	var langs [2]*lang.Lang
	for i, m := range []int{1, 5} {
		l, err := GetLanguage("en")
		if err != nil {
			t.Fatal(err)
		}
		l.Lefthyphenmin, l.Righthyphenmin = m, m
		langs[i] = l
	}
	var wants [2][][]int
	for i, m := range []int{1, 5} {
		for _, word := range minimumWords {
			wants[i] = append(wants[i], hyphenatedBy(t, patternData("en"), m, m, word))
		}
	}
	var wg sync.WaitGroup
	for i := range langs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 200 {
				for k, word := range minimumWords {
					if got := langs[i].Hyphenate(word); !slices.Equal(got, wants[i][k]) {
						t.Errorf("%q at minimums %d: %v, want %v", word, langs[i].Lefthyphenmin, got, wants[i][k])
						return
					}
				}
			}
		}()
	}
	wg.Wait()
}

func TestGetLanguageParsesEachPatternSetOnce(t *testing.T) {
	for _, tag := range []string{"en", "de_DE", "made-up-tag"} {
		if _, err := GetLanguage(tag); err != nil {
			t.Fatal(err)
		}
		if allocs := testing.AllocsPerRun(10, func() { _, _ = GetLanguage(tag) }); allocs > 10 {
			t.Errorf("GetLanguage(%q) again made %.0f allocations, want at most 10: its patterns were parsed again", tag, allocs)
		}
	}
}

// A language from GetLanguage hyphenates with a word cache of its own, so the
// words one document hyphenates are not kept for every later one.
func TestEachLanguageKeepsAWordCacheOfItsOwn(t *testing.T) {
	const word = "hyphenation"
	warm, err := GetLanguage("en")
	if err != nil {
		t.Fatal(err)
	}
	warm.Hyphenate(word)
	cached := testing.AllocsPerRun(10, func() { warm.Hyphenate(word) })
	getting := testing.AllocsPerRun(10, func() { _, _ = GetLanguage("en") })
	fresh := testing.AllocsPerRun(10, func() {
		l, _ := GetLanguage("en")
		l.Hyphenate(word)
	})
	if fresh-getting <= cached {
		t.Errorf("a new language hyphenated %q with %.0f allocations, as a language that had hyphenated it already does (%.0f): it found the word in another's cache", word, fresh-getting, cached)
	}
}

// hyphenatedGlyphs hyphenates a word whose glyphs set the given characters,
// several for a ligature, and writes it back with a ligature in brackets
// and a hyphenation point as "-".
func hyphenatedGlyphs(t *testing.T, l *lang.Lang, glyphs []string) string {
	t.Helper()
	var head, cur node.Node
	for _, c := range glyphs {
		g := node.NewGlyph()
		g.Hyphenate = true
		g.Components = c
		g.Width = 5 * bag.Factor
		head = node.InsertAfter(head, cur, g)
		cur = g
	}
	Hyphenate(head, l)
	var b strings.Builder
	for n := head; n != nil; n = n.Next() {
		switch v := n.(type) {
		case *node.Glyph:
			if utf8.RuneCountInString(v.Components) > 1 {
				b.WriteString("[" + v.Components + "]")
			} else {
				b.WriteString(v.Components)
			}
		case *node.Disc:
			b.WriteString("-")
		}
	}
	return b.String()
}

// splitLigatures splits a word into one glyph per character, except for the
// ligatures in brackets.
func splitLigatures(word string) []string {
	var glyphs []string
	for len(word) > 0 {
		if word[0] == '[' {
			end := strings.IndexByte(word, ']')
			glyphs = append(glyphs, word[1:end])
			word = word[end+1:]
			continue
		}
		r, size := utf8.DecodeRuneInString(word)
		glyphs = append(glyphs, string(r))
		word = word[size:]
	}
	return glyphs
}

// A hyphenation point after a ligature counts the ligature's characters, so
// it does not move to the right with every ligature before it (bag#89). A
// point inside a ligature is left out when the glyphs have no font to shape
// its parts with.
func TestHyphenateAfterLigature(t *testing.T) {
	l, err := GetLanguage("de")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ word, want string }{
		{"Schi[fff]ahrt", "Schi[fff]ahrt"},
		{"Schi[ff]fahrt", "Schi[ff]-fahrt"},
		{"beschä[ft]igt", "be-schä[ft]igt"},
		{"Donaudampfschi[fff]ahrtsgesellscha[ft]", "Do-nau-dampf-schi[fff]ahrts-ge-sell-scha[ft]"},
		{"Donaudampfschi[ff]fahrtsgesellscha[ft]", "Do-nau-dampf-schi[ff]-fahrts-ge-sell-scha[ft]"},
	} {
		if got := hyphenatedGlyphs(t, l, splitLigatures(tc.word)); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.word, got, tc.want)
		}
	}
}

// shapedWord sets word in TeX Gyre Heros, which has ff, fi, fl and ffi
// ligatures, as glyph nodes that may be hyphenated.
func shapedWord(t *testing.T, word string) (node.Node, *font.Font) {
	t.Helper()
	fe, err := NewForWriter(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	face, err := fe.Doc.LoadFace("../../../testdata/fonts/texgyreheros-regular.otf", 0)
	if err != nil {
		t.Fatal(err)
	}
	fnt := font.NewFont(face, 10*bag.Factor)
	var head, cur node.Node
	for _, a := range fnt.Shape(word, nil) {
		g := node.NewGlyph()
		g.Font = fnt
		g.Hyphenate = true
		g.Codepoint = a.Codepoint
		g.Components = a.Components
		g.Width = a.Advance
		head = node.InsertAfter(head, cur, g)
		cur = g
		if a.Kernafter != 0 {
			k := node.NewKern()
			k.Kern = a.Kernafter
			head = node.InsertAfter(head, cur, k)
			cur = k
		}
	}
	// The word does not start the list, as in a paragraph after its indent.
	start := node.NewGlue()
	head = node.InsertBefore(head, head, start)
	return head, fnt
}

// glyphString writes a glyph, a ligature in brackets.
func glyphString(g *node.Glyph) string {
	if utf8.RuneCountInString(g.Components) > 1 {
		return "[" + g.Components + "]"
	}
	return g.Components
}

// glyphText writes the glyphs of a list.
func glyphText(n node.Node) string {
	var b strings.Builder
	for ; n != nil; n = n.Next() {
		if g, ok := n.(*node.Glyph); ok {
			b.WriteString(glyphString(g))
		}
	}
	return b.String()
}

// A hyphenation point inside a ligature gets a Disc that sets the ligature
// apart if the word breaks there: the line ends with the characters before
// the point and a hyphen, the next starts with the rest, shaped anew, and a
// break drops the ligature (bag#90). Any other point gets a Disc that
// replaces the glyph before it, {e-|} (bag#109), and right after a ligature
// that a Disc sets apart a plain hyphen.
func TestHyphenateInsideLigature(t *testing.T) {
	l, err := GetLanguage("de")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ word, want string }{
		{"Auflage", "Au{f-|l}[fl]age"},
		{"Kaffeefilter", "Ka{f-|f}[ff]e{e-|}e[fi]{l-|}lter"},
		{"offiziell", "o{f-|[fi]}[ffi]-z{i-|}iell"},
		{"Schifffahrt", "Schi{[ff]-|}[ff]fahrt"},
	} {
		head, _ := shapedWord(t, tc.word)
		Hyphenate(head, l)
		var b strings.Builder
		for n := head; n != nil; n = n.Next() {
			switch v := n.(type) {
			case *node.Glyph:
				b.WriteString(glyphString(v))
			case *node.Disc:
				if v.ReplaceCount == 0 {
					b.WriteString("-")
				} else {
					b.WriteString("{" + glyphText(v.Pre) + "|" + glyphText(v.Post) + "}")
				}
			}
		}
		if got := strings.ReplaceAll(b.String(), "‐", "-"); got != tc.want {
			t.Errorf("%s: got %s, want %s", tc.word, got, tc.want)
		}
	}
}

// A paragraph that breaks inside the fl ligature of Auflage ends its first
// line with Auf- and starts the next with l, and neither line has the
// ligature (bag#90).
func TestLinebreakInsideLigature(t *testing.T) {
	l, err := GetLanguage("de")
	if err != nil {
		t.Fatal(err)
	}
	head, fnt := shapedWord(t, "Auflage")
	Hyphenate(head, l)
	node.AppendLineEndAfter(head, node.Tail(head))
	width := func(s string) (w bag.ScaledPoint) {
		for _, a := range fnt.Shape(s, nil) {
			w += a.Advance + a.Kernafter
		}
		return w
	}
	s := node.NewLinebreakSettings()
	s.HSize = max(width("Auf")+fnt.Hyphenchar.Advance, width("lage")) + bag.Factor/10
	s.LineHeight = 12 * bag.Factor
	s.LineEndGlue.Stretch = bag.Factor
	s.LineEndGlue.StretchOrder = node.StretchFil
	vl, _ := node.Linebreak(head, s)
	var lines []string
	for n := vl.List; n != nil; n = n.Next() {
		if hl, ok := n.(*node.HList); ok {
			lines = append(lines, strings.ReplaceAll(glyphText(hl.List), "‐", "-"))
		}
	}
	if got, want := strings.Join(lines, "|"), "Auf-|lage"; got != want {
		t.Errorf("lines %q, want %q", got, want)
	}
}

// discParts writes the Pre and Post of the first Disc that replaces a
// ligature: glyphs, a ligature in brackets, and a kern as +.
func discParts(head node.Node) (pre, post string, d *node.Disc) {
	parts := func(n node.Node) string {
		var b strings.Builder
		for ; n != nil; n = n.Next() {
			switch v := n.(type) {
			case *node.Glyph:
				b.WriteString(strings.ReplaceAll(glyphString(v), "‐", "-"))
			case *node.Kern:
				b.WriteString("+")
			}
		}
		return b.String()
	}
	for n := head; n != nil; n = n.Next() {
		if d, ok := n.(*node.Disc); ok && d.ReplaceCount > 0 {
			return parts(d.Pre), parts(d.Post), d
		}
	}
	return "", "", nil
}

// The parts of a ligature are shaped with the features of its run: without
// liga the rest of Au[ffi]ndung after Auf- is f and i, not the fi ligature.
func TestSplitLigatureUsesItsFeatures(t *testing.T) {
	l, err := GetLanguage("de")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		features, wantPost string
	}{
		{"", "[fi]"},
		{"-liga", "fi"},
	} {
		head, _ := shapedWord(t, "Auffindung")
		for n := head; n != nil; n = n.Next() {
			if g, ok := n.(*node.Glyph); ok {
				g.Shaping = &font.Shaping{Features: parseOpenTypeFeatures(tc.features)}
			}
		}
		Hyphenate(head, l)
		pre, post, d := discParts(head)
		if d == nil {
			t.Fatalf("%q: no Disc in Au[ffi]ndung", tc.features)
		}
		if pre != "f-" || post != tc.wantPost {
			t.Errorf("%q: Pre %s, Post %s, want f- and %s", tc.features, pre, post, tc.wantPost)
		}
	}
}

// A ligature from Mknodes is set apart the way its run was shaped: Pre and
// Post have the run's letter spacing between their glyphs and before the
// hyphen, and their glyphs share the run's shaping.
func TestSplitLigatureShapesLikeItsRun(t *testing.T) {
	l, err := GetLanguage("de")
	if err != nil {
		t.Fatal(err)
	}
	fe, ff := lineModelDocument(t)
	te := NewText()
	te.Settings[SettingFontFamily] = ff
	te.Settings[SettingSize] = bag.MustSP("10pt")
	te.Settings[SettingLetterSpacing] = bag.MustSP("1pt")
	te.Settings[SettingOpenTypeFeature] = "-kern"
	te.Items = append(te.Items, "Auffindung")
	head, _, err := fe.Mknodes(te)
	if err != nil {
		t.Fatal(err)
	}
	Hyphenate(head, l)
	pre, post, d := discParts(head)
	if d == nil {
		t.Fatal("no Disc in Au[ffi]ndung")
	}
	if pre != "f+-" || post != "[fi]" {
		t.Errorf("Pre %s, Post %s, want f+- and [fi]", pre, post)
	}
	lig := d.Next().(*node.Glyph)
	if sh := d.Pre.(*node.Glyph).Shaping; sh == nil || sh != lig.Shaping || sh.LetterSpacing != bag.MustSP("1pt") {
		t.Errorf("Pre has shaping %+v, want the ligature's %+v", sh, lig.Shaping)
	}
}

// Language tags come as BCP 47 ("it-IT"), as POSIX ("it_IT") and in any case.
// Each must reach the pattern set of its language: before, the hyphen form
// found none and gave a hyphenator that never hyphenates, without a word.
func TestLanguageTagsFindTheirPatterns(t *testing.T) {
	for tag, want := range map[string]string{
		"it": "it", "it-IT": "it", "it_IT": "it", "IT-it": "it", "It": "it",
		"en": "en", "en-US": "en-us", "en_us": "en-us", "en-GB": "en-gb", "en-AU": "en",
		"de-AT": "de", "pt-BR": "pt", "nb-NO": "nb", "de-DE-1996": "de",
	} {
		if got, ok := patternSet(tag); !ok || got != want {
			t.Errorf("patternSet(%q) = %q, %v; want %q", tag, got, ok, want)
		}
		if !IsHyphenationSupported(tag) {
			t.Errorf("IsHyphenationSupported(%q) = false", tag)
		}
	}
	for _, tag := range []string{"", "xx", "xx-YY", "-", "_it", "zh-Hans"} {
		if got, ok := patternSet(tag); ok {
			t.Errorf("patternSet(%q) = %q; want no patterns", tag, got)
		}
		if IsHyphenationSupported(tag) {
			t.Errorf("IsHyphenationSupported(%q) = true", tag)
		}
	}
}

func TestRegionalTagHyphenatesLikeItsLanguage(t *testing.T) {
	const word = "nazionalizzazione"
	plain, err := GetLanguage("it")
	if err != nil {
		t.Fatal(err)
	}
	want := plain.Hyphenate(word)
	if len(want) == 0 {
		t.Fatal("the Italian patterns find no break in the test word")
	}
	for _, tag := range []string{"it-IT", "it_IT", "IT-it"} {
		l, err := GetLanguage(tag)
		if err != nil {
			t.Fatal(err)
		}
		if got := l.Hyphenate(word); !slices.Equal(got, want) {
			t.Errorf("GetLanguage(%q).Hyphenate = %v, want %v", tag, got, want)
		}
	}
	if l, err := GetLanguage("xx-YY"); err != nil || len(l.Hyphenate(word)) != 0 {
		t.Errorf("an unknown language must give a hyphenator that never breaks, got %v, %v", l, err)
	}
}

// A debug dump of a structure it does not know says so; it used to panic.
func TestDebugTextDoesNotPanicOnUnknownItems(t *testing.T) {
	ts := NewText()
	ts.Items = []any{"a", 42}
	out := DebugText(ts)
	if !strings.Contains(out, "unknown item type int") {
		t.Fatalf("no reason in the dump:\n%s", out)
	}
}

// Every pattern file has a licence file and a row in the index, and the
// reverse: a set without a stated origin must not slip in.
func TestPatternFilesAndLicences(t *testing.T) {
	index, err := os.ReadFile("../../../patterns/README.md")
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../../../patterns/*.txt")
	if err != nil || len(files) < 40 {
		t.Fatalf("pattern files: %d, %v", len(files), err)
	}
	for _, f := range files {
		tag := strings.TrimSuffix(filepath.Base(f), ".txt")
		if !validTag(tag) {
			t.Errorf("%s: %q is not a valid tag", f, tag)
		}
		if _, err := os.Stat("../../../patterns/LICENSE-" + tag + ".md"); err != nil {
			t.Errorf("%s has no licence file: %v", f, err)
		}
		if !strings.Contains(string(index), "| [`"+tag+"`](LICENSE-"+tag+".md) |") {
			t.Errorf("%s has no row in patterns/README.md", f)
		}
	}
	lic, _ := filepath.Glob("../../../patterns/LICENSE-*.md")
	if len(lic) != len(files) {
		t.Errorf("%d licence files for %d pattern files", len(lic), len(files))
	}
}

// useExternalDir names dir as a pattern directory for the test.
func useExternalDir(t *testing.T, dir string) {
	t.Helper()
	patternDirsMu.Lock()
	saved := patternDirs
	patternDirs = nil
	patternDirsMu.Unlock()
	t.Cleanup(func() {
		patternDirsMu.Lock()
		patternDirs = saved
		patternDirsMu.Unlock()
		resetSharedLangs()
	})
	AddPatternDir(dir)
}

// With no pattern directory a language has no patterns, with one the file is
// read, and the tag finds its file by its language.
func TestPatternDirectory(t *testing.T) {
	useExternalDir(t, t.TempDir())
	if IsHyphenationSupported("cs") {
		t.Fatal("Czech is supported without its file")
	}
	l, err := GetLanguage("cs")
	if err != nil {
		t.Fatal(err)
	}
	if got := l.Hyphenate("abcabc"); len(got) != 0 {
		t.Errorf("no-op language hyphenates: %v", got)
	}

	dir := t.TempDir()
	for _, f := range []string{"cs.txt", "en-us.txt"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("a1b\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	useExternalDir(t, dir)
	for tag, want := range map[string]bool{"cs": true, "cs-CZ": true, "CS_cz": true, "en-US": true, "en": false, "hu": false} {
		if got := IsHyphenationSupported(tag); got != want {
			t.Errorf("IsHyphenationSupported(%q) = %t, want %t", tag, got, want)
		}
	}
	l, err = GetLanguage("cs-CZ")
	if err != nil {
		t.Fatal(err)
	}
	l.Lefthyphenmin, l.Righthyphenmin = 1, 1
	if got := l.Hyphenate("cabcabc"); len(got) == 0 {
		t.Error("the patterns of the directory are not used")
	}
}

// The tag of a document never names a path: a file outside the directory is
// not read, whatever the tag says.
func TestPatternTagCannotEscapeDirectory(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "patterns")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "secret.txt"), []byte("a1b\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	useExternalDir(t, dir)
	for _, tag := range []string{"../secret", "..", "a/../../secret", "/etc/passwd", "a\\b", "-", "a--b", "a-", "", "x\x00"} {
		if IsHyphenationSupported(tag) {
			t.Errorf("tag %q found patterns", tag)
		}
		if patternData(tag) != "" {
			t.Errorf("patternData(%q) read a file", tag)
		}
	}
}

// The patterns of the repository's patterns/ directory, for the tests of
// this package that hyphenate.
func TestMain(m *testing.M) {
	AddPatternDir("../../../patterns")
	os.Exit(m.Run())
}
