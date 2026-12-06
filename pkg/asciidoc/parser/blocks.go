package parser

import (
	"regexp"
	"sort"
	"strings"

	"github.com/dihedron/galley/internal/preprocessor"
	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// Nesting limits (threat T-03).
const (
	maxBlockDepth = 32 // conformance: R-10 (all the limits of the parser)
	maxListDepth  = 16
)

var (
	delimiterRx = regexp.MustCompile(`^(?:-{4,}|\.{4,}|\+{4,}|={4,}|\*{4,}|_{4,}|--|[|,:!]={3,})$`)
	tableRx     = regexp.MustCompile(`^[|,:!]={3,}$`)
	breakRx     = regexp.MustCompile(`^(?:'{3,}|<<<|---|- - -|\*\*\*|\* \* \*|___|_ _ _)$`)
	macroRx     = regexp.MustCompile(`^(image|video|audio|toc)::(\S*?)\[(.*)\]$`)
	admonRx     = regexp.MustCompile(`^(NOTE|TIP|IMPORTANT|WARNING|CAUTION): +(\S.*)$`)
	unorderedRx = regexp.MustCompile(`^\s*(\*{1,5}|-)\s+(\S.*)$`)
	orderedRx   = regexp.MustCompile(`^\s*(\.{1,5}|\d+\.|[a-z]\.|[A-Z]\.)\s+(\S.*)$`)
	checkRx     = regexp.MustCompile(`^\[([ xX*])\]\s+(\S.*)$`)
)

var admonitions = map[string]bool{"NOTE": true, "TIP": true, "IMPORTANT": true, "WARNING": true, "CAUTION": true}

// block reads one block that is not a section, starting at line l.
func (p *parser) block(l preprocessor.Line) ast.Block {
	p.blocks++
	switch {
	case tableRx.MatchString(l.Text):
		if b := p.table(l); b != nil {
			return b
		}
	case delimiterRx.MatchString(l.Text):
		if b := p.delimited(l); b != nil {
			return b
		}
	case breakRx.MatchString(l.Text):
		p.next()
		v := "thematic"
		if l.Text == "<<<" {
			v = "page"
		}
		return &ast.Break{Span: lineSpan(l), BlockMeta: p.takeMeta(), Variant: v}
	case macroRx.MatchString(l.Text):
		return p.macro(l)
	}
	if m, ok := listMarker(l.Text); ok && len(p.markers) < maxListDepth {
		return p.list(m)
	}
	return p.paragraph()
}

// macro reads a block macro line.
func (p *parser) macro(l preprocessor.Line) ast.Block {
	p.next()
	m := macroRx.FindStringSubmatch(l.Text)
	meta := p.takeMeta()
	readAttrList(&meta, m[3], true)
	switch m[1] {
	case "image":
		positional(&meta, 0, "alt", "width", "height")
	default:
		positional(&meta, 0)
	}
	return &ast.Macro{Span: lineSpan(l), BlockMeta: meta, Name: m[1], Target: m[2]}
}

// compoundStyle maps a style to the name of the compound block it makes.
func compoundStyle(style string) string {
	switch {
	case admonitions[style]:
		return "admonition"
	case style == "quote" || style == "verse" || style == "sidebar" || style == "example":
		return style
	case style == "abstract" || style == "partintro":
		return "open"
	}
	return ""
}

// delimited reads a block between delimiter lines. It returns nil when the
// block is nested too deeply, and the line is then read as a paragraph.
func (p *parser) delimited(open preprocessor.Line) ast.Block {
	delim := open.Text
	if p.depth >= maxBlockDepth {
		p.diag(lineSpan(open), "limit.depth", "blocks nested deeper than %d: read as text", maxBlockDepth)
		return nil
	}
	p.next()
	meta := p.takeMeta()
	b := &ast.BlockNode{Span: lineSpan(open), Form: "delimited", Delimiter: delim}
	switch delim[0] {
	case '-', '.', '+':
		if delim == "--" {
			break
		}
		b.Name = map[byte]string{'-': "listing", '.': "literal", '+': "pass"}[delim[0]]
		if delim[0] == '+' && stemStyle(meta.Style) {
			b.Name = "stem"
			p.stemNotation(&meta)
		}
		if delim[0] != '+' { // the style overrides the delimiter
			switch meta.Style {
			case "source", "listing":
				b.Name = "listing"
			case "literal":
				b.Name = "literal"
			}
		}
		var lines []string
		closed := false
		for {
			l, ok := p.next()
			if !ok {
				break
			}
			if l.Text == delim {
				closed = true
				break
			}
			lines = append(lines, l.Text)
		}
		if !closed {
			p.diag(lineSpan(open), "block.open", "the block is never closed: expected %q", delim)
		}
		b.Lines = strings.Join(lines, "\n")
		positional(&meta, 1, "language", "linenums")
		b.BlockMeta = meta
		b.Span.End = p.lastSpan().End
		return b
	}
	switch delim[0] {
	case '=':
		b.Name = "example"
	case '*':
		b.Name = "sidebar"
	case '_':
		b.Name = "quote"
	default:
		b.Name = "open"
	}
	switch c := compoundStyle(meta.Style); {
	case c == "":
	case b.Name == "open", b.Name == "example" && c == "admonition", b.Name == "quote" && c == "verse":
		b.Name = c
	}
	if b.Name == "quote" || b.Name == "verse" {
		positional(&meta, 1, "attribution", "citetitle")
	} else {
		positional(&meta, 1)
	}
	b.BlockMeta = meta
	p.depth++
	saved := p.markers
	p.markers = nil
	b.Blocks = p.sectionBlocks(-1, delim)
	p.markers = saved
	p.depth--
	b.Span.End = p.lastSpan().End
	return b
}

// paragraph reads a paragraph and gives it the shape its style asks for.
func (p *parser) paragraph() ast.Block {
	first, _ := p.peek()
	var lines []preprocessor.Line
	for {
		l, ok := p.peek()
		if !ok || isBlank(l.Text) || l.Synthetic || (len(lines) > 0 && delimiterRx.MatchString(l.Text)) {
			break
		}
		if len(p.markers) > 0 && len(lines) > 0 && startsBlock(l) {
			break
		}
		p.next()
		if commentRx.MatchString(l.Text) {
			continue
		}
		lines = append(lines, l)
	}
	return p.finishParagraph(first, lines)
}

func (p *parser) finishParagraph(first preprocessor.Line, lines []preprocessor.Line) ast.Block {
	meta := p.takeMeta()
	span := lineSpan(first)
	if len(lines) > 0 {
		span.End = lineSpan(lines[len(lines)-1]).End
	}
	text := func() string {
		var sb strings.Builder
		for i, l := range lines {
			if i > 0 {
				sb.WriteByte('\n')
			}
			sb.WriteString(l.Text)
		}
		return sb.String()
	}
	verbatim := func(name string) ast.Block {
		positional(&meta, 1, "language", "linenums")
		return &ast.BlockNode{Span: span, BlockMeta: meta, Name: name, Form: "paragraph", Lines: text()}
	}
	style := meta.Style
	switch {
	case style == "source" || style == "listing":
		return verbatim("listing")
	case style == "literal":
		return verbatim("literal")
	case style == "pass":
		return verbatim("pass")
	case stemStyle(style):
		p.stemNotation(&meta)
		return verbatim("stem")
	case style == "" && len(lines) > 0 && (lines[0].Text[0] == ' ' || lines[0].Text[0] == '\t'):
		return dedent(span, meta, lines)
	}
	// "NOTE: text" gives the paragraph an admonition style
	skip := 0
	if len(lines) > 0 && style == "" {
		if m := admonRx.FindStringSubmatch(lines[0].Text); m != nil {
			meta.Style, style = m[1], m[1]
			skip = len(lines[0].Text) - len(m[2])
		}
	}
	para := &ast.Paragraph{Span: span}
	para.Content = p.inlinesAt(text()[skip:], p.locator(lines, skip, span))
	if name := compoundStyle(style); name != "" {
		inner := ast.BlockMeta{}
		if name == "quote" || name == "verse" {
			positional(&meta, 1, "attribution", "citetitle")
		} else {
			positional(&meta, 1)
		}
		return &ast.BlockNode{Span: span, BlockMeta: meta, Name: name, Form: "paragraph", Simple: true, Blocks: ast.Blocks{&ast.Paragraph{Span: span, BlockMeta: inner, Content: para.Content}}}
	}
	positional(&meta, 1)
	para.BlockMeta = meta
	return para
}

// locator maps an offset of the joined text (without its first skip bytes) to
// a source position.
func (p *parser) locator(lines []preprocessor.Line, skip int, span ast.Span) func(int) ast.Position {
	return p.locatorAt(lines, nil, skip, span)
}

// locatorAt is locator for lines whose text starts at a column of its own:
// cols[i] is how many characters of the source line come before lines[i].Text.
func (p *parser) locatorAt(lines []preprocessor.Line, cols []int, skip int, span ast.Span) func(int) ast.Position {
	starts := make([]int, len(lines))
	size := 0
	for i, l := range lines {
		starts[i] = size
		size += len(l.Text) + 1
	}
	return func(off int) ast.Position {
		off += skip
		i := sort.Search(len(starts), func(i int) bool { return starts[i] > off }) - 1
		if i < 0 {
			return span.Start
		}
		col := 1 + off - starts[i]
		if i < len(cols) {
			col += cols[i]
		}
		return ast.Position{File: lines[i].File, Line: lines[i].No, Col: col}
	}
}

// dedent makes a literal block of an indented paragraph.
func dedent(span ast.Span, meta ast.BlockMeta, lines []preprocessor.Line) ast.Block {
	least := -1
	for _, l := range lines {
		t := strings.ReplaceAll(l.Text, "\t", "    ")
		if ind := len(t) - len(strings.TrimLeft(t, " ")); strings.TrimSpace(t) != "" && (least < 0 || ind < least) {
			least = ind
		}
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		t := strings.ReplaceAll(l.Text, "\t", "    ")
		out[i] = t[min(least, len(t)):]
	}
	return &ast.BlockNode{Span: span, BlockMeta: meta, Name: "literal", Form: "indented", Lines: strings.Join(out, "\n")}
}

func stemStyle(style string) bool {
	return style == "stem" || style == "latexmath" || style == "asciimath"
}

// stemNotation records the notation of a stem block: the style, or for "stem"
// the value of the stem attribute (asciimath when it is empty).
func (p *parser) stemNotation(meta *ast.BlockMeta) {
	n := meta.Style
	if n == "stem" {
		n = "asciimath"
		if v := p.attrs["stem"]; v == "latexmath" || v == "tex" || v == "latex" {
			n = "latexmath"
		}
	}
	if meta.Attributes == nil {
		meta.Attributes = map[string]string{}
	}
	meta.Attributes["notation"] = n
}
