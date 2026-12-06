// Package asg turns a parsed document into the Abstract Semantic Graph of the
// AsciiDoc Language (specification .specs/galley-asg.md). The result is plain
// data (maps and slices) whose JSON validates against the ASG schema.
package asg

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// Note says that something of the tree has no place in the ASG.
type Note struct {
	Span    ast.Span
	Code    string
	Message string
}

func (n Note) String() string { return fmt.Sprintf("%s: %s: %s", n.Span.Start, n.Code, n.Message) }

// Node is a node of the ASG as the JSON encoder sees it.
type Node = map[string]any

type conv struct {
	file  string
	notes []Note
}

var attrName = regexp.MustCompile(`^(?:[a-zA-Z_][a-zA-Z0-9_-]*|\$[1-9][0-9]*)$`)

// Document converts doc. The notes list what the ASG cannot hold.
func Document(doc *ast.Document) (Node, []Note) {
	c := &conv{file: doc.Span.Start.File}
	n := Node{"name": "document", "type": "block"}
	end := ast.Position{Line: 1, Col: 1}
	if doc.Header.Start.Line > 0 {
		attrs := Node{}
		for k, v := range doc.Attributes {
			attrs[k] = v
		}
		n["attributes"] = attrs
		n["header"] = Node{"title": c.inlines(doc.Title), "location": c.loc(doc.Header)}
		end = doc.Header.End
	}
	blocks := c.blocks(doc.Blocks)
	if len(blocks) > 0 {
		n["blocks"] = blocks
	}
	if len(doc.Blocks) > 0 {
		if e := doc.Blocks[len(doc.Blocks)-1].Pos().End; e.Line > end.Line || (e.Line == end.Line && e.Col > end.Col) {
			end = e
		}
	}
	n["location"] = c.loc(ast.Span{Start: ast.Position{Line: 1, Col: 1}, End: end})
	return n, c.notes
}

// Inlines converts a run of inline nodes.
func Inlines(in ast.Inlines) ([]Node, []Note) {
	c := &conv{}
	return c.inlines(in), c.notes
}

func (c *conv) note(sp ast.Span, code, format string, args ...any) {
	c.notes = append(c.notes, Note{Span: sp, Code: code, Message: fmt.Sprintf(format, args...)})
}

// loc turns a span (end exclusive) into an ASG location (end inclusive).
func (c *conv) loc(sp ast.Span) []Node {
	boundary := func(p ast.Position, endOfSpan bool) Node {
		col := p.Col
		if endOfSpan {
			col--
		}
		b := Node{"line": max(p.Line, 1), "col": max(col, 0)}
		if p.File != "" && p.File != c.file {
			b["file"] = []string{p.File}
		}
		return b
	}
	return []Node{boundary(sp.Start, false), boundary(sp.End, true)}
}

func (c *conv) meta(n Node, m *ast.BlockMeta, generated bool) {
	if m.ID != "" && !generated {
		n["id"] = m.ID
	}
	if len(m.Title) > 0 {
		n["title"] = c.inlines(m.Title)
	}
	if m.Reftext != "" {
		n["reftext"] = []Node{{"name": "text", "type": "string", "value": m.Reftext}}
	}
	md := Node{}
	attrs := Node{}
	for k, v := range m.Attributes {
		if attrName.MatchString(k) {
			attrs[k] = v
		}
	}
	if len(attrs) > 0 {
		md["attributes"] = attrs
	}
	if len(m.Options) > 0 {
		md["options"] = m.Options
	}
	if len(m.Roles) > 0 {
		md["roles"] = m.Roles
	}
	if len(md) > 0 {
		n["metadata"] = md
	}
}

func (c *conv) blocks(bs ast.Blocks) []Node {
	var out []Node
	for _, b := range bs {
		if n := c.block(b); n != nil {
			out = append(out, n)
		}
	}
	return out
}

func (c *conv) block(b ast.Block) Node {
	n := Node{"type": "block", "location": c.loc(b.Pos())}
	switch b := b.(type) {
	case *ast.Section:
		n["title"] = c.inlines(b.Title)
		n["level"] = b.Level
		c.meta(n, &b.BlockMeta, b.Generated)
		if b.Style == "discrete" || b.Style == "float" {
			n["name"] = "heading"
			return n
		}
		n["name"] = "section"
		if bl := c.blocks(b.Blocks); len(bl) > 0 {
			n["blocks"] = bl
		}
	case *ast.Paragraph:
		n["name"] = "paragraph"
		c.meta(n, &b.BlockMeta, false)
		n["inlines"] = c.inlines(b.Content)
	case *ast.BlockNode:
		return c.blockNode(n, b)
	case *ast.List:
		return c.list(n, b)
	case *ast.Break:
		n["name"], n["variant"] = "break", b.Variant
		c.meta(n, &b.BlockMeta, false)
	case *ast.Macro:
		switch b.Name {
		case "audio", "video", "image", "toc":
			n["name"], n["form"], n["target"] = b.Name, "macro", b.Target
			c.meta(n, &b.BlockMeta, false)
		default:
			c.note(b.Pos(), "asg.omitted", "the block macro %q has no place in the ASG", b.Name)
			return nil
		}
	case *ast.Table:
		c.note(b.Pos(), "asg.omitted", "tables have no place in the ASG yet") // conformance: R-02
		return nil
	default:
		c.note(b.Pos(), "asg.omitted", "a %s has no place in the ASG", b.Kind())
		return nil
	}
	return n
}

func (c *conv) blockNode(n Node, b *ast.BlockNode) Node {
	c.meta(n, &b.BlockMeta, false)
	n["name"] = b.Name
	form := b.Form
	if form == "" {
		form = "delimited"
	}
	switch b.Name {
	case "listing", "literal", "pass", "stem":
		n["form"] = form
		if form == "delimited" {
			n["delimiter"] = b.Delimiter
		}
		if b.Lines != "" {
			n["inlines"] = []Node{c.contentText(b)}
		}
	case "verse":
		n["form"] = form
		if form == "delimited" {
			n["delimiter"] = b.Delimiter
		}
		var parts []string
		for _, x := range b.Blocks {
			if p, ok := x.(*ast.Paragraph); ok {
				parts = append(parts, ast.PlainText(p.Content))
			}
		}
		if len(parts) > 0 {
			n["inlines"] = []Node{{"name": "text", "type": "string", "value": strings.Join(parts, "\n\n")}}
		}
	case "admonition":
		n["variant"] = strings.ToLower(b.Style)
		fallthrough
	default: // example, sidebar, open, quote
		n["form"], n["delimiter"] = "delimited", b.Delimiter // conformance: R-06 (a styled paragraph has no delimiter)
		if bl := c.blocks(b.Blocks); len(bl) > 0 {
			n["blocks"] = bl
		}
	}
	return n
}

// contentText is the text of a verbatim block with the location of its lines.
func (c *conv) contentText(b *ast.BlockNode) Node {
	kind := "text"
	if b.Name == "pass" {
		kind = "raw"
	}
	lines := strings.Split(b.Lines, "\n")
	first := b.Span.Start.Line
	if b.Form == "delimited" {
		first++
	}
	last := lines[len(lines)-1]
	sp := ast.Span{
		Start: ast.Position{File: b.Span.Start.File, Line: first, Col: 1},
		End:   ast.Position{File: b.Span.Start.File, Line: first + len(lines) - 1, Col: len(last) + 1},
	}
	return Node{"name": kind, "type": "string", "value": b.Lines, "location": c.loc(sp)}
}

func (c *conv) list(n Node, l *ast.List) Node {
	c.meta(n, &l.BlockMeta, false)
	n["marker"] = l.Marker
	var items []Node
	for _, it := range l.Items {
		in := Node{"type": "block", "marker": l.Marker, "location": c.loc(it.Span)}
		rest := it.Blocks
		principal := []Node{}
		if len(rest) > 0 {
			if p, ok := rest[0].(*ast.Paragraph); ok {
				principal, rest = c.inlines(p.Content), rest[1:]
			}
		}
		in["principal"] = principal
		if bl := c.blocks(rest); len(bl) > 0 {
			in["blocks"] = bl
		}
		if l.Variant == "description" {
			in["name"] = "dlistItem"
			terms := make([][]Node, 0, len(it.Terms))
			for _, t := range it.Terms {
				terms = append(terms, c.inlines(t))
			}
			in["terms"] = terms
		} else {
			in["name"] = "listItem"
		}
		items = append(items, in)
	}
	n["items"] = items
	if l.Variant == "description" {
		n["name"] = "dlist"
	} else {
		n["name"], n["variant"] = "list", l.Variant
	}
	return n
}

func (c *conv) inlines(in ast.Inlines) []Node {
	out := []Node{}
	for _, x := range in {
		out = append(out, c.inline(x)...)
	}
	return out
}

func (c *conv) span(x ast.Inline, variant string, un bool, content ast.Inlines) Node {
	form := "constrained"
	if un {
		form = "unconstrained"
	}
	return Node{"name": "span", "type": "inline", "variant": variant, "form": form, "inlines": c.inlines(content), "location": c.loc(x.Pos())}
}

func (c *conv) text(x ast.Inline, kind, v string) Node {
	return Node{"name": kind, "type": "string", "value": v, "location": c.loc(x.Pos())}
}

func (c *conv) inline(x ast.Inline) []Node {
	switch x := x.(type) {
	case *ast.Text:
		return []Node{c.text(x, "text", x.Value)}
	case *ast.Strong:
		return []Node{c.span(x, "strong", x.Unconstrained, x.Content)}
	case *ast.Emphasis:
		return []Node{c.span(x, "emphasis", x.Unconstrained, x.Content)}
	case *ast.Monospace:
		return []Node{c.span(x, "code", x.Unconstrained, x.Content)}
	case *ast.Mark:
		return []Node{c.span(x, "mark", x.Unconstrained, x.Content)}
	case *ast.Link:
		content := x.Content
		if len(content) == 0 {
			content = ast.Inlines{&ast.Text{Span: x.Span, Value: strings.TrimPrefix(x.Target, "mailto:")}}
		}
		return []Node{{"name": "ref", "type": "inline", "variant": "link", "target": x.Target, "inlines": c.inlines(content), "location": c.loc(x.Pos())}}
	case *ast.Xref:
		target := x.Target
		return []Node{{"name": "ref", "type": "inline", "variant": "xref", "target": target, "inlines": c.inlines(x.Content), "location": c.loc(x.Pos())}}
	case *ast.Passthrough, *ast.Stem:
		return []Node{c.text(x, "raw", ast.PlainText(ast.Inlines{x}))}
	case *ast.LineBreak:
		return []Node{c.text(x, "text", "\n")}
	case *ast.Superscript: // conformance: R-01
		return c.inlines(x.Content)
	case *ast.Subscript: // conformance: R-01
		return c.inlines(x.Content)
	case *ast.Anchor, *ast.Footnote, *ast.Image:
		c.note(x.Pos(), "asg.omitted", "a %s has no place in the ASG", x.Kind()) // conformance: R-01
		return nil
	case *ast.IndexTerm:
		if x.Visible {
			return []Node{c.text(x, "text", x.Terms[len(x.Terms)-1])}
		}
		return nil
	default:
		if s := ast.PlainText(ast.Inlines{x}); s != "" { // conformance: R-01
			return []Node{c.text(x, "text", s)}
		}
		return nil
	}
}
