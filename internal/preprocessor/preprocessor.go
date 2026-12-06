// Package preprocessor is the first stage of the AsciiDoc parser: a
// pull-based reader that returns the lines of a document after include and
// conditional directives are applied (specification .specs/galley-preprocessor.md).
//
// The reader evaluates a directive only when the parser asks for the line,
// because attribute entries consumed earlier change what a conditional means.
// It never panics, and every file it reads is opened through an os.Root.
package preprocessor

import (
	"fmt"
	"io"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Mode is the safe mode of the reader; only its effect on includes matters here.
type Mode int

const (
	// Unsafe reads includes through Root; the caller picks a wide Root.
	Unsafe Mode = iota
	// Safe reads includes through Root.
	Safe
	// Server reads includes through Root.
	Server
	// Secure reads nothing: an include becomes a link. conformance: R-08
	Secure
)

// Attributes is the attribute state of the parser.
type Attributes interface {
	Get(name string) (string, bool)
}

// Default limits (threats T-01 and T-03).
const (
	DefaultMaxDepth      = 64
	DefaultMaxIncludes   = 1024
	DefaultMaxFileBytes  = 8 << 20
	DefaultMaxTotalBytes = 64 << 20
	DefaultMaxLines      = 4_000_000
	DefaultMaxNesting    = 128
	maxTarget            = 4096
)

// Options configure a Reader. A zero limit means the default.
type Options struct {
	Attrs           Attributes // nil: no attribute is defined
	Root            *os.Root   // nil: includes are refused
	Mode            Mode
	SkipFrontMatter bool
	FirstLine       int // number of the first line; 0 means 1

	MaxDepth      int // nested includes
	MaxIncludes   int // includes in all
	MaxFileBytes  int // bytes of one included file
	MaxTotalBytes int // bytes of all included files
	MaxLines      int // lines returned
	MaxNesting    int // open conditionals
}

// Line is one line of the preprocessed document with its origin. A line that
// the reader makes up has the origin of the directive that caused it.
type Line struct {
	Text string
	File string
	No   int
	// Synthetic marks a line the reader made up (the leveloffset entries around
	// an include), which a parser must act on even inside a paragraph.
	Synthetic bool
}

// Diagnostic is a problem found while reading.
type Diagnostic struct {
	File    string
	Line    int
	Code    string
	Message string
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s:%d: %s: %s", d.File, d.Line, d.Code, d.Message)
}

var (
	conditionalRx = regexp.MustCompile(`^(\\)?(ifdef|ifndef|ifeval|endif)::(\S*?(?:([,+])\S*?)?)\[(.+)?\]$`)
	includeRx     = regexp.MustCompile(`^(\\)?include::([^\s\[](?:[^\[]*[^\s\[])?)\[(.+)?\]$`)
	evalRx        = regexp.MustCompile(`^(.+?) *([=!><]=|[><]) *(.+)$`)
	attrRefRx     = regexp.MustCompile(`\{([A-Za-z0-9_][A-Za-z0-9_-]*)\}`)
	tagRx         = regexp.MustCompile(`\b(tag|end)::([^\s\[\]]+)\[\]\s*$`)
	uriRx         = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)
	intRx         = regexp.MustCompile(`^[+-]?\d+$`)
	floatRx       = regexp.MustCompile(`^[+-]?\d*\.\d+$`)
)

// source is a file being read, or a made-up run of lines.
type source struct {
	name   string
	dir    string // directory of the file, relative to the root
	text   string
	pos    int
	no     int
	pick   func(no int, text string) (string, bool) // include selection; nil: all
	queue  []Line                                   // returned before text
	post   []Line                                   // returned after text
	opened string                                   // cleaned path, for the cycle check; "" for the main file
}

type cond struct {
	name   string
	target string
	on     bool
	at     Line
}

// Reader returns the lines of a document.
type Reader struct {
	o         Options
	stack     []*source
	conds     []cond
	diags     []Diagnostic
	returned  int
	includes  int
	bytesRead int
	done      bool
}

// New returns a Reader over src, whose name is the path of the file relative
// to Options.Root (it is used for the origin of the lines and to resolve
// includes).
func New(name string, src []byte, o Options) *Reader {
	if o.MaxDepth <= 0 {
		o.MaxDepth = DefaultMaxDepth
	}
	if o.MaxIncludes <= 0 {
		o.MaxIncludes = DefaultMaxIncludes
	}
	if o.MaxFileBytes <= 0 {
		o.MaxFileBytes = DefaultMaxFileBytes
	}
	if o.MaxTotalBytes <= 0 {
		o.MaxTotalBytes = DefaultMaxTotalBytes
	}
	if o.MaxLines <= 0 {
		o.MaxLines = DefaultMaxLines
	}
	if o.MaxNesting <= 0 {
		o.MaxNesting = DefaultMaxNesting
	}
	r := &Reader{o: o}
	s := &source{name: name, dir: dirOf(name), text: normalise(string(src))}
	if o.FirstLine > 1 {
		s.no = o.FirstLine - 1
	}
	if o.SkipFrontMatter {
		r.skipFrontMatter(s)
	}
	r.stack = []*source{s}
	return r
}

// Diagnostics returns the problems found so far.
func (r *Reader) Diagnostics() []Diagnostic { return r.diags }

func dirOf(name string) string {
	if path.IsAbs(name) {
		return "."
	}
	return path.Dir(name)
}

// normalise drops a BOM, makes every line end "\n" and repairs invalid UTF-8.
func normalise(s string) string {
	s = strings.TrimPrefix(s, "\ufeff")
	s = strings.ToValidUTF8(s, "\ufffd")
	if strings.Contains(s, "\r") {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
	}
	return strings.TrimSuffix(s, "\n")
}

func (r *Reader) diag(at Line, code, format string, args ...any) {
	r.diags = append(r.diags, Diagnostic{File: at.File, Line: at.No, Code: code, Message: fmt.Sprintf(format, args...)})
}

// skipFrontMatter drops a leading "---" ... "---" block.
func (r *Reader) skipFrontMatter(s *source) {
	if s.text != "---" && !strings.HasPrefix(s.text, "---\n") {
		return
	}
	rest := s.text[min(4, len(s.text)):]
	for off, no := 0, 2; off <= len(rest); no++ {
		end := strings.IndexByte(rest[off:], '\n')
		line := rest[off:]
		if end >= 0 {
			line = rest[off : off+end]
		}
		if strings.TrimRight(line, " \t") == "---" {
			next := off + len(line) + 1
			s.no = no
			if next >= len(rest) {
				s.text = ""
			} else {
				s.text = rest[next:]
			}
			return
		}
		if end < 0 {
			break
		}
		off += end + 1
	}
	r.diag(Line{File: s.name, No: 1}, "frontmatter.open", "front matter is not closed; kept as text")
}

// raw returns the next line of the top source, without directive handling.
func (s *source) raw() (Line, bool) {
	if len(s.queue) > 0 {
		l := s.queue[0]
		s.queue = s.queue[1:]
		return l, true
	}
	for s.pos < len(s.text) || (s.pos == len(s.text) && s.pos > 0 && s.text[s.pos-1] == '\n') {
		end := strings.IndexByte(s.text[s.pos:], '\n')
		var line string
		if end < 0 {
			line, s.pos = s.text[s.pos:], len(s.text)+1
		} else {
			line, s.pos = s.text[s.pos:s.pos+end], s.pos+end+1
		}
		s.no++
		line = strings.TrimRight(line, " \t\v\f")
		if s.pick != nil {
			var ok bool
			if line, ok = s.pick(s.no, line); !ok {
				continue
			}
		}
		return Line{Text: line, File: s.name, No: s.no}, true
	}
	if len(s.post) > 0 {
		l := s.post[0]
		s.post = s.post[1:]
		return l, true
	}
	return Line{}, false
}

// on reports whether lines are returned now.
func (r *Reader) on() bool { return len(r.conds) == 0 || r.conds[len(r.conds)-1].on }

// Next returns the next line, or false at the end of the document.
func (r *Reader) Next() (Line, bool) {
	for !r.done {
		if len(r.stack) == 0 {
			r.finish()
			break
		}
		l, ok := r.stack[len(r.stack)-1].raw()
		if !ok {
			r.stack = r.stack[:len(r.stack)-1]
			continue
		}
		if strings.Contains(l.Text, "::") {
			if handled, out := r.directive(l); handled {
				if out == nil {
					continue
				}
				l = *out
			}
		}
		if !r.on() {
			continue
		}
		if r.returned >= r.o.MaxLines {
			r.diag(l, "limit.lines", "more than %d lines: the rest is ignored", r.o.MaxLines)
			r.stop()
			break
		}
		r.returned++
		return l, true
	}
	return Line{}, false
}

func (r *Reader) stop() {
	r.done = true
	r.stack = nil
}

func (r *Reader) finish() {
	r.done = true
	for _, c := range r.conds {
		r.diag(c.at, "cond.open", "%s::%s[] is never closed", c.name, c.target)
	}
	r.conds = nil
}

// directive handles a line that may be a conditional or an include. It returns
// handled=false for text; out is the line to return in place of the directive
// (nil: the directive is consumed).
func (r *Reader) directive(l Line) (handled bool, out *Line) {
	if m := conditionalRx.FindStringSubmatch(l.Text); m != nil {
		if m[1] != "" {
			return true, &Line{Text: l.Text[1:], File: l.File, No: l.No}
		}
		return true, r.conditional(l, m[2], strings.ToLower(m[3]), m[4], m[5], m[5] != "")
	}
	if m := includeRx.FindStringSubmatch(l.Text); m != nil {
		if m[1] != "" {
			return true, &Line{Text: l.Text[1:], File: l.File, No: l.No}
		}
		if r.on() {
			return true, r.include(l, m[2], m[3])
		}
		return true, nil
	}
	return false, nil
}

func (r *Reader) defined(name string) bool {
	if r.o.Attrs == nil {
		return false
	}
	_, ok := r.o.Attrs.Get(name)
	return ok
}

func (r *Reader) conditional(l Line, name, target, delim, text string, hasText bool) *Line {
	if name == "endif" {
		switch {
		case hasText:
			r.diag(l, "cond.malformed", "text is not permitted: %s", l.Text)
		case len(r.conds) == 0:
			r.diag(l, "cond.unmatched", "endif without a conditional")
		case target == "" || target == r.conds[len(r.conds)-1].target:
			r.conds = r.conds[:len(r.conds)-1]
		default:
			r.diag(l, "cond.mismatch", "endif::%s[] closes %s::%s[]", target, r.conds[len(r.conds)-1].name, r.conds[len(r.conds)-1].target)
		}
		return nil
	}
	parentOn := r.on()
	var take bool
	switch name {
	case "ifeval":
		if target != "" {
			r.diag(l, "cond.malformed", "ifeval takes no target: %s", l.Text)
			return nil
		}
		m := evalRx.FindStringSubmatch(strings.TrimSpace(text))
		if m == nil {
			r.diag(l, "cond.malformed", "ifeval needs an expression like \"a == b\": %s", l.Text)
			return nil
		}
		take = parentOn && r.eval(m[1], m[2], m[3])
	default:
		if target == "" {
			r.diag(l, "cond.malformed", "%s needs an attribute name: %s", name, l.Text)
			return nil
		}
		take = parentOn && r.test(name == "ifdef", target, delim)
	}
	if name != "ifeval" && hasText { // single-line form
		if !take {
			return nil
		}
		return r.inline(l, strings.TrimRight(text, " \t"))
	}
	if len(r.conds) >= r.o.MaxNesting {
		r.diag(l, "limit.nesting", "more than %d open conditionals: the rest is ignored", r.o.MaxNesting)
		r.stop()
		return nil
	}
	r.conds = append(r.conds, cond{name: name, target: target, on: take, at: l})
	return nil
}

// inline returns the text of a single-line conditional; an include in it is
// still processed.
func (r *Reader) inline(l Line, text string) *Line {
	top := r.stack[len(r.stack)-1]
	top.queue = append([]Line{{Text: text, File: l.File, No: l.No}}, top.queue...)
	return nil
}

// test evaluates ifdef (want=true) or ifndef for a name list.
func (r *Reader) test(ifdef bool, target, delim string) bool {
	switch delim {
	case ",":
		any := false
		for _, n := range strings.Split(target, ",") {
			any = any || r.defined(n)
		}
		if ifdef {
			return any
		}
		return !any
	case "+":
		all := true
		for _, n := range strings.Split(target, "+") {
			all = all && r.defined(n)
		}
		if ifdef {
			return all
		}
		return !all
	}
	return r.defined(target) == ifdef
}

// value is a nil, bool, float64 or string.
func (r *Reader) operand(s string) any {
	s = strings.TrimSpace(s)
	if n := len(s); n >= 2 && (s[0] == '"' || s[0] == '\'') && s[n-1] == s[0] {
		return r.expand(s[1 : n-1])
	}
	s = r.expand(s)
	switch {
	case s == "":
		return nil
	case s == "true":
		return true
	case s == "false":
		return false
	case intRx.MatchString(s) || floatRx.MatchString(s):
		if f, err := strconv.ParseFloat(s, 64); err == nil {
			return f
		}
	}
	return s
}

// expand replaces {name} with the attribute value; an undefined one is empty.
func (r *Reader) expand(s string) string {
	if !strings.Contains(s, "{") || r.o.Attrs == nil {
		return attrRefRx.ReplaceAllString(s, "")
	}
	return attrRefRx.ReplaceAllStringFunc(s, func(ref string) string {
		v, _ := r.o.Attrs.Get(strings.ToLower(ref[1 : len(ref)-1]))
		return v
	})
}

func (r *Reader) eval(lhs, op, rhs string) bool {
	a, b := r.operand(lhs), r.operand(rhs)
	if op == "==" || op == "!=" {
		return (a == b) == (op == "==")
	}
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && compare(x, y, op)
	case string:
		y, ok := b.(string)
		return ok && compare(x, y, op)
	}
	return false
}

func compare[T float64 | string](a, b T, op string) bool {
	switch op {
	case "<":
		return a < b
	case ">":
		return a > b
	case "<=":
		return a <= b
	default:
		return a >= b
	}
}

// --- include ---------------------------------------------------------------

type includeAttrs struct {
	lines, tags, leveloffset, indent string
	hasIndent, optional              bool
}

// parseAttrs reads "key=value,key2=\"a,b\"" and ignores positional entries.
func parseAttrs(s string) includeAttrs {
	var a includeAttrs
	var parts []string
	var cur strings.Builder
	var quote rune
	for _, c := range s {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ',':
			parts = append(parts, cur.String())
			cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	parts = append(parts, cur.String())
	for _, p := range parts {
		k, v, ok := strings.Cut(strings.TrimSpace(p), "=")
		if !ok {
			continue
		}
		v = strings.TrimSpace(v)
		switch strings.TrimSpace(k) {
		case "lines":
			a.lines = v
		case "tag", "tags":
			a.tags = v
		case "leveloffset":
			a.leveloffset = v
		case "indent":
			a.indent, a.hasIndent = v, true
		case "opts", "options":
			a.optional = strings.Contains(","+v+",", ",optional,") || v == "optional"
		}
	}
	return a
}

func (r *Reader) include(l Line, target, rawAttrs string) *Line {
	if r.o.Mode == Secure {
		return &Line{Text: "link:" + target + "[]", File: l.File, No: l.No}
	}
	a := parseAttrs(rawAttrs)
	target = r.expand(target)
	switch {
	case len(target) > maxTarget:
		r.diag(l, "include.target", "the include target is longer than %d bytes", maxTarget)
		return r.unresolved(l)
	case uriRx.MatchString(target):
		r.diag(l, "include.uri", "include of %q is refused: URIs are not read", target)
		return r.unresolved(l)
	case strings.HasPrefix(target, "/") || strings.HasPrefix(target, `\`):
		r.diag(l, "include.absolute", "include of %q is refused: the path must be relative", target)
		return r.unresolved(l)
	case r.o.Root == nil:
		r.diag(l, "include.root", "include of %q is refused: no base directory", target)
		return r.unresolved(l)
	case len(r.stack) >= r.o.MaxDepth:
		r.diag(l, "limit.depth", "include of %q is refused: more than %d levels", target, r.o.MaxDepth)
		return r.unresolved(l)
	case r.includes >= r.o.MaxIncludes:
		r.diag(l, "limit.includes", "include of %q is refused: more than %d includes", target, r.o.MaxIncludes)
		return r.unresolved(l)
	}
	file := path.Clean(path.Join(r.stack[len(r.stack)-1].dir, target))
	for _, s := range r.stack {
		if s.opened == file {
			r.diag(l, "include.cycle", "include of %q is refused: it includes itself", target)
			return r.unresolved(l)
		}
	}
	pick, err := r.selector(l, a)
	if err != nil {
		return r.unresolved(l)
	}
	text, err := r.read(file)
	if err != nil {
		if a.optional && os.IsNotExist(err) {
			return nil
		}
		r.diag(l, "include.read", "include of %q failed: %v", target, err)
		return r.unresolved(l)
	}
	r.includes++
	s := &source{name: file, dir: path.Dir(file), text: normalise(text), pick: pick, opened: file}
	if a.hasIndent {
		n, err := strconv.Atoi(a.indent)
		if err != nil || n < 0 || n > 1000 {
			r.diag(l, "include.indent", "indent=%q is not a number from 0 to 1000: ignored", a.indent)
		} else {
			reindent(s, n)
		}
	}
	if a.leveloffset != "" {
		if !intRx.MatchString(a.leveloffset) || len(a.leveloffset) > 6 {
			r.diag(l, "include.leveloffset", "leveloffset=%q is not a number: ignored", a.leveloffset)
		} else {
			prev := ":leveloffset!:"
			if r.o.Attrs != nil {
				if v, ok := r.o.Attrs.Get("leveloffset"); ok {
					prev = ":leveloffset: " + v
				}
			}
			s.queue = append([]Line{{Text: ":leveloffset: " + a.leveloffset, File: l.File, No: l.No, Synthetic: true}}, s.queue...)
			s.post = append(s.post, Line{Text: prev, File: l.File, No: l.No, Synthetic: true})
		}
	}
	r.stack = append(r.stack, s)
	return nil
}

// unresolved is what an include that failed becomes: a line that says so, as
// Asciidoctor writes it, so the failure shows in the output too.
func (r *Reader) unresolved(l Line) *Line {
	// conformance: R-09
	return &Line{Text: "Unresolved directive in " + l.File + " - " + l.Text, File: l.File, No: l.No}
}

func (r *Reader) read(file string) (string, error) {
	f, err := r.o.Root.Open(file)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	limit := min(r.o.MaxFileBytes, r.o.MaxTotalBytes-r.bytesRead)
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return "", err
	}
	if len(b) > r.o.MaxFileBytes {
		return "", fmt.Errorf("the file is larger than %d bytes", r.o.MaxFileBytes)
	}
	if r.bytesRead+len(b) > r.o.MaxTotalBytes {
		return "", fmt.Errorf("the includes are larger than %d bytes in all", r.o.MaxTotalBytes)
	}
	r.bytesRead += len(b)
	return string(b), nil
}

// reindent materialises the selected lines of s with their common indent
// replaced by n spaces.
func reindent(s *source, n int) {
	var lines []Line
	for {
		l, ok := s.raw()
		if !ok {
			break
		}
		lines = append(lines, l)
	}
	least := -1
	for i := range lines {
		t := expandTabs(lines[i].Text)
		lines[i].Text = t
		if strings.TrimSpace(t) == "" {
			continue
		}
		if ind := len(t) - len(strings.TrimLeft(t, " ")); least < 0 || ind < least {
			least = ind
		}
	}
	pad := strings.Repeat(" ", n)
	for i := range lines {
		if strings.TrimSpace(lines[i].Text) != "" {
			lines[i].Text = pad + lines[i].Text[least:]
		}
	}
	s.queue, s.text, s.pos, s.pick = lines, "", 0, nil
}

func expandTabs(s string) string {
	lead := len(s) - len(strings.TrimLeft(s, " \t"))
	return strings.ReplaceAll(s[:lead], "\t", "    ") + s[lead:]
}

// selector builds the line filter of an include from its lines or tags.
func (r *Reader) selector(l Line, a includeAttrs) (func(int, string) (string, bool), error) {
	switch {
	case a.lines != "":
		ranges, err := parseRanges(a.lines)
		if err != nil {
			r.diag(l, "include.lines", "lines=%q: %v", a.lines, err)
			return nil, err
		}
		return func(no int, t string) (string, bool) {
			for _, rg := range ranges {
				if no >= rg[0] && (rg[1] < 0 || no <= rg[1]) {
					return t, true
				}
			}
			return "", false
		}, nil
	case a.tags != "":
		return tagSelector(a.tags), nil
	}
	return nil, nil
}

// parseRanges reads "1..3;5;7..-1". An end of -1 means the last line.
func parseRanges(s string) ([][2]int, error) {
	var out [][2]int
	for _, part := range strings.FieldsFunc(s, func(c rune) bool { return c == ';' || c == ',' }) {
		lo, hi, isRange := strings.Cut(strings.TrimSpace(part), "..")
		a, err := strconv.Atoi(lo)
		if err != nil || a < 1 {
			return nil, fmt.Errorf("%q is not a line number", lo)
		}
		b := a
		if isRange {
			if b, err = strconv.Atoi(hi); err != nil || (b < a && b != -1) {
				return nil, fmt.Errorf("%q is not a valid end", hi)
			}
		}
		out = append(out, [2]int{a, b})
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("no line given")
	}
	return out, nil
}

// tagSelector builds the filter for tags=a;b;!c;*;** (names also by comma).
func tagSelector(spec string) func(int, string) (string, bool) {
	names := map[string]bool{}
	var star, negStar bool
	base := false
	for i, t := range strings.FieldsFunc(spec, func(c rune) bool { return c == ';' || c == ',' }) {
		switch {
		case t == "**":
			base = true
		case t == "*":
			star = true
		case t == "!**":
			base = false
		case t == "!*":
			negStar, base = true, true
		case strings.HasPrefix(t, "!"):
			names[t[1:]] = false
			if i == 0 {
				base = true
			}
		default:
			names[t] = true
		}
	}
	var active []string
	return func(_ int, text string) (string, bool) {
		if m := tagRx.FindStringSubmatch(text); m != nil {
			if m[1] == "tag" {
				active = append(active, m[2])
			} else {
				for i := len(active) - 1; i >= 0; i-- {
					if active[i] == m[2] {
						active = append(active[:i], active[i+1:]...)
						break
					}
				}
			}
			return "", false
		}
		included := false
		for _, a := range active {
			if v, ok := names[a]; ok {
				if !v {
					return "", false
				}
				included = true
			}
		}
		switch {
		case included:
			return text, true
		case star && len(active) > 0:
			return text, true
		case negStar && len(active) > 0:
			return "", false
		}
		return text, base
	}
}
