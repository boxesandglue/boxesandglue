package inline

import (
	"strings"
	"unicode"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// maxTarget bounds the target of a macro and the length of a role list.
const maxTarget = 2048

// builtin are the attributes that every document has (M-11).
var builtin = map[string]string{
	"empty": "", "sp": " ", "nbsp": "\u00a0", "zwsp": "\u200b", "wj": "\u2060",
	"apos": "'", "quot": "\"", "lsquo": "‘", "rsquo": "’", "ldquo": "“", "rdquo": "”",
	"deg": "°", "plus": "+", "brvbar": "¦", "vbar": "|", "amp": "&", "lt": "<", "gt": ">",
	"startsb": "[", "endsb": "]", "caret": "^", "asterisk": "*", "tilde": "~",
	"backslash": "\\", "two-colons": "::", "two-semicolons": ";;", "cpp": "C++", "pp": "++",
}

// macroNames lists the inline macros and the URL schemes, longest first where
// one name ends another.
var macroNames = []string{
	"footnoteref", "footnote", "indexterm2", "indexterm", "latexmath", "asciimath",
	"mailto", "anchor", "kbd", "btn", "menu", "https", "image", "xref", "link", "http", "file", "pass", "stem", "ftp", "irc",
}

// charge takes n from the work budget; false means it is spent.
func (sc *scan) charge(n, from, hi int) bool {
	if sc.budget -= n; sc.budget < 0 {
		if !sc.exhausted {
			sc.exhausted = true
			sc.diag(from, hi, "inline.work", "the text is too hard to read: the rest is literal")
		}
		return false
	}
	return true
}

// find returns the offset of sub in s[from:hi], or -1; the search is charged.
func (sc *scan) find(sub string, from, hi int) int {
	if from > hi || !sc.charge(1, from, hi) {
		return -1
	}
	k := strings.Index(sc.s[from:hi], sub)
	if k < 0 {
		sc.charge(hi-from, from, hi)
		return -1
	}
	sc.charge(k, from, hi)
	return from + k
}

// closeBracket returns the offset of the first "]" that no backslash
// escapes in s[from:hi], or -1.
func (sc *scan) closeBracket(from, hi int) int {
	s := sc.s
	for j := from; j < hi; j++ {
		if !sc.charge(1, from, hi) {
			return -1
		}
		switch s[j] {
		case '\\':
			if j+1 < hi && s[j+1] == ']' {
				j++
			}
		case ']':
			return j
		}
	}
	return -1
}

func unescapeBracket(v string) string { return strings.ReplaceAll(v, `\]`, "]") }

// runBody reads the text of a macro as inline text, one level deeper.
func (sc *scan) runBody(lo, hi, depth int) ast.Inlines {
	sc.inMacro++
	defer func() { sc.inMacro-- }()
	return sc.run(lo, hi, depth+1)
}

func validRefName(name string) bool {
	if name == "" {
		return false
	}
	for n, r := range name {
		if r != '_' && !asciiAlnum(r) && (n == 0 || r != '-') {
			return false
		}
	}
	return true
}

// lookup finds an attribute: the document's first, then the built-in ones.
func (sc *scan) lookup(name string) (string, bool) {
	if sc.p.attrs != nil {
		if v, ok := sc.p.attrs.Get(strings.ToLower(name)); ok {
			return v, true
		}
	}
	v, ok := builtin[strings.ToLower(name)]
	return v, ok
}

// expand replaces {name} in a macro target, within the expansion limit.
func (sc *scan) expand(t string) string {
	if !strings.Contains(t, "{") {
		return t
	}
	var sb strings.Builder
	for i := 0; i < len(t); {
		if t[i] == '{' {
			if k := strings.IndexByte(t[i:], '}'); k > 1 && validRefName(t[i+1:i+k]) {
				if v, ok := sc.lookup(t[i+1 : i+k]); ok && sc.p.expanded+len(v) <= sc.p.o.MaxExpanded {
					sc.p.expanded += len(v)
					sb.WriteString(v)
					i += k + 1
					continue
				}
			}
		}
		sb.WriteByte(t[i])
		i++
	}
	return sb.String()
}

// splitList splits an attribute list at commas outside double quotes.
func splitList(body string) []string {
	var out []string
	var cur strings.Builder
	quoted := false
	for i := 0; i < len(body); i++ {
		switch c := body[i]; {
		case c == '"':
			quoted = !quoted
		case c == ',' && !quoted:
			out = append(out, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	return append(out, strings.TrimSpace(cur.String()))
}

// trimName removes the macro name at the end of the buffered text, if it is
// there and starts a word, and returns it.
func (sc *scan) trimName(b *builder, i int) (string, int) {
	for _, n := range macroNames {
		if len(b.buf) >= len(n) && b.to == i && strings.HasSuffix(string(b.buf), n) {
			start := i - len(n)
			if p := sc.prev(start); p < 128 && (unicode.IsLetter(p) || unicode.IsDigit(p)) {
				continue
			}
			b.buf = b.buf[:len(b.buf)-len(n)]
			b.to = start
			return n, start
		}
	}
	return "", i
}

// colon handles ":" after a macro name or a URL scheme.
func (sc *scan) colon(b *builder, i, hi, depth int) int {
	s := sc.s
	if i+1 < hi && s[i+1] != ':' {
		if name, start := sc.trimName(b, i); name != "" {
			if end, n := sc.macro(name, start, i, hi, depth); n != nil {
				b.node(n)
				return end
			}
			b.add(name, start, i)
		}
	}
	b.add(":", i, i+1)
	return i + 1
}

// macro reads the macro name:... that starts at start; the colon is at i.
func (sc *scan) macro(name string, start, i, hi, depth int) (int, ast.Inline) {
	s := sc.s
	switch name {
	case "http", "https", "ftp", "irc", "file":
		if !strings.HasPrefix(s[i:hi], "://") {
			return 0, nil
		}
		return sc.url(name, start, i, hi, depth)
	case "mailto":
		return sc.url(name, start, i, hi, depth)
	}
	// name:target[body]
	k := i + 1
	for k < hi && k-i <= maxTarget && s[k] != '[' && s[k] != ']' && s[k] > ' ' {
		k++
	}
	if k >= hi || s[k] != '[' || !sc.charge(k-i, i, hi) {
		return 0, nil
	}
	target := sc.expand(s[i+1 : k])
	j := sc.closeBracket(k+1, hi)
	if j < 0 {
		return 0, nil
	}
	body := s[k+1 : j]
	sp := sc.span(start, j+1)
	end := j + 1
	switch name {
	case "link":
		if target == "" {
			return 0, nil
		}
		return end, sc.linkNode(sp, target, k+1, j, depth)
	case "xref":
		if target == "" {
			return 0, nil
		}
		return end, &ast.Xref{Span: sp, Target: target, Content: sc.runBody(k+1, j, depth)}
	case "anchor":
		if !validID(target) {
			return 0, nil
		}
		return end, &ast.Anchor{Span: sp, ID: target, Reftext: strings.TrimSpace(unescapeBracket(body))}
	case "image":
		if target == "" {
			return 0, nil
		}
		return end, imageNode(sp, target, unescapeBracket(body))
	case "footnote", "footnoteref":
		f := &ast.Footnote{Span: sp, ID: target}
		lo := k + 1
		if target == "" && name == "footnoteref" {
			if c := strings.IndexByte(body, ','); c > 0 {
				f.ID, lo = strings.TrimSpace(body[:c]), k+1+c+1
			}
		}
		if lo < j {
			f.Content = sc.runBody(lo, j, depth)
		}
		return end, f
	case "indexterm", "indexterm2":
		if target != "" {
			return 0, nil
		}
		terms := splitTerms(unescapeBracket(body))
		if len(terms) == 0 || (name == "indexterm2" && len(terms) != 1) {
			return 0, nil
		}
		return end, &ast.IndexTerm{Span: sp, Terms: terms, Visible: name == "indexterm2"}
	case "kbd", "btn", "menu":
		if _, ok := sc.lookup("experimental"); !ok {
			return 0, nil
		}
		return end, uiNode(sp, name, target, unescapeBracket(body))
	case "pass":
		return end, &ast.Passthrough{Span: sp, Value: unescapeBracket(body), Subs: target}
	case "stem", "latexmath", "asciimath":
		if target != "" {
			return 0, nil
		}
		n := name
		if n == "stem" {
			n = ""
		}
		return end, &ast.Stem{Span: sp, Notation: n, Value: unescapeBracket(body)}
	}
	return 0, nil
}

func validID(id string) bool {
	if id == "" {
		return false
	}
	for n, r := range id {
		switch {
		case r == '_' || r == ':' || (r < 128 && unicode.IsLetter(r)):
		case n > 0 && (r == '-' || r == '.' || (r < 128 && unicode.IsDigit(r))):
		default:
			return false
		}
	}
	return true
}

func splitTerms(body string) []string {
	var out []string
	for _, t := range strings.Split(body, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// linkNode makes a link whose text is s[lo:hi]; a final "^" opens a window.
func (sc *scan) linkNode(sp ast.Span, target string, lo, hi, depth int) *ast.Link {
	l := &ast.Link{Span: sp, Target: target}
	if hi > lo && sc.s[hi-1] == '^' && (hi-1 == lo || sc.s[hi-2] != '\\') {
		l.Attributes = map[string]string{"window": "_blank"}
		hi--
	}
	if hi > lo {
		l.Content = sc.runBody(lo, hi, depth)
	}
	return l
}

// url reads a link to a URL or an address: scheme://... or mailto:...
func (sc *scan) url(scheme string, start, i, hi, depth int) (int, ast.Inline) {
	s := sc.s
	k := i + 1
	for k < hi && k-i <= maxTarget && s[k] > ' ' && s[k] != '[' && s[k] != ']' && s[k] != '<' && s[k] != '>' {
		k++
	}
	if !sc.charge(k-i, i, hi) {
		return 0, nil
	}
	if k < hi && s[k] == '[' {
		if j := sc.closeBracket(k+1, hi); j >= 0 && k > i+1 {
			target := sc.expand(s[start:k])
			l := sc.linkNode(sc.span(start, j+1), target, k+1, j, depth)
			if scheme == "mailto" && len(l.Content) == 0 {
				l.Content = ast.Inlines{&ast.Text{Span: sc.span(i+1, k), Value: s[i+1 : k]}}
			}
			return j + 1, l
		}
	}
	for k > i+1 && strings.IndexByte(".,;:!?)'\"", s[k-1]) >= 0 {
		k--
	}
	rest := k - (i + 1)
	if scheme != "mailto" {
		rest = k - (i + 3)
	}
	if rest <= 0 {
		return 0, nil
	}
	l := &ast.Link{Span: sc.span(start, k), Target: s[start:k]}
	if scheme == "mailto" {
		l.Content = ast.Inlines{&ast.Text{Span: sc.span(i+1, k), Value: s[i+1 : k]}}
	}
	return k, l
}

func isLocal(c byte) bool {
	return c < 128 && (unicode.IsLetter(rune(c)) || unicode.IsDigit(rune(c)) || strings.IndexByte("._%+-", c) >= 0)
}

// email handles "@" in a plain address.
func (sc *scan) email(b *builder, i, hi int) int {
	s := sc.s
	n := 0
	for n < len(b.buf) && n < 255 && b.to == i && isLocal(b.buf[len(b.buf)-1-n]) {
		n++
	}
	local := string(b.buf[len(b.buf)-n:])
	for local != "" && !asciiAlnum(rune(local[0])) {
		local = local[1:]
	}
	k := i + 1
	for k < hi && k-i <= 255 && (isLocal(s[k]) && s[k] != '_' && s[k] != '%' && s[k] != '+') {
		k++
	}
	for k > i+1 && (s[k-1] == '.' || s[k-1] == '-') {
		k--
	}
	domain := s[i+1 : k]
	dot := strings.LastIndexByte(domain, '.')
	if b.to != i || local == "" || dot < 1 || len(domain)-dot-1 < 2 || !sc.charge(k-i, i, hi) {
		b.add("@", i, i+1)
		return i + 1
	}
	for _, c := range domain[dot+1:] {
		if c >= 128 || !unicode.IsLetter(c) {
			b.add("@", i, i+1)
			return i + 1
		}
	}
	start := i - len(local)
	b.buf = b.buf[:len(b.buf)-len(local)]
	b.to = start
	addr := local + "@" + domain
	b.node(&ast.Link{Span: sc.span(start, k), Target: "mailto:" + addr,
		Content: ast.Inlines{&ast.Text{Span: sc.span(start, k), Value: addr}}})
	return k
}

// imageNode reads image:target[alt,width,height,key=value].
func imageNode(sp ast.Span, target, body string) *ast.Image {
	im := &ast.Image{Span: sp, Target: target}
	pos := 0
	for _, item := range splitList(body) {
		key, val, named := strings.Cut(item, "=")
		key = strings.TrimSpace(key)
		if named && validRefName(key) {
			if im.Attributes == nil {
				im.Attributes = map[string]string{}
			}
			im.Attributes[key] = strings.TrimSpace(val)
			continue
		}
		switch pos {
		case 0:
			im.Alt = item
		case 1, 2:
			if item != "" {
				if im.Attributes == nil {
					im.Attributes = map[string]string{}
				}
				im.Attributes[[]string{"", "width", "height"}[pos]] = item
			}
		}
		pos++
	}
	if im.Alt == "" {
		base := target
		if k := strings.LastIndexAny(base, "/\\"); k >= 0 {
			base = base[k+1:]
		}
		if k := strings.LastIndexByte(base, '.'); k > 0 {
			base = base[:k]
		}
		im.Alt = strings.NewReplacer("-", " ", "_", " ").Replace(base)
	}
	return im
}

// bracket handles "[": an anchor [[id]] or a role list before a quote.
func (sc *scan) bracket(b *builder, i, hi, depth int) int {
	s := sc.s
	if i+1 < hi && s[i+1] == '[' {
		if j := sc.find("]]", i+2, min(hi, i+2+maxTarget)); j >= 0 {
			id, ref, _ := strings.Cut(s[i+2:j], ",")
			if id = strings.TrimSpace(id); validID(id) {
				b.node(&ast.Anchor{Span: sc.span(i, j+2), ID: id, Reftext: strings.TrimSpace(ref)})
				return j + 2
			}
		}
	} else if j := sc.find("]", i+1, min(hi, i+1+maxTarget)); j > i+1 && j+1 < hi && strings.IndexByte("*_`#", s[j+1]) >= 0 {
		if r, ok := parseRoles(s[i+1 : j]); ok {
			if n, end, _ := sc.tryQuote(j+1, hi, depth, r, i); n != nil {
				b.node(n)
				return end
			}
		}
	}
	b.add("[", i, i+1)
	return i + 1
}

// parseRoles reads the roles of [.a.b], [role] or [#id.role].
func parseRoles(body string) ([]string, bool) {
	var roles []string
	for _, w := range strings.FieldsFunc(body, func(r rune) bool { return r == '.' || r == ' ' }) {
		switch {
		case strings.HasPrefix(w, "#"):
			w = w[1:]
			if k := strings.IndexByte(w, '#'); k >= 0 || w == "" {
				return nil, false
			}
		default:
			roles = append(roles, w)
		}
	}
	for _, r := range body {
		if r != '.' && r != ' ' && r != '#' && r != '-' && r != '_' && !asciiAlnum(r) {
			return nil, false
		}
	}
	return roles, true
}

// angle handles "<": a cross reference <<id,text>> or a replacement.
func (sc *scan) xref(b *builder, i, hi, depth int) (int, bool) {
	s := sc.s
	if i+2 >= hi || s[i+1] != '<' {
		return 0, false
	}
	j := sc.find(">>", i+2, min(hi, i+2+maxTarget))
	if j < 0 {
		return 0, false
	}
	target, text, hasText := strings.Cut(s[i+2:j], ",")
	if target = strings.TrimSpace(target); target == "" || strings.ContainsAny(target, "<>\n") {
		return 0, false
	}
	x := &ast.Xref{Span: sc.span(i, j+2), Target: target}
	if hasText {
		x.Content = sc.runBody(j-len(text), j, depth)
	}
	b.node(x)
	return j + 2, true
}

// index handles "((term))" and "(((a,b,c)))".
func (sc *scan) index(b *builder, i, hi int) (int, bool) {
	s := sc.s
	hidden := strings.HasPrefix(s[i:hi], "(((")
	open, shut := 2, "))"
	if hidden {
		open, shut = 3, ")))"
	}
	j := sc.find(shut, i+open, min(hi, i+open+maxTarget))
	if j < 0 {
		return 0, false
	}
	terms := splitTerms(s[i+open : j])
	if len(terms) == 0 || (!hidden && strings.Contains(s[i+open:j], ",")) {
		return 0, false
	}
	b.node(&ast.IndexTerm{Span: sc.span(i, j+open), Terms: terms, Visible: !hidden})
	return j + open, true
}

// script handles ^sup^ and ~sub~.
func (sc *scan) script(b *builder, i, hi, depth int) (int, bool) {
	s := sc.s
	c := s[i]
	k := i + 1
	for k < hi && s[k] != c && s[k] > ' ' && s[k] != '\\' {
		k++
	}
	if !sc.charge(k-i, i, hi) || k >= hi || s[k] != c || k == i+1 {
		return 0, false
	}
	content := sc.run(i+1, k, depth+1)
	if c == '^' {
		b.node(&ast.Superscript{Span: sc.span(i, k+1), Content: content})
	} else {
		b.node(&ast.Subscript{Span: sc.span(i, k+1), Content: content})
	}
	return k + 1, true
}

// raw handles +++text+++ and $$text$$.
func (sc *scan) raw(b *builder, i, hi int) (int, bool) {
	s := sc.s
	shut := "+++"
	if s[i] == '$' {
		shut = "$$"
	}
	if !strings.HasPrefix(s[i:hi], shut) {
		return 0, false
	}
	j := sc.find(shut, i+len(shut), hi)
	if j < 0 {
		return 0, false
	}
	b.node(&ast.Passthrough{Span: sc.span(i, j+len(shut)), Value: s[i+len(shut) : j]})
	return j + len(shut), true
}

// dash handles "--" (M-10).
func (sc *scan) dash(b *builder, i, hi int) (int, bool) {
	s := sc.s
	if i+1 >= hi || s[i+1] != '-' || (i+2 < hi && s[i+2] == '-') || (i > 0 && s[i-1] == '-') {
		return 0, false
	}
	p, n := sc.prev(i), sc.at(i+2)
	switch {
	case (i == 0 || p == ' ' || p == '\n') && (i+2 >= hi || n == ' ' || n == '\n'):
		end := i + 2
		if p == ' ' && b.to == i && len(b.buf) > 0 && b.buf[len(b.buf)-1] == ' ' {
			b.buf = b.buf[:len(b.buf)-1]
		}
		if i+2 < hi && n == ' ' {
			end++
		}
		b.add("\u2009—\u2009", i, end)
		return end, true
	case (unicode.IsLetter(p) || unicode.IsDigit(p)) && i+2 < hi && (unicode.IsLetter(n) || unicode.IsDigit(n)):
		b.add("—\u200b", i, i+2)
		return i + 2, true
	}
	return 0, false
}

func asciiAlnum(r rune) bool { return r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) }

// conformance: R-03 (the specification lists no rule for curved quotes).
// curly handles "`text`" and '`text`': curved quotes (F-4).
func (sc *scan) curly(b *builder, i, hi, depth int) (int, bool) {
	s := sc.s
	q := s[i]
	if i+2 >= hi || s[i+1] != '`' || isWord(sc.prev(i)) || unicode.IsSpace(sc.at(i+2)) {
		return 0, false
	}
	j := sc.find("`"+string(q), i+2, hi)
	for j >= 0 && (unicode.IsSpace(sc.prev(j)) || isWord(sc.at(j+2))) {
		j = sc.find("`"+string(q), j+1, hi)
	}
	if j < 0 {
		return 0, false
	}
	open, shut := "“", "”"
	if q == '\'' {
		open, shut = "‘", "’"
	}
	b.add(open, i, i+2)
	for _, n := range sc.run(i+2, j, depth+1) {
		b.node(n)
	}
	b.add(shut, j, j+2)
	return j + 2, true
}

// uiNode reads kbd:[Ctrl+T], btn:[OK] and menu:File[Save > Open].
func uiNode(sp ast.Span, name, target, body string) ast.Inline {
	u := &ast.UI{Span: sp, Name: name}
	switch name {
	case "kbd":
		for _, k := range strings.Split(body, "+") {
			if k = strings.TrimSpace(k); k != "" {
				u.Items = append(u.Items, k)
			}
		}
		if len(u.Items) == 0 && strings.TrimSpace(body) != "" { // a lone "+"
			u.Items = []string{strings.TrimSpace(body)}
		}
	case "btn":
		u.Items = []string{strings.TrimSpace(body)}
	default:
		u.Items = []string{target}
		for _, k := range strings.Split(body, ">") {
			if k = strings.TrimSpace(k); k != "" {
				u.Items = append(u.Items, k)
			}
		}
	}
	return u
}
