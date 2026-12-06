// Package parser reads AsciiDoc into the syntax tree of package ast
// (specification .specs/galley-parser-b.md). This slice reads the header,
// attribute entries, sections, paragraphs, comments and block metadata; the
// inline text stays plain.
package parser

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"github.com/dihedron/galley/internal/preprocessor"
	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/asciidoc/inline"
)

// Default limits (threat T-03).
const (
	DefaultMaxBlocks    = 1_000_000
	DefaultMaxAttrValue = 64 << 10
	DefaultMaxLine      = 1 << 20
	maxSectionLevel     = 5
)

// Options configure Parse. A zero limit means the default. There is no hook
// for extensions (conformance: R-07).
type Options struct {
	Root       *os.Root          // base directory of includes; nil: includes are refused
	Mode       preprocessor.Mode // safe mode; the zero value is Unsafe: callers choose
	Attributes map[string]string // initial attributes; a name ending in "!" unsets
	Doctype    string

	MaxBlocks    int
	MaxAttrValue int
	MaxLine      int

	Preprocessor preprocessor.Options // limits of the preprocessor; Attrs, Root, Mode are set by Parse
}

// Diagnostic is a problem found while parsing.
type Diagnostic struct {
	Span    ast.Span
	Code    string
	Message string
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s: %s: %s", d.Span.Start, d.Code, d.Message)
}

var (
	entryRx   = regexp.MustCompile(`^:(!?[\p{L}\p{N}_][\p{L}\p{N}_-]*!?):(?:[ \t]+(.*))?$`)
	titleRx   = regexp.MustCompile(`^(={1,6}) +(\S.*)$`)
	trailerRx = regexp.MustCompile(` +=+$`)
	blockTRx  = regexp.MustCompile(`^\.([^\s.].*)$`)
	anchorRx  = regexp.MustCompile(`^\[\[([\p{L}_:][\p{L}\p{N}_:.-]*)(?:, *(.+?))?\]\]$`)
	attrsRx   = regexp.MustCompile(`^\[([^\[].*)?\]$`)
	commentRx = regexp.MustCompile(`^//($|[^/])`)
)

type parser struct {
	ctx   context.Context
	o     Options
	pre   *preprocessor.Reader
	inl   *inline.Parser
	attrs map[string]string
	diags []Diagnostic
	file  string

	look    []preprocessor.Line // lines read ahead, not yet consumed
	markers []string            // keys of the lists being read, outermost first
	depth   int                 // nesting of compound blocks
	last    preprocessor.Line
	meta    ast.BlockMeta
	hasMeta bool
	ids     map[string]bool
	blocks  int
	cells   int // table cells made, in all
	stopped bool
}

// attrView gives the attribute state to the preprocessor.
type attrView struct{ p *parser }

func (a attrView) Get(name string) (string, bool) { v, ok := a.p.attrs[name]; return v, ok }

// Parse reads src, whose name is used for positions and, with Options.Root,
// to resolve includes. It always returns a document and never panics; what
// it could not read is in the diagnostics.
func Parse(ctx context.Context, name string, src []byte, o Options) (doc *ast.Document, diags []Diagnostic) {
	if o.MaxBlocks <= 0 {
		o.MaxBlocks = DefaultMaxBlocks
	}
	if o.MaxAttrValue <= 0 {
		o.MaxAttrValue = DefaultMaxAttrValue
	}
	if o.MaxLine <= 0 {
		o.MaxLine = DefaultMaxLine
	}
	p := &parser{ctx: ctx, o: o, file: name, attrs: map[string]string{}, ids: map[string]bool{}}
	doc = &ast.Document{Span: ast.Span{Start: ast.Position{File: name, Line: 1, Col: 1}}}
	defer func() {
		if r := recover(); r != nil { // INV-1: no input makes the library panic
			p.diag(ast.Span{Start: ast.Position{File: name, Line: p.last.No, Col: 1}}, "parser.panic", "internal error: %v", r)
		}
		diags = p.diags
	}()
	for k, v := range o.Attributes {
		if n, ok := strings.CutSuffix(k, "!"); ok {
			delete(p.attrs, strings.ToLower(n))
		} else {
			p.attrs[strings.ToLower(k)] = v
		}
	}
	if o.Doctype != "" {
		p.attrs["doctype"] = o.Doctype
	}
	po := o.Preprocessor
	po.Attrs, po.Root, po.Mode = attrView{p}, o.Root, o.Mode
	p.pre = preprocessor.New(name, src, po)
	p.inl = inline.New(attrView{p}, inline.Options{})

	p.header(doc)
	doc.Attributes = copyMap(p.attrs)
	doc.Blocks = p.sectionBlocks(-1, "")
	if p.hasMeta {
		p.diag(p.lastSpan(), "block.metadata", "block title or attributes at the end of the document apply to nothing")
	}
	doc.Span.End = p.lastSpan().End
	for _, d := range p.pre.Diagnostics() {
		p.diags = append(p.diags, Diagnostic{
			Span: ast.Span{Start: ast.Position{File: d.File, Line: d.Line, Col: 1}, End: ast.Position{File: d.File, Line: d.Line, Col: 1}},
			Code: d.Code, Message: d.Message,
		})
	}
	return doc, nil
}

func copyMap(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	c := make(map[string]string, len(m))
	for k, v := range m {
		c[k] = v
	}
	return c
}

func (p *parser) diag(s ast.Span, code, format string, args ...any) {
	p.diags = append(p.diags, Diagnostic{Span: s, Code: code, Message: fmt.Sprintf(format, args...)})
}

func (p *parser) lastSpan() ast.Span {
	pos := ast.Position{File: p.last.File, Line: p.last.No, Col: 1 + len(p.last.Text)}
	return ast.Span{Start: pos, End: pos}
}

func lineSpan(l preprocessor.Line) ast.Span {
	return ast.Span{
		Start: ast.Position{File: l.File, Line: l.No, Col: 1},
		End:   ast.Position{File: l.File, Line: l.No, Col: 1 + len(l.Text)},
	}
}

// peekAt returns the line n places ahead without consuming it.
func (p *parser) peekAt(n int) (preprocessor.Line, bool) {
	for len(p.look) <= n {
		if p.stopped {
			return preprocessor.Line{}, false
		}
		l, ok := p.pre.Next()
		if !ok {
			return preprocessor.Line{}, false
		}
		if len(l.Text) > p.o.MaxLine {
			p.diag(lineSpan(l), "limit.line", "line longer than %d bytes: truncated", p.o.MaxLine)
			l.Text = strings.ToValidUTF8(l.Text[:p.o.MaxLine], "")
		}
		p.look = append(p.look, l)
	}
	return p.look[n], true
}

// peek returns the next line without consuming it.
func (p *parser) peek() (preprocessor.Line, bool) { return p.peekAt(0) }

func (p *parser) next() (preprocessor.Line, bool) {
	l, ok := p.peek()
	if ok {
		p.look, p.last = p.look[1:], l
	}
	return l, ok
}

// nextNonBlank returns the first line that is not blank, without consuming
// anything, and how many lines it is ahead.
func (p *parser) nextNonBlank() (preprocessor.Line, int, bool) {
	for n := 0; ; n++ {
		l, ok := p.peekAt(n)
		if !ok {
			return preprocessor.Line{}, 0, false
		}
		if !isBlank(l.Text) {
			return l, n, true
		}
	}
}

func isBlank(s string) bool { return strings.TrimSpace(s) == "" }

// skipComment consumes a comment (line or block) at the current line.
func (p *parser) skipComment(l preprocessor.Line) bool {
	switch {
	case l.Text == "////":
		p.next()
		for {
			c, ok := p.next()
			if !ok {
				p.diag(lineSpan(l), "comment.open", "block comment is never closed")
				return true
			}
			if c.Text == "////" {
				return true
			}
		}
	case commentRx.MatchString(l.Text):
		p.next()
		return true
	}
	return false
}

// entry processes an attribute entry at the current line.
func (p *parser) entry(l preprocessor.Line) bool {
	m := entryRx.FindStringSubmatch(l.Text)
	if m == nil {
		return false
	}
	p.next()
	name, unset := strings.ToLower(m[1]), false
	if n, ok := strings.CutPrefix(name, "!"); ok {
		name, unset = n, true
	}
	if n, ok := strings.CutSuffix(name, "!"); ok {
		name, unset = n, true
	}
	value := strings.TrimSpace(m[2])
	for strings.HasSuffix(value, " \\") {
		c, ok := p.next()
		if !ok {
			value = strings.TrimSuffix(value, " \\")
			break
		}
		value = strings.TrimSuffix(value, " \\") + " " + strings.TrimSpace(c.Text)
		if len(value) > p.o.MaxAttrValue {
			break
		}
	}
	if len(value) > p.o.MaxAttrValue {
		p.diag(lineSpan(l), "limit.attribute", "the value of %q is longer than %d bytes: truncated", name, p.o.MaxAttrValue)
		value = strings.ToValidUTF8(value[:p.o.MaxAttrValue], "")
	}
	switch {
	case unset:
		delete(p.attrs, name)
	case name == "leveloffset":
		p.attrs[name] = p.levelOffset(l, value)
	default:
		p.attrs[name] = value
	}
	return true
}

// levelOffset resolves a leveloffset value: +n and -n are relative to the
// current value.
func (p *parser) levelOffset(l preprocessor.Line, v string) string {
	n, err := strconv.Atoi(v)
	if err != nil || n > 100 || n < -100 {
		p.diag(lineSpan(l), "attribute.leveloffset", "leveloffset %q is not a small whole number: ignored", v)
		return p.attrs["leveloffset"]
	}
	if v[0] == '+' || v[0] == '-' {
		cur, _ := strconv.Atoi(p.attrs["leveloffset"])
		n += cur
	}
	return strconv.Itoa(max(-100, min(100, n)))
}

func (p *parser) offset() int {
	n, _ := strconv.Atoi(p.attrs["leveloffset"])
	return n
}

// inlines reads the inline text v, which starts at the given column of line l.
func (p *parser) inlines(l preprocessor.Line, col int, v string) ast.Inlines {
	return p.inlinesAt(v, func(off int) ast.Position {
		return ast.Position{File: l.File, Line: l.No, Col: col + off}
	})
}

func (p *parser) inlinesAt(v string, pos func(int) ast.Position) ast.Inlines {
	in, diags := p.inl.Parse(v, pos)
	for _, d := range diags {
		p.diags = append(p.diags, Diagnostic{Span: d.Span, Code: d.Code, Message: d.Message})
	}
	return in
}

// header reads the title, the author and revision lines and the entries.
func (p *parser) header(doc *ast.Document) {
	for {
		l, ok := p.peek()
		if !ok {
			return
		}
		if isBlank(l.Text) {
			p.next()
			continue
		}
		if !p.skipComment(l) {
			break
		}
	}
	for { // an anchor or attribute list before the title
		l, ok := p.peek()
		if !ok || (!anchorRx.MatchString(l.Text) && !attrsRx.MatchString(l.Text)) || !p.metadata(l) {
			break
		}
	}
	l, _ := p.peek()
	if m := titleRx.FindStringSubmatch(l.Text); m != nil && len(m[1]) == 1 {
		p.takeMeta()
		doc.Header.Start = lineSpan(l).Start
		p.next()
		title := strings.TrimSpace(m[2])
		doc.Title = p.inlines(l, len(l.Text)-len(m[2])+1, title)
		for _, key := range []string{"author", "revision"} {
			n, ok := p.peek()
			if !ok || isBlank(n.Text) || entryRx.MatchString(n.Text) || commentRx.MatchString(n.Text) {
				break
			}
			p.next()
			p.attrs[key] = strings.TrimSpace(n.Text)
		}
	}
	for {
		l, ok := p.peek()
		if ok && (p.skipComment(l) || p.entry(l)) {
			continue
		}
		break
	}
	if doc.Header.Start.Line > 0 {
		doc.Header.End = p.lastSpan().End
	}
}

// sectionBlocks reads the blocks of a section of the given level (-1: the
// document) up to a section of its level or a lower one. With a closer it
// reads the content of a compound block instead: it has no sections and ends
// after the closer line.
func (p *parser) sectionBlocks(parent int, closer string) ast.Blocks {
	var out ast.Blocks
	for !p.stopped {
		if err := p.ctx.Err(); err != nil {
			p.diag(p.lastSpan(), "canceled", "parsing stopped: %v", err)
			p.stopped = true
			break
		}
		l, ok := p.peek()
		if !ok {
			if closer != "" {
				p.diag(p.lastSpan(), "block.open", "the block is never closed: expected %q", closer)
			}
			break
		}
		if closer != "" && l.Text == closer {
			p.next()
			p.meta, p.hasMeta = ast.BlockMeta{}, false
			break
		}
		if isBlank(l.Text) {
			p.next()
			continue
		}
		if p.skipComment(l) || p.entry(l) || p.metadata(l) {
			continue
		}
		if closer == "" {
			if m := titleRx.FindStringSubmatch(l.Text); m != nil {
				level := len(m[1]) - 1 + p.offset()
				if level <= parent {
					break
				}
				out = append(out, p.section(l, m, level, parent))
				continue
			}
		}
		if p.blocks >= p.o.MaxBlocks {
			p.diag(lineSpan(l), "limit.blocks", "more than %d blocks: the rest is ignored", p.o.MaxBlocks)
			p.stopped = true
			break
		}
		out = append(out, p.block(l))
	}
	return out
}

func (p *parser) takeMeta() ast.BlockMeta {
	m := p.meta
	p.meta, p.hasMeta = ast.BlockMeta{}, false
	return m
}

// specialStyles are the section styles that stand at chapter level in a book.
var specialStyles = map[string]bool{
	"preface": true, "colophon": true, "dedication": true, "appendix": true, "glossary": true,
	"bibliography": true, "index": true, "abstract": true, "chapter": true,
}

func (p *parser) section(l preprocessor.Line, m []string, level, parent int) *ast.Section {
	p.next()
	p.blocks++
	discrete := p.meta.Style == "discrete" || p.meta.Style == "float"
	switch {
	case level == 0 && p.attrs["doctype"] == "book" && specialStyles[p.meta.Style]:
		level = 1
	case level == 0 && p.attrs["doctype"] != "book": // conformance: R-04
		p.diag(lineSpan(l), "section.level0", "a level 0 section is only for the doctype book")
	case level < 0 || level > maxSectionLevel:
		p.diag(lineSpan(l), "section.level", "section level %d is out of range: clamped", level)
		level = max(0, min(maxSectionLevel, level))
	case !discrete && level > parent+1 && (parent != -1 || level > 1):
		p.diag(lineSpan(l), "section.sequence", "section title is out of sequence: level %d follows level %d", level, max(parent, 0))
	}
	title := strings.TrimSpace(trailerRx.ReplaceAllString(m[2], ""))
	meta := p.takeMeta()
	generated := meta.ID == ""
	if generated {
		meta.ID = p.freshID(title)
	} else {
		p.ids[meta.ID] = true
	}
	s := &ast.Section{Span: lineSpan(l), BlockMeta: meta, Level: level, Generated: generated}
	s.Title = p.inlines(l, len(l.Text)-len(m[2])+1, title)
	if discrete { // a heading that is no part of the outline
		s.Span.End = lineSpan(l).End
		return s
	}
	s.Blocks = p.sectionBlocks(level, "")
	s.Span.End = p.lastSpan().End
	return s
}

// freshID makes "_title" from a title, with a number if it is taken.
func (p *parser) freshID(title string) string {
	var sb strings.Builder
	sep := false
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if sep && sb.Len() > 0 {
				sb.WriteByte('_')
			}
			sb.WriteRune(r)
			sep = false
		} else {
			sep = true
		}
	}
	base := "_" + sb.String()
	id := base
	for n := 2; p.ids[id]; n++ {
		id = base + "_" + strconv.Itoa(n)
	}
	p.ids[id] = true
	return id
}
