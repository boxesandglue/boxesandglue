// Package inline reads the inline text of a block into nodes
// (specification .specs/galley-inline.md): quotes, passthroughs, attribute
// references, a few replacements, escapes and the hard line break.
package inline

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// Default limits (threat T-03).
const (
	DefaultMaxExpanded = 16 << 20
	DefaultMaxDepth    = 16
	maxRefName         = 255
)

// Attributes is the attribute state used for {name} references.
type Attributes interface {
	Get(name string) (string, bool)
}

// Options configure a Parser. A zero limit means the default.
type Options struct {
	MaxExpanded int // bytes of attribute values inserted, in all
	MaxDepth    int // nesting of quotes
}

// Diagnostic is a problem found in the text.
type Diagnostic struct {
	Span    ast.Span
	Code    string
	Message string
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s: %s: %s", d.Span.Start, d.Code, d.Message)
}

// Parser reads inline text. It keeps the total of the attribute expansion
// across calls, so a document cannot multiply its size by references.
type Parser struct {
	attrs    Attributes
	o        Options
	expanded int
	warned   bool
}

// New returns a Parser; attrs may be nil.
func New(attrs Attributes, o Options) *Parser {
	if o.MaxExpanded <= 0 {
		o.MaxExpanded = DefaultMaxExpanded
	}
	if o.MaxDepth <= 0 {
		o.MaxDepth = DefaultMaxDepth
	}
	return &Parser{attrs: attrs, o: o}
}

type scan struct {
	p         *Parser
	s         string
	pos       func(int) ast.Position
	diags     []Diagnostic
	budget    int
	exhausted bool
	depthWarn bool
	inMacro   int
}

// Parse reads text. pos maps an offset of text to a source position; nil
// means one line starting at column 1.
func (p *Parser) Parse(text string, pos func(offset int) ast.Position) (ast.Inlines, []Diagnostic) {
	if pos == nil {
		pos = func(off int) ast.Position { return ast.Position{Line: 1, Col: 1 + off} }
	}
	sc := &scan{p: p, s: text, pos: pos, budget: 40*len(text) + 100_000}
	out := sc.run(0, len(text), 0)
	return out, sc.diags
}

func (sc *scan) span(from, to int) ast.Span {
	return ast.Span{Start: sc.pos(from), End: sc.pos(to)}
}

func (sc *scan) diag(from, to int, code, format string, args ...any) {
	sc.diags = append(sc.diags, Diagnostic{Span: sc.span(from, to), Code: code, Message: fmt.Sprintf(format, args...)})
}

// builder collects text and quote nodes of one level.
type builder struct {
	sc       *scan
	out      ast.Inlines
	buf      []byte
	from, to int
}

func (b *builder) add(text string, from, to int) {
	if len(b.buf) == 0 {
		b.from = from
	}
	b.buf = append(b.buf, text...)
	b.to = to
}

func (b *builder) flush() {
	if len(b.buf) > 0 {
		b.out = append(b.out, &ast.Text{Span: b.sc.span(b.from, b.to), Value: string(b.buf)})
		b.buf = b.buf[:0]
	}
}

func (b *builder) node(n ast.Inline) {
	b.flush()
	b.out = append(b.out, n)
}

const specials = "\\*_`+{(.-<='\n:@[#^~$\""

func isWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func (sc *scan) prev(i int) rune {
	if i <= 0 {
		return ' '
	}
	r, _ := utf8.DecodeLastRuneInString(sc.s[:i])
	return r
}

func (sc *scan) at(i int) rune {
	if i >= len(sc.s) {
		return ' '
	}
	r, _ := utf8.DecodeRuneInString(sc.s[i:])
	return r
}

// matchRepl returns the replacement for the text at the start of s.
func matchRepl(s string) (string, int) {
	for _, r := range [...][2]string{
		{"(C)", "©"}, {"(R)", "®"}, {"(TM)", "™"}, {"...", "…"},
		{"->", "→"}, {"=>", "⇒"}, {"<-", "←"}, {"<=", "⇐"},
	} {
		if strings.HasPrefix(s, r[0]) {
			return r[1], len(r[0])
		}
	}
	return "", 0
}

// replaceAll applies the replacements to a value that is not read as markup.
func replaceAll(v string) string {
	if !strings.ContainsAny(v, "(.-<='") {
		return v
	}
	var sb strings.Builder
	for i := 0; i < len(v); {
		if out, n := matchRepl(v[i:]); n > 0 {
			sb.WriteString(out)
			i += n
			continue
		}
		if v[i] == '\'' && i > 0 && i+1 < len(v) {
			a, _ := utf8.DecodeLastRuneInString(v[:i])
			b, _ := utf8.DecodeRuneInString(v[i+1:])
			if isWord(a) && isWord(b) && a != '_' && b != '_' {
				sb.WriteString("’")
				i++
				continue
			}
		}
		sb.WriteByte(v[i])
		i++
	}
	return sb.String()
}

func runOf(s string, i, hi int, c byte) int {
	n := 0
	for i+n < hi && s[i+n] == c {
		n++
	}
	return n
}

// run reads s[lo:hi] at the given nesting depth.
func (sc *scan) run(lo, hi, depth int) ast.Inlines {
	b := &builder{sc: sc}
	if depth > sc.p.o.MaxDepth {
		if !sc.depthWarn {
			sc.depthWarn = true
			sc.diag(lo, hi, "inline.depth", "quotes nested deeper than %d: the rest is literal", sc.p.o.MaxDepth)
		}
		b.add(sc.s[lo:hi], lo, hi)
		b.flush()
		return b.out
	}
	s := sc.s
	for i := lo; i < hi; {
		if sc.exhausted {
			b.add(s[i:hi], i, hi)
			break
		}
		k := strings.IndexAny(s[i:hi], specials)
		if k < 0 {
			b.add(s[i:hi], i, hi)
			break
		}
		if k > 0 {
			b.add(s[i:i+k], i, i+k)
			i += k
		}
		i = sc.special(b, i, hi, depth)
	}
	b.flush()
	return b.out
}

// special handles the special character at s[i] and returns the next offset.
func (sc *scan) special(b *builder, i, hi, depth int) int {
	s := sc.s
	switch c := s[i]; c {
	case '\\':
		return sc.escape(b, i, hi)
	case '*', '_', '`', '#':
		return sc.quote(b, i, hi, depth)
	case '+', '$':
		if end, ok := sc.raw(b, i, hi); ok {
			return end
		}
		if c == '+' {
			return sc.passthrough(b, i, hi)
		}
	case ':':
		return sc.colon(b, i, hi, depth)
	case '@':
		return sc.email(b, i, hi)
	case '[':
		return sc.bracket(b, i, hi, depth)
	case '^', '~':
		if end, ok := sc.script(b, i, hi, depth); ok {
			return end
		}
	case '<':
		if end, ok := sc.xref(b, i, hi, depth); ok {
			return end
		}
		return sc.replace(b, i, hi)
	case '(':
		if strings.HasPrefix(s[i:hi], "((") {
			if end, ok := sc.index(b, i, hi); ok {
				return end
			}
		}
		return sc.replace(b, i, hi)
	case '-':
		if end, ok := sc.dash(b, i, hi); ok {
			return end
		}
		return sc.replace(b, i, hi)
	case '{':
		return sc.reference(b, i, hi)
	case '\n':
		if i >= 2 && s[i-2:i] == " +" && len(b.buf) >= 2 && b.to == i && string(b.buf[len(b.buf)-2:]) == " +" {
			b.buf = b.buf[:len(b.buf)-2]
			b.to = i - 2
			b.node(&ast.LineBreak{Span: sc.span(i-2, i+1)})
			return i + 1
		}
	case '"', '\'':
		if end, ok := sc.curly(b, i, hi, depth); ok {
			return end
		}
		if c == '"' {
			break
		}
		if isWord(sc.prev(i)) && sc.prev(i) != '_' && isWord(sc.at(i+1)) && sc.at(i+1) != '_' {
			b.add("’", i, i+1)
			return i + 1
		}
	default:
		return sc.replace(b, i, hi)
	}
	b.add(s[i:i+1], i, i+1)
	return i + 1
}

// replace applies a replacement at i, or keeps the character.
func (sc *scan) replace(b *builder, i, hi int) int {
	if out, n := matchRepl(sc.s[i:hi]); n > 0 {
		b.add(out, i, i+n)
		return i + n
	}
	b.add(sc.s[i:i+1], i, i+1)
	return i + 1
}

// escape drops a backslash before a mark run, "{" or a replacement.
func (sc *scan) escape(b *builder, i, hi int) int {
	s := sc.s
	if i+1 >= hi {
		b.add("\\", i, i+1)
		return i + 1
	}
	if lit := sc.escapedMacro(i+1, hi); lit > 0 {
		b.add(s[i+1:i+1+lit], i, i+1+lit)
		return i + 1 + lit
	}
	switch n := s[i+1]; n {
	case ']':
		if sc.inMacro > 0 {
			b.add("]", i, i+2)
			return i + 2
		}
	case '*', '_', '`', '+', '#', '$':
		r := runOf(s, i+1, hi, n)
		b.add(s[i+1:i+1+r], i, i+1+r)
		return i + 1 + r
	case '{':
		b.add("{", i, i+2)
		return i + 2
	case '^', '~':
		b.add(s[i+1:i+2], i, i+2)
		return i + 2
	}
	if _, n := matchRepl(s[i+1 : hi]); n > 0 {
		b.add(s[i+1:i+1+n], i, i+1+n)
		return i + 1 + n
	}
	b.add("\\", i, i+1)
	return i + 1
}

// closer finds the end of a span opened at i with mark c, run marks long, in
// s[from:hi]. For a run of 1 the constrained rules apply. It returns -1 for
// none.
func (sc *scan) closer(c byte, run, from, hi int) int {
	s := sc.s
	for j := from; j < hi; j++ {
		if sc.budget--; sc.budget < 0 {
			if !sc.exhausted {
				sc.exhausted = true
				sc.diag(from, hi, "inline.work", "the text is too hard to read: the rest is literal")
			}
			return -1
		}
		switch {
		case s[j] == '\\':
			j++
		case s[j] != c:
		case run == 2:
			if j+1 < hi && s[j+1] == c && j > from-1 {
				return j
			}
		default:
			if !unicode.IsSpace(sc.prev(j)) && !isWord(sc.at(j+1)) && (j+1 >= len(s) || s[j+1] != c) {
				return j
			}
		}
	}
	return -1
}

// opens reports whether a constrained mark at i can open a span.
func (sc *scan) opens(i, hi int) bool {
	p := sc.prev(i)
	if isWord(p) || strings.ContainsRune("&;:}", p) {
		return false
	}
	return i+1 < hi && !unicode.IsSpace(sc.at(i+1))
}

func (sc *scan) quote(b *builder, i, hi, depth int) int {
	n, end, run := sc.tryQuote(i, hi, depth, nil, i)
	if n == nil {
		b.add(sc.s[i:i+run], i, i+run)
		return i + run
	}
	b.node(n)
	return end
}

// tryQuote reads the quote that starts at i; start is where its span begins
// (before a role list). It returns the node, the end offset and the length of
// the mark run; the node is nil when no quote opens here.
func (sc *scan) tryQuote(i, hi, depth int, roles []string, start int) (ast.Inline, int, int) {
	s := sc.s
	c := s[i]
	run := max(runOf(s, i, hi, c), 1)
	var j, open int
	switch {
	case run >= 2:
		open = 2
		j = sc.closer(c, 2, i+3, hi)
	case sc.opens(i, hi):
		open = 1
		j = sc.closer(c, 1, i+2, hi)
	default:
		j = -1
	}
	if j < 0 {
		return nil, 0, run
	}
	content := sc.run(i+open, j, depth+1)
	end := j + open
	sp := sc.span(start, end)
	un := open == 2
	switch c {
	case '*':
		return &ast.Strong{Span: sp, Roles: roles, Unconstrained: un, Content: content}, end, run
	case '_':
		return &ast.Emphasis{Span: sp, Roles: roles, Unconstrained: un, Content: content}, end, run
	case '#':
		return &ast.Mark{Span: sp, Roles: roles, Unconstrained: un, Content: content}, end, run
	}
	return &ast.Monospace{Span: sp, Roles: roles, Unconstrained: un, Content: content}, end, run
}

// escapedMacro returns the length of the construct at i that a backslash
// before it keeps literal: "name:" of a macro or URL scheme, "<<", "[[", "((".
func (sc *scan) escapedMacro(i, hi int) int {
	s := sc.s
	for _, p := range [...]string{"<<", "[[", "(("} {
		if strings.HasPrefix(s[i:hi], p) {
			return 2
		}
	}
	for _, n := range macroNames {
		if strings.HasPrefix(s[i:hi], n) && i+len(n) < hi && s[i+len(n)] == ':' {
			return len(n) + 1
		}
	}
	return 0
}

// passthrough reads +text+ and ++text++: literal text.
func (sc *scan) passthrough(b *builder, i, hi int) int {
	s := sc.s
	run := runOf(s, i, hi, '+')
	var j, open int
	switch {
	case run == 2:
		open, j = 2, sc.closer('+', 2, i+3, hi)
	case run == 1 && sc.opens(i, hi):
		open, j = 1, sc.closer('+', 1, i+2, hi)
	default:
		j = -1
	}
	if j < 0 {
		b.add(s[i:i+run], i, i+run)
		return i + run
	}
	b.add(s[i+open:j], i, j+open)
	return j + open
}

// reference reads {name}.
func (sc *scan) reference(b *builder, i, hi int) int {
	s := sc.s
	end := min(hi, i+maxRefName+2)
	k := strings.IndexByte(s[i:end], '}')
	if k < 2 {
		b.add("{", i, i+1)
		return i + 1
	}
	name := s[i+1 : i+k]
	if !validRefName(name) {
		b.add("{", i, i+1)
		return i + 1
	}
	ref := s[i : i+k+1]
	if v, ok := sc.lookup(name); ok {
		if sc.p.expanded+len(v) > sc.p.o.MaxExpanded {
			if !sc.p.warned {
				sc.p.warned = true
				sc.diag(i, i+k+1, "inline.expansion", "attribute values expand to more than %d bytes: references stay as written", sc.p.o.MaxExpanded)
			}
		} else {
			sc.p.expanded += len(v)
			if _, built := builtin[strings.ToLower(name)]; built && !sc.docHas(name) {
				b.add(v, i, i+k+1)
			} else {
				b.add(replaceAll(v), i, i+k+1)
			}
			return i + k + 1
		}
	}
	b.add(ref, i, i+k+1)
	return i + k + 1
}

// docHas reports whether the document itself defines the attribute.
func (sc *scan) docHas(name string) bool {
	if sc.p.attrs == nil {
		return false
	}
	_, ok := sc.p.attrs.Get(strings.ToLower(name))
	return ok
}
