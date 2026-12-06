package parser

import (
	"fmt"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

func cellText(c *ast.Cell) string {
	var parts []string
	for _, b := range c.Blocks {
		switch b := b.(type) {
		case *ast.Paragraph:
			parts = append(parts, ast.PlainText(b.Content))
		default:
			parts = append(parts, shape(ast.Blocks{b}))
		}
	}
	s := strings.Join(parts, "¶")
	if c.ColSpan > 1 {
		s += fmt.Sprintf("{c%d}", c.ColSpan)
	}
	if c.RowSpan > 1 {
		s += fmt.Sprintf("{r%d}", c.RowSpan)
	}
	if c.Style != "" {
		s += "{" + c.Style + "}"
	}
	if c.Align != "" {
		s += "{" + c.Align + "}"
	}
	if c.VAlign != "" {
		s += "{v" + c.VAlign + "}"
	}
	return s
}

func rowsText(rs []*ast.Row) string {
	var out []string
	for _, r := range rs {
		var cs []string
		for _, c := range r.Cells {
			cs = append(cs, cellText(c))
		}
		out = append(out, strings.Join(cs, "|"))
	}
	return strings.Join(out, " / ")
}

// table parses src, a document with one table, and describes it:
// "H: a|b  B: c|d / e|f  F: ..." with the column count first.
func table(t *testing.T, src string) (string, []Diagnostic) {
	t.Helper()
	doc, d := parse(t, src, Options{})
	if len(doc.Blocks) != 1 {
		t.Fatalf("blocks: %s", shape(doc.Blocks))
	}
	tb, ok := doc.Blocks[0].(*ast.Table)
	if !ok {
		t.Fatalf("not a table: %s", shape(doc.Blocks))
	}
	s := fmt.Sprintf("%d cols", len(tb.Columns))
	if len(tb.Header) > 0 {
		s += " H: " + rowsText(tb.Header)
	}
	s += " B: " + rowsText(tb.Body)
	if len(tb.Footer) > 0 {
		s += " F: " + rowsText(tb.Footer)
	}
	return s, d
}

func TestTablesPSV(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"simple":          {"|===\n|a |b\n|c |d\n|===", "2 cols B: a|b / c|d"},
		"one per line":    {"[cols=2*]\n|===\n|a\n|b\n|c\n|d\n|===", "2 cols B: a|b / c|d"},
		"cols number":     {"[cols=3]\n|===\n|xx |yy |zz\n|uu |vv |ww\n|===", "3 cols B: xx|yy|zz / uu|vv|ww"},
		"cols list":       {"[cols=\"1,2,3\"]\n|===\n|xx|yy|zz\n|uu|vv|ww\n|===", "3 cols B: xx|yy|zz / uu|vv|ww"},
		"cols semicolon":  {"[cols=\"1;2\"]\n|===\n|xx|yy\n|===", "2 cols B: xx|yy"},
		"implicit header": {"|===\n|h1 |h2\n\n|a |b\n|===", "2 cols H: h1|h2 B: a|b"},
		"no implicit":     {"|===\n|a |b\n|c |d\n|===", "2 cols B: a|b / c|d"},
		"noheader":        {"[%noheader]\n|===\n|h1 |h2\n\n|a |b\n|===", "2 cols B: h1|h2 / a|b"},
		"header option":   {"[%header]\n|===\n|h1 |h2\n|a |b\n|===", "2 cols H: h1|h2 B: a|b"},
		"header cols":     {"[options=\"header\",cols=2*]\n|===\n|h1\n|h2\n|a\n|b\n|===", "2 cols H: h1|h2 B: a|b"},
		"footer":          {"[%footer]\n|===\n|a |b\n|total |9\n|===", "2 cols B: a|b F: total|9"},
		"colspan":         {"|===\n2+|wide\n|a |b\n|===", "2 cols B: wide{c2} / a|b"},
		"rowspan":         {"|===\n.2+|tall |a\n|b\n|===", "2 cols B: tall{r2}|a / b"},
		"both spans":      {"|===\n2.2+|big |x\n|y\n|z |w |v\n|===", "3 cols B: big{c2}{r2}|x / y / z|w|v"},
		"duplicate":       {"|===\n3*|x\n|===", "3 cols B: x|x|x"},
		"align":           {"|===\n^|c >|r <|l\n|===", "3 cols B: c{center}|r{right}|l{left}"},
		"valign":          {"|===\n.>|b .^|m .<|t\n|===", "3 cols B: b{vbottom}|m{vmiddle}|t{vtop}"},
		"align both":      {"|===\n^.>|x |y\n|===", "2 cols B: x{center}{vbottom}|y"},
		"style letters":   {"|===\ne|emph s|strong m|mono l|lit\n|===", "4 cols B: emph{emphasis}|strong{strong}|mono{monospaced}|literal<lit>{literal}"},
		"col style":       {"[cols=\"1,1e\"]\n|===\n|xx|yy\n|===", "2 cols B: xx|yy"},
		"escaped sep":     {"|===\n|a\\|b |c\n|===", "2 cols B: a|b|c"},
		"multiline cell":  {"[cols=2*]\n|===\n|first\nsecond |x\n|===", "2 cols B: first\nsecond|x"},
		"paragraphs":      {"[cols=2*,options=noheader]\n|===\n|one\n\ntwo |x\n|===", "2 cols B: one¶two|x"},
		"inline":          {"|===\n|*bold* |_it_\n|===", "2 cols B: bold|it"},
		"empty cell":      {"|===\n| |x\n|===", "2 cols B: |x"},
		"comment lines":   {"[cols=2*]\n|===\n|xx |yy\n//|no |no\n|uu |vv\n|===", "2 cols B: xx|yy / uu|vv"},
		"longer delim":    {"|=====\n|a |b\n|=====", "2 cols B: a|b"},
		"text before":     {"|===\nignored |a |b\n|===", "2 cols B: a|b"},
		"asciidoc cell":   {"[cols=2*]\n|===\na|* one\n* two\n|x\n|===", "2 cols B: ul([p[one]] [p[two]]){asciidoc}|x"},
		"nested table":    {"|===\na|\n!===\n!i !j\n!===\n|x\n|===", "1 cols B: table{asciidoc} / x"},
		"short last row":  {"|===\n|a |b\n|c\n|===", "2 cols B: a|b / c|"},
	} {
		t.Run(name, func(t *testing.T) {
			got, d := table(t, tc.src)
			if got != tc.want {
				t.Errorf("got  %q\nwant %q\ndiagnostics %v", got, tc.want, d)
			}
		})
	}
}

func TestTableColumns(t *testing.T) {
	doc, _ := parse(t, "[cols=\"2,^.>3a,~,<e\"]\n|===\n|a|b|c|d\n|===", Options{})
	cols := doc.Blocks[0].(*ast.Table).Columns
	want := []ast.Column{{Width: 2}, {Width: 3, Align: "center", VAlign: "bottom", Style: "asciidoc"}, {}, {Width: 1, Align: "left", Style: "emphasis"}}
	if fmt.Sprint(cols) != fmt.Sprint(want) {
		t.Errorf("columns %+v\nwant    %+v", cols, want)
	}
	doc, _ = parse(t, "|===\n|a|b\n|===", Options{})
	if c := doc.Blocks[0].(*ast.Table).Columns; len(c) != 2 || c[0].Width != 1 {
		t.Errorf("default columns %+v", c)
	}
}

func TestTablesCSVAndDSV(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"csv":           {",===\na,b,c\n1,2,3\n,===", "3 cols B: a|b|c / 1|2|3"},
		"csv format":    {"[format=csv]\n|===\na,b\n1,2\n|===", "2 cols B: a|b / 1|2"},
		"csv quotes":    {",===\n\"a,b\",\"say \"\"hi\"\"\"\n1,2\n,===", "2 cols B: a,b|say \"hi\" / 1|2"},
		"csv newline":   {",===\n\"two\nlines\",x\n,===", "2 cols B: two\nlines|x"},
		"csv blank":     {",===\na,b\n\nc,d\n,===", "2 cols B: a|b / c|d"},
		"csv header":    {"[%header,format=csv]\n,===\nh1,h2\na,b\n,===", "2 cols H: h1|h2 B: a|b"},
		"csv sep":       {"[format=csv,separator=;]\n|===\na;b\n|===", "2 cols B: a|b"},
		"csv cols":      {"[format=csv,cols=\"1,1\"]\n|===\na,b,c,d\n|===", "2 cols B: a|b / c|d"},
		"dsv":           {":===\na:b\nc:d\n:===", "2 cols B: a|b / c|d"},
		"dsv escaped":   {":===\na\\:b:c\n:===", "2 cols B: a:b|c"},
		"dsv format":    {"[format=dsv]\n|===\na:b\n|===", "2 cols B: a|b"},
		"psv sep":       {"[separator=!]\n|===\n!a !b\n|===", "2 cols B: a|b"},
		"csv short":     {",===\na,b\nc\n,===", "2 cols B: a|b / c|"},
		"csv inline":    {",===\n*b*,_i_\n,===", "2 cols B: b|i"},
		"dsv inline":    {":===\n*b*:_i_\n:===", "2 cols B: b|i"},
		"csv one col":   {",===\na\nb\n,===", "1 cols B: a / b"},
		"csv quote end": {",===\n\"unclosed,x\n,===", "1 cols B: unclosed,x"},
	} {
		t.Run(name, func(t *testing.T) {
			got, d := table(t, tc.src)
			if got != tc.want {
				t.Errorf("got  %q\nwant %q\ndiagnostics %v", got, tc.want, d)
			}
		})
	}
}

func TestTableProblems(t *testing.T) {
	for name, src := range map[string]string{
		"unclosed":      "|===\n|a |b",
		"text before":   "|===\nstray |a\n|===",
		"short row":     "|===\n|a |b\n|c\n|===",
		"bad cols":      "[cols=\"x\"]\n|===\n|a\n|===",
		"huge dup":      "|===\n99999*|x\n|===",
		"span too wide": "|===\n|a |b\n5+|c\n|===",
		"bad format":    "[format=xml]\n|===\n|a\n|===",
	} {
		t.Run(name, func(t *testing.T) {
			_, d := parse(t, src, Options{})
			if len(d) == 0 {
				t.Error("no diagnostic")
			}
		})
	}
}

func TestTableLimits(t *testing.T) {
	// a million cells in one line of "1000*|" repeated is refused, quickly
	src := "|===\n" + strings.Repeat("1000*|x\n", 2000) + "|==="
	doc, d := parse(t, src, Options{})
	if len(d) == 0 {
		t.Error("cell count not limited")
	}
	if tb, ok := doc.Blocks[0].(*ast.Table); !ok || len(tb.Body) > 1100 {
		t.Errorf("table not bounded")
	}
	_, d = parse(t, "[cols=\"1000*\"]\n|===\n|a\n|===", Options{})
	for _, x := range d {
		if x.Code == "table.cols" {
			t.Errorf("1000 columns are allowed: %v", d)
		}
	}
	_, d = parse(t, "[cols=\"1001*\"]\n|===\n|a\n|===", Options{})
	if len(d) == 0 {
		t.Error("1001 columns accepted")
	}
}

func TestTableSpansAndMeta(t *testing.T) {
	doc, _ := parse(t, ".Caption\n[#t1.wide%autowidth,frame=none]\n|===\n|a\n|b\n|===", Options{})
	tb := doc.Blocks[0].(*ast.Table)
	if ast.PlainText(tb.Title) != "Caption" || tb.ID != "t1" || tb.Attributes["frame"] != "none" || tb.Format != "psv" {
		t.Errorf("meta %+v", tb.BlockMeta)
	}
	if tb.Span.Start.Line != 3 || tb.Span.End.Line != 6 {
		t.Errorf("span %v", tb.Span)
	}
	cell := tb.Body[0].Cells[0]
	if cell.Span.Start.Line != 4 {
		t.Errorf("cell span %v", cell.Span)
	}
	p := cell.Blocks[0].(*ast.Paragraph)
	if p.Content[0].Pos().Start.Line != 4 || p.Content[0].Pos().Start.Col != 2 {
		t.Errorf("text span %v", p.Content[0].Pos())
	}
}

func TestTableInListAndBlock(t *testing.T) {
	doc, _ := parse(t, "* item\n+\n|===\n|a |b\n|===\n* next", Options{})
	l := doc.Blocks[0].(*ast.List)
	if len(l.Items) != 2 || len(l.Items[0].Blocks) != 2 {
		t.Fatalf("shape %s", shape(doc.Blocks))
	}
	if _, ok := l.Items[0].Blocks[1].(*ast.Table); !ok {
		t.Error("table not attached to the item")
	}
	doc, _ = parse(t, "para\n|===\n|a\n|===", Options{})
	if len(doc.Blocks) != 2 {
		t.Errorf("a table delimiter ends the paragraph: %s", shape(doc.Blocks))
	}
}
