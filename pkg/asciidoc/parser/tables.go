package parser

import (
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/dihedron/galley/internal/preprocessor"
	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// Limits on tables (threat T-03).
const (
	maxColumns   = 1000
	maxSpan      = 1000
	maxTableCell = 1 << 20
)

var (
	colSpecRx  = regexp.MustCompile(`^(?:(\d+)\*)?([<^>])?(?:\.([<^>]))?(\d+|~)?([a-z])?$`)
	cellSpecRx = regexp.MustCompile(`^(?:(\d+)?(?:\.(\d+))?([+*]))?([<^>])?(?:\.([<^>]))?([a-z])?$`)
	blankRunRx = regexp.MustCompile(`\n[ \t]*\n`)
)

var (
	alignNames  = map[string]string{"<": "left", "^": "center", ">": "right"}
	valignNames = map[string]string{"<": "top", "^": "middle", ">": "bottom"}
	styleNames  = map[string]string{"a": "asciidoc", "e": "emphasis", "h": "header", "l": "literal", "m": "monospaced", "s": "strong", "v": "verse"}
)

// rawCell is a cell as read, before the rows are made.
type rawCell struct {
	text    string
	pos     func(int) ast.Position // offset of text -> source position
	line    preprocessor.Line      // where it starts
	dup     int
	colspan int
	rowspan int
	align   string
	valign  string
	style   string
	first   bool // starts on the first line (PSV)
}

// parseCols reads the cols attribute.
func parseCols(spec string) ([]ast.Column, bool) {
	if n, err := strconv.Atoi(strings.TrimSpace(spec)); err == nil { // "3": three equal columns
		if n < 1 || n > maxColumns {
			return nil, false
		}
		cols := make([]ast.Column, n)
		for i := range cols {
			cols[i].Width = 1
		}
		return cols, true
	}
	var cols []ast.Column
	for _, part := range strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == ';' }) {
		m := colSpecRx.FindStringSubmatch(strings.TrimSpace(part))
		if m == nil {
			return nil, false
		}
		n := 1
		if m[1] != "" {
			v, err := strconv.Atoi(m[1])
			if err != nil || v < 1 || v > maxColumns {
				return nil, false
			}
			n = v
		}
		if m[5] != "" && m[5] != "d" && styleNames[m[5]] == "" {
			return nil, false
		}
		c := ast.Column{Width: 1, Align: alignNames[m[2]], VAlign: valignNames[m[3]], Style: styleNames[m[5]]}
		if m[4] == "~" {
			c.Width = 0
		} else if m[4] != "" {
			c.Width, _ = strconv.Atoi(m[4])
		}
		if len(cols)+n > maxColumns {
			return nil, false
		}
		for i := 0; i < n; i++ {
			cols = append(cols, c)
		}
	}
	return cols, len(cols) > 0
}

// table reads a table whose opening delimiter is at the current line.
func (p *parser) table(open preprocessor.Line) ast.Block {
	if p.depth >= maxBlockDepth {
		p.diag(lineSpan(open), "limit.depth", "tables nested deeper than %d: read as text", maxBlockDepth)
		return nil
	}
	p.next()
	meta := p.takeMeta()
	positional(&meta, 1)
	var lines []preprocessor.Line
	closed := false
	for {
		l, ok := p.next()
		if !ok {
			break
		}
		if l.Text == open.Text {
			closed = true
			break
		}
		if commentRx.MatchString(l.Text) { // comment lines are not cell text
			continue
		}
		lines = append(lines, l)
	}
	if !closed {
		p.diag(lineSpan(open), "block.open", "the table is never closed: expected %q", open.Text)
	}
	t := &ast.Table{Span: lineSpan(open), BlockMeta: meta}
	t.Span.End = p.lastSpan().End

	format := map[byte]string{'|': "psv", '!': "psv", ',': "csv", ':': "dsv"}[open.Text[0]]
	if f, ok := meta.Attributes["format"]; ok {
		switch f {
		case "psv", "csv", "dsv":
			format = f
		default:
			p.diag(lineSpan(open), "table.format", "unknown table format %q: use psv, csv or dsv", f)
		}
	}
	t.Format = format
	var cols []ast.Column
	if c, ok := meta.Attributes["cols"]; ok {
		var good bool
		if cols, good = parseCols(c); !good {
			p.diag(lineSpan(open), "table.cols", "cols=%q is not a list of at most %d columns", c, maxColumns)
			cols = nil
		}
	}
	has := func(o string) bool {
		for _, x := range meta.Options {
			if x == o {
				return true
			}
		}
		_, ok := meta.Attributes[o+"-option"]
		return ok
	}

	var cells []*rawCell
	implicitHeader := false
	if format == "psv" {
		sep := "|"
		if open.Text[0] == '!' {
			sep = "!"
		}
		if s := meta.Attributes["separator"]; s != "" {
			sep = s
		}
		cells = p.psvCells(open, lines, sep)
		implicitHeader = len(lines) > 1 && !isBlank(lines[0].Text) && isBlank(lines[1].Text)
	} else {
		sep := map[string]string{"csv": ",", "dsv": ":"}[format]
		if s := meta.Attributes["separator"]; s != "" {
			sep = s
		}
		cells = p.recordCells(format, sep, lines)
	}

	n := len(cols)
	if n == 0 { // the width of the first line, or of the first record
		for _, c := range cells {
			if c.first {
				n += c.dup * c.colspan
			}
		}
	}
	n = max(1, min(n, maxColumns))
	if len(cols) == 0 {
		cols = make([]ast.Column, n)
		for i := range cols {
			cols[i].Width = 1
		}
	}
	t.Columns = cols
	rows := p.flow(open, cells, cols)

	header := has("header") || (!has("noheader") && implicitHeader)
	if header && len(rows) > 0 {
		t.Header, rows = rows[:1], rows[1:]
	}
	if has("footer") && len(rows) > 0 {
		t.Footer, rows = rows[len(rows)-1:], rows[:len(rows)-1]
	}
	t.Body = rows
	return t
}

// linePos returns a function mapping an offset of the text of lines, joined
// by newlines, to a source position.
func linePos(lines []preprocessor.Line) func(int) ast.Position {
	starts := make([]int, len(lines))
	size := 0
	for i, l := range lines {
		starts[i] = size
		size += len(l.Text) + 1
	}
	return func(off int) ast.Position {
		i := sort.Search(len(starts), func(i int) bool { return starts[i] > off }) - 1
		if i < 0 {
			i = 0
		}
		if len(lines) == 0 {
			return ast.Position{}
		}
		return ast.Position{File: lines[i].File, Line: lines[i].No, Col: 1 + off - starts[i]}
	}
}

// psvCells splits the text of the table at the separators.
func (p *parser) psvCells(open preprocessor.Line, lines []preprocessor.Line, sep string) []*rawCell {
	var sb strings.Builder
	for i, l := range lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString(l.Text)
	}
	text := sb.String()
	pos := linePos(lines)
	// the cells that start on the first line that is not blank are the first row
	firstStart, firstEnd := 0, len(text)
	off := 0
	for _, l := range lines {
		if !isBlank(l.Text) {
			firstStart, firstEnd = off, off+len(l.Text)
			break
		}
		off += len(l.Text) + 1
	}
	// the offsets of the separators that are not escaped
	var seps []int
	for i := 0; i+len(sep) <= len(text); {
		j := strings.Index(text[i:], sep)
		if j < 0 {
			break
		}
		j += i
		if j > 0 && text[j-1] == '\\' {
			i = j + len(sep)
			continue
		}
		seps = append(seps, j)
		i = j + len(sep)
	}
	if len(seps) == 0 {
		if strings.TrimSpace(text) != "" {
			p.diag(lineSpan(open), "table.text", "the table has text and no cell")
		}
		return nil
	}
	if strings.TrimSpace(text[:seps[0]]) != "" {
		// the text before the first separator may end in the spec of the first cell
		if _, _, ok := trailingSpec(text[:seps[0]]); !ok || strings.TrimSpace(trimSpecText(text[:seps[0]])) != "" {
			p.diag(lineSpan(open), "table.text", "text before the first cell is ignored")
		}
	}
	var cells []*rawCell
	spec := specOf(text[:seps[0]])
	for k, at := range seps {
		end := len(text)
		if k+1 < len(seps) {
			end = seps[k+1]
		}
		chunk := text[at+len(sep) : end]
		next := cellSpec{}
		if k+1 < len(seps) {
			chunk, next = splitTrailingSpec(chunk)
		}
		start := at + len(sep)
		lead := len(chunk) - len(strings.TrimLeft(chunk, " \t\r\n"))
		body := strings.TrimSpace(chunk)
		body = strings.ReplaceAll(body, "\\"+sep, sep)
		if spec.dup > maxSpan || spec.colspan > maxSpan || spec.rowspan > maxSpan {
			p.diag(lineSpan(open), "limit.span", "a cell count above %d is clamped", maxSpan)
			spec.dup, spec.colspan, spec.rowspan = min(spec.dup, maxSpan), min(spec.colspan, maxSpan), min(spec.rowspan, maxSpan)
		}
		c := &rawCell{text: body, dup: 1, colspan: max(spec.colspan, 1), rowspan: max(spec.rowspan, 1),
			align: spec.align, valign: spec.valign, style: spec.style, first: at >= firstStart && at < firstEnd}
		base := start + lead
		c.pos = func(off int) ast.Position { return pos(base + off) }
		c.line = lines[0]
		if spec.dup > 1 {
			c.dup = spec.dup
		}
		cells = append(cells, c)
		spec = next
	}
	return cells
}

type cellSpec struct {
	colspan, rowspan, dup int
	align, valign, style  string
}

// specOf reads the spec that ends text, if there is one.
func specOf(text string) cellSpec {
	_, s, _ := trailingSpec(text)
	return s
}

func trimSpecText(text string) string {
	t, _, _ := trailingSpec(text)
	return t
}

// splitTrailingSpec removes the spec of the next cell from the end of a chunk.
func splitTrailingSpec(chunk string) (string, cellSpec) {
	t, s, _ := trailingSpec(chunk)
	return t, s
}

// trailingSpec finds a cell spec at the very end of text, after white space or
// at its start, and returns the text without it.
func trailingSpec(text string) (string, cellSpec, bool) {
	i := len(text)
	for i > 0 && text[i-1] != ' ' && text[i-1] != '\t' && text[i-1] != '\n' && text[i-1] != '\r' {
		i--
	}
	tok := text[i:]
	if tok == "" {
		return text, cellSpec{}, false
	}
	m := cellSpecRx.FindStringSubmatch(tok)
	if m == nil {
		return text, cellSpec{}, false
	}
	var s cellSpec
	if m[3] != "" {
		a, _ := strconv.Atoi(m[1])
		b, _ := strconv.Atoi(m[2])
		if m[3] == "*" {
			s.dup = a
		} else {
			s.colspan, s.rowspan = a, b
		}
	}
	if m[6] != "" && m[6] != "d" && styleNames[m[6]] == "" { // not a style letter: it is text
		return text, cellSpec{}, false
	}
	s.align, s.valign, s.style = alignNames[m[4]], valignNames[m[5]], styleNames[m[6]]
	return text[:i], s, true
}

// recordCells reads CSV or DSV records into cells.
func (p *parser) recordCells(format, sep string, lines []preprocessor.Line) []*rawCell {
	var cells []*rawCell
	firstRecord := true
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if isBlank(l.Text) {
			continue
		}
		var fields []string
		if format == "csv" {
			text := l.Text // a quoted field may run over lines
			for strings.Count(text, `"`)%2 == 1 && i+1 < len(lines) {
				i++
				text += "\n" + lines[i].Text
			}
			fields = splitCSV(text, sep)
		} else {
			fields = splitDSV(l.Text, sep)
		}
		for _, f := range fields {
			f = strings.TrimSpace(f)
			ln := l
			c := &rawCell{text: f, dup: 1, colspan: 1, rowspan: 1, line: ln, first: firstRecord}
			c.pos = func(off int) ast.Position {
				return ast.Position{File: ln.File, Line: ln.No + strings.Count(f[:min(off, len(f))], "\n"), Col: 1 + off}
			}
			cells = append(cells, c)
		}
		firstRecord = false
	}
	return cells
}

// splitCSV splits one record on sep outside quotes; "" in quotes is a quote.
func splitCSV(s, sep string) []string {
	var out []string
	var cur strings.Builder
	inQ := false
	for i := 0; i < len(s); {
		switch {
		case inQ && strings.HasPrefix(s[i:], `""`):
			cur.WriteByte('"')
			i += 2
		case s[i] == '"':
			inQ = !inQ
			i++
		case !inQ && strings.HasPrefix(s[i:], sep):
			out = append(out, cur.String())
			cur.Reset()
			i += len(sep)
		default:
			cur.WriteByte(s[i])
			i++
		}
	}
	return append(out, cur.String())
}

// splitDSV splits one record on sep; a backslash before it makes it literal.
func splitDSV(s, sep string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(s); {
		switch {
		case s[i] == '\\' && strings.HasPrefix(s[i+1:], sep):
			cur.WriteString(sep)
			i += 1 + len(sep)
		case strings.HasPrefix(s[i:], sep):
			out = append(out, cur.String())
			cur.Reset()
			i += len(sep)
		default:
			cur.WriteByte(s[i])
			i++
		}
	}
	return append(out, cur.String())
}

// flow puts the cells in rows of len(cols) columns, honouring row spans.
func (p *parser) flow(open preprocessor.Line, raw []*rawCell, cols []ast.Column) []*ast.Row {
	n := len(cols)
	occ := make([]int, n)
	blocked := make([]bool, n)
	var rows []*ast.Row
	var cur *ast.Row
	col := 0
	startRow := func() {
		cur, col = &ast.Row{}, 0
		for c := range occ {
			blocked[c] = occ[c] > 0
			if blocked[c] {
				occ[c]--
			}
		}
	}
	endRow := func() {
		rows = append(rows, cur)
		startRow()
	}
	skip := func() {
		for col < n && blocked[col] {
			col++
		}
	}
	startRow()
	warned := false
	for _, rc := range raw {
		for d := 0; d < rc.dup; d++ {
			if p.cells >= maxTableCell {
				if !warned {
					p.diag(lineSpan(open), "limit.cells", "more than %d table cells in the document: the rest is ignored", maxTableCell)
				}
				p.stopped = true
				rows = append(rows, cur)
				return rows
			}
			p.cells++
			skip()
			if col >= n {
				endRow()
				skip()
			}
			cs := rc.colspan
			if col+cs > n {
				p.diag(lineSpan(rc.line), "table.span", "a cell spans %d columns from column %d of %d: clamped", cs, col+1, n)
				cs = n - col
			}
			cell := p.makeCell(rc, cols[col])
			if cs > 1 {
				cell.ColSpan = cs
			}
			if rc.rowspan > 1 {
				cell.RowSpan = rc.rowspan
				for c := col; c < col+cs; c++ {
					occ[c] = rc.rowspan - 1
				}
			}
			cur.Cells = append(cur.Cells, cell)
			col += cs
			skip()
			if col >= n {
				endRow()
			}
		}
	}
	// the last row: fill it up
	if len(cur.Cells) > 0 {
		short := false
		for ; col < n; col++ {
			if !blocked[col] {
				short = true
				cur.Cells = append(cur.Cells, &ast.Cell{})
			}
		}
		if short {
			p.diag(lineSpan(open), "table.short", "the last row has fewer cells than the %d columns: padded", n)
		}
		rows = append(rows, cur)
	}
	return rows
}

// makeCell builds a cell from its raw text.
func (p *parser) makeCell(rc *rawCell, col ast.Column) *ast.Cell {
	span := lineSpan(rc.line)
	span.Start = rc.pos(0)
	cell := &ast.Cell{Span: span, Align: rc.align, VAlign: rc.valign, Style: rc.style}
	style := rc.style
	if style == "" {
		style = col.Style
	}
	text := rc.text
	if text == "" {
		return cell
	}
	switch style {
	case "asciidoc":
		cell.Blocks = p.subBlocks(text, rc.pos(0))
	case "literal":
		cell.Blocks = ast.Blocks{&ast.BlockNode{Span: span, Name: "literal", Lines: text}}
	default:
		off := 0
		for _, chunk := range blankRunRx.Split(text, -1) {
			at := strings.Index(text[off:], chunk) + off
			off = at + len(chunk)
			if strings.TrimSpace(chunk) == "" {
				continue
			}
			lead := len(chunk) - len(strings.TrimLeft(chunk, " \t\n"))
			base := at + lead
			s := ast.Span{Start: rc.pos(base), End: rc.pos(base + len(strings.TrimSpace(chunk)))}
			para := &ast.Paragraph{Span: s}
			para.Content = p.inlinesAt(strings.TrimSpace(chunk), func(o int) ast.Position { return rc.pos(base + o) })
			cell.Blocks = append(cell.Blocks, para)
		}
	}
	return cell
}

// subBlocks parses the text of an "a" cell as blocks of their own.
func (p *parser) subBlocks(text string, at ast.Position) ast.Blocks {
	if p.depth >= maxBlockDepth {
		p.diag(ast.Span{Start: at, End: at}, "limit.depth", "cells nested deeper than %d: read as text", maxBlockDepth)
		return ast.Blocks{&ast.Paragraph{Span: ast.Span{Start: at, End: at}, Content: p.inlinesAt(text, func(o int) ast.Position { return ast.Position{File: at.File, Line: at.Line, Col: at.Col + o} })}}
	}
	q := &parser{ctx: p.ctx, o: p.o, file: p.file, attrs: p.attrs, inl: p.inl, ids: p.ids, depth: p.depth + 1, cells: p.cells, blocks: p.blocks}
	po := p.o.Preprocessor
	po.Attrs, po.Root, po.Mode, po.FirstLine = attrView{q}, nil, p.o.Mode, at.Line
	q.pre = preprocessor.New(at.File, []byte(text), po)
	blocks := q.sectionBlocks(-1, "")
	p.diags = append(p.diags, q.diags...)
	for _, d := range q.pre.Diagnostics() {
		p.diags = append(p.diags, Diagnostic{
			Span: ast.Span{Start: ast.Position{File: d.File, Line: d.Line, Col: 1}, End: ast.Position{File: d.File, Line: d.Line, Col: 1}},
			Code: d.Code, Message: d.Message,
		})
	}
	p.cells, p.blocks = q.cells, q.blocks
	if q.stopped {
		p.stopped = true
	}
	return blocks
}
