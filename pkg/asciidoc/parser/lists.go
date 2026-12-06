package parser

import (
	"regexp"
	"strings"

	"github.com/dihedron/galley/internal/preprocessor"
	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

var calloutRx = regexp.MustCompile(`^<(\d+|\.)>\s+(\S.*)$`)

// marker is a list line: the kind of list, the key that tells lists of the
// same kind apart ("*", "**", ".", "1.", "::"), the term of a description
// item and the text after the marker.
type marker struct {
	variant string
	key     string
	term    string
	text    string
	checked *bool
}

// listMarker reads a line as an item of a list.
func listMarker(line string) (marker, bool) {
	if strings.HasPrefix(line, "//") && !strings.HasPrefix(line, "///") {
		return marker{}, false
	}
	if m := unorderedRx.FindStringSubmatch(line); m != nil {
		mk := marker{variant: "unordered", key: m[1], text: m[2]}
		if c := checkRx.FindStringSubmatch(m[2]); c != nil {
			v := c[1] != " "
			mk.checked, mk.text = &v, c[2]
		}
		return mk, true
	}
	if m := orderedRx.FindStringSubmatch(line); m != nil {
		key := m[1]
		switch {
		case key[0] >= '0' && key[0] <= '9':
			key = "1."
		case key[0] >= 'a' && key[0] <= 'z':
			key = "a."
		case key[0] >= 'A' && key[0] <= 'Z':
			key = "A."
		}
		return marker{variant: "ordered", key: key, text: m[2]}, true
	}
	if m := calloutRx.FindStringSubmatch(line); m != nil {
		return marker{variant: "callout", key: "<>", text: m[2]}, true
	}
	return descriptionMarker(line)
}

// descriptionMarker reads "term:: text", ":::", "::::" and ";;".
func descriptionMarker(line string) (marker, bool) {
	for from := 0; from < len(line); {
		i := strings.IndexAny(line[from:], ":;")
		if i < 0 {
			return marker{}, false
		}
		i += from
		c := line[i]
		run := 0
		for i+run < len(line) && line[i+run] == c {
			run++
		}
		ok := (c == ':' && run >= 2 && run <= 4) || (c == ';' && run == 2)
		end := i + run
		if ok && (end == len(line) || line[end] == ' ' || line[end] == '\t') {
			term := strings.TrimSpace(line[:i])
			if term == "" || (term[0] == '[' && !strings.HasPrefix(term, "[[")) {
				return marker{}, false
			}
			return marker{variant: "description", key: strings.Repeat(string(c), run), term: term,
				text: strings.TrimSpace(line[end:])}, true
		}
		from = i + run
	}
	return marker{}, false
}

func (m marker) id() string { return m.variant[:1] + m.key }

// startsBlock reports whether a line, in the text of an item, begins
// something else than more text.
func startsBlock(l preprocessor.Line) bool {
	if l.Synthetic || l.Text == "+" || isBlank(l.Text) || delimiterRx.MatchString(l.Text) ||
		anchorRx.MatchString(l.Text) || attrsRx.MatchString(l.Text) || blockTRx.MatchString(l.Text) {
		return true
	}
	_, ok := listMarker(l.Text)
	return ok
}

// list reads a list whose first item is at the current line.
func (p *parser) list(first marker) ast.Block {
	start, _ := p.peek()
	meta := p.takeMeta()
	positional(&meta, 1)
	l := &ast.List{Span: lineSpan(start), BlockMeta: meta, Variant: first.variant, Marker: first.key}
	id := first.id()
	p.markers = append(p.markers, id)
	defer func() { p.markers = p.markers[:len(p.markers)-1] }()
	for !p.stopped {
		line, ok := p.peek()
		if !ok {
			break
		}
		m, ok := listMarker(line.Text)
		if !ok || m.id() != id {
			break
		}
		p.blocks++
		if p.blocks > p.o.MaxBlocks {
			p.diag(lineSpan(line), "limit.blocks", "more than %d blocks: the rest is ignored", p.o.MaxBlocks)
			p.stopped = true
			break
		}
		l.Items = append(l.Items, p.item(line, m))
		// after blank lines the list goes on only with an item of its own
		next, n, ok := p.nextNonBlank()
		if !ok {
			break
		}
		nm, isMarker := listMarker(next.Text)
		if !isMarker || nm.id() != id {
			break
		}
		for ; n > 0; n-- {
			p.next()
		}
	}
	l.Span.End = p.lastSpan().End
	return l
}

// item reads one item: its text, then what is attached to it.
func (p *parser) item(line preprocessor.Line, m marker) *ast.ListItem {
	p.next()
	it := &ast.ListItem{Span: lineSpan(line), Checked: m.checked}
	if m.variant == "description" {
		col := strings.Index(line.Text, m.term) + 1
		it.Terms = []ast.Inlines{p.inlines(line, col, m.term)}
		for m.text == "" { // more terms of the same item, one on each line
			next, ok := p.peek()
			if !ok {
				break
			}
			nm, isTerm := descriptionMarker(next.Text)
			if !isTerm || nm.key != m.key {
				break
			}
			p.next()
			it.Terms = append(it.Terms, p.inlines(next, strings.Index(next.Text, nm.term)+1, nm.term))
			line, m = next, nm
		}
	}
	// the text starts after the marker
	textCol := len(line.Text) - len(m.text) + 1
	lines := []preprocessor.Line{}
	var cols []int // the characters of each source line before its text
	if m.text != "" {
		lines = append(lines, preprocessor.Line{Text: m.text, File: line.File, No: line.No})
		cols = append(cols, textCol-1)
	}
	for {
		l, ok := p.peek()
		if !ok || startsBlock(l) {
			break
		}
		p.next()
		if commentRx.MatchString(l.Text) {
			continue
		}
		lines = append(lines, preprocessor.Line{Text: strings.TrimSpace(l.Text), File: l.File, No: l.No})
		cols = append(cols, len(l.Text)-len(strings.TrimLeft(l.Text, " \t")))
	}
	if len(lines) > 0 {
		span := lineSpan(lines[0])
		span.Start.Col = textCol
		span.End = lineSpan(lines[len(lines)-1]).End
		para := &ast.Paragraph{Span: span}
		para.Content = p.inlinesAt(joinLines(lines), p.locatorAt(lines, cols, 0, span))
		it.Blocks = append(it.Blocks, para)
	}
	p.attach(it)
	it.Span.End = p.lastSpan().End
	return it
}

func joinLines(lines []preprocessor.Line) string {
	parts := make([]string, len(lines))
	for i, l := range lines {
		parts[i] = l.Text
	}
	return strings.Join(parts, "\n")
}

// attach reads what belongs to the item after its text: nested lists and
// blocks joined by a "+" line.
func (p *parser) attach(it *ast.ListItem) {
	for !p.stopped {
		l, n, ok := p.nextNonBlank()
		if !ok {
			return
		}
		if m, isMarker := listMarker(l.Text); isMarker {
			id := m.id()
			for _, open := range p.markers {
				if open == id { // an item of this list or of an enclosing one
					return
				}
			}
			if len(p.markers) >= maxListDepth {
				return
			}
			for ; n > 0; n-- {
				p.next()
			}
			p.blocks++
			it.Blocks = append(it.Blocks, p.list(m))
			continue
		}
		if n > 0 && (l.Text[0] == ' ' || l.Text[0] == '\t') { // an indented paragraph after a blank line
			for ; n > 0; n-- {
				p.next()
			}
			p.blocks++
			it.Blocks = append(it.Blocks, p.block(l))
			continue
		}
		if n > 0 || l.Text != "+" {
			return
		}
		p.next() // the "+"
		for {    // metadata of the attached block
			c, ok := p.peek()
			if !ok || (!p.skipComment(c) && !p.metadata(c)) {
				break
			}
		}
		c, ok := p.peek()
		if !ok || isBlank(c.Text) {
			return
		}
		p.blocks++
		it.Blocks = append(it.Blocks, p.block(c))
	}
}
