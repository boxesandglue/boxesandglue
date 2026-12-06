package inline

import (
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

type attrs map[string]string

func (a attrs) Get(n string) (string, bool) { v, ok := a[n]; return v, ok }

// show writes the tree as a bracketed string: [strong ...], [em ...], [code ...], <br>.
func show(in ast.Inlines) string {
	var sb strings.Builder
	for _, n := range in {
		switch n := n.(type) {
		case *ast.Text:
			sb.WriteString(n.Value)
		case *ast.Strong:
			sb.WriteString("[strong" + roles(n.Roles) + " " + show(n.Content) + "]")
		case *ast.Emphasis:
			sb.WriteString("[em" + roles(n.Roles) + " " + show(n.Content) + "]")
		case *ast.Monospace:
			sb.WriteString("[code" + roles(n.Roles) + " " + show(n.Content) + "]")
		case *ast.Mark:
			sb.WriteString("[mark" + roles(n.Roles) + " " + show(n.Content) + "]")
		case *ast.Superscript:
			sb.WriteString("[sup " + show(n.Content) + "]")
		case *ast.Subscript:
			sb.WriteString("[sub " + show(n.Content) + "]")
		case *ast.Link:
			sb.WriteString("[link " + n.Target + opt(show(n.Content)) + attrs2(n.Attributes) + "]")
		case *ast.Xref:
			sb.WriteString("[xref " + n.Target + opt(show(n.Content)) + "]")
		case *ast.Anchor:
			sb.WriteString("[anchor " + n.ID + opt(n.Reftext) + "]")
		case *ast.Image:
			sb.WriteString("[image " + n.Target + opt(n.Alt) + attrs2(n.Attributes) + "]")
		case *ast.Footnote:
			id := ""
			if n.ID != "" {
				id = ":" + n.ID
			}
			sb.WriteString("[fn" + id + opt(show(n.Content)) + "]")
		case *ast.IndexTerm:
			v := ""
			if n.Visible {
				v = "!"
			}
			sb.WriteString("[idx" + v + " " + strings.Join(n.Terms, ",") + "]")
		case *ast.Passthrough:
			sub := ""
			if n.Subs != "" {
				sub = ":" + n.Subs
			}
			sb.WriteString("[pass" + sub + " " + n.Value + "]")
		case *ast.Stem:
			nt := ""
			if n.Notation != "" {
				nt = ":" + n.Notation
			}
			sb.WriteString("[stem" + nt + " " + n.Value + "]")
		case *ast.UI:
			sb.WriteString("[" + n.Name + " " + strings.Join(n.Items, "|") + "]")
		case *ast.LineBreak:
			sb.WriteString("<br>")
		}
	}
	return sb.String()
}

func roles(r []string) string {
	if len(r) == 0 {
		return ""
	}
	return "." + strings.Join(r, ".")
}

func opt(s string) string {
	if s == "" {
		return ""
	}
	return " " + s
}

func attrs2(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(" " + k + "=" + m[k])
	}
	return sb.String()
}

func parse(t *testing.T, s string, a attrs) (string, []Diagnostic) {
	t.Helper()
	in, d := New(a, Options{}).Parse(s, nil)
	return show(in), d
}

func TestTable(t *testing.T) {
	a := attrs{"name": "World", "star": "*not strong*", "empty": ""}
	for _, tc := range []struct{ in, want string }{
		{"plain", "plain"},
		{"", ""},
		{"a *b* c", "a [strong b] c"},
		{"a _b_ c", "a [em b] c"},
		{"a `b` c", "a [code b] c"},
		{"*b*", "[strong b]"},
		{"(*b*)", "([strong b])"},
		{"*b*.", "[strong b]."},
		{"a**b**c", "a[strong b]c"},
		{"a__b__c", "a[em b]c"},
		{"a``b``c", "a[code b]c"},
		{"**a b**", "[strong a b]"},
		{"snake_case_name", "snake_case_name"},
		{"2*3*4", "2*3*4"},
		{"a * b * c", "a * b * c"},
		{"*a *", "*a *"},
		{"* a*", "* a*"},
		{"*unclosed", "*unclosed"},
		{"**unclosed", "**unclosed"},
		{"_*both*_", "[em *both*]"},
		{"*_both_*", "[strong [em both]]"},
		{"`*s*`", "[code [strong s]]"},
		{"*a* and *b*", "[strong a] and [strong b]"},
		{"*a\nb*", "[strong a\nb]"},
		{"+a *b* {name}+", "a *b* {name}"},
		{"x +a *b*+ y", "x a *b* y"},
		{"++a*b*++", "a*b*"},
		{"`+*x*+`", "[code *x*]"},
		{"1 + 2 + 3", "1 + 2 + 3"},
		{"a+b+c", "a+b+c"},
		{"+++raw+++", "[pass raw]"},
		{"Hello, {name}!", "Hello, World!"},
		{"{missing} stays", "{missing} stays"},
		{"[{empty}]", "[]"},
		{"{star}", "*not strong*"},
		{"*{name}*", "[strong World]"},
		{"{name", "{name"},
		{"{bad name}", "{bad name}"},
		{"(C) (R) (TM)", "© ® ™"},
		{"wait...", "wait…"},
		{"a -> b => c <- d <= e", "a → b ⇒ c ← d ⇐ e"},
		{"it's", "it’s"},
		{"'quoted'", "'quoted'"},
		{`\*not strong*`, "*not strong*"},
		{`\**not strong**`, "**not strong**"},
		{`\_x_`, "_x_"},
		{`\{name}`, "{name}"},
		{`\(C)`, "(C)"},
		{`\...`, "..."},
		{`\++x++`, "++x++"},
		{`a \ b`, `a \ b`},
		{`C:\dir\file`, `C:\dir\file`},
		{"one +\ntwo", "one<br>two"},
		{"one+\ntwo", "one+\ntwo"},
		{"end +", "end +"},
	} {
		got, d := parse(t, tc.in, a)
		if got != tc.want {
			t.Errorf("%q = %q, want %q (diagnostics %v)", tc.in, got, tc.want, d)
		}
	}
}

func TestReplacementsDoNotApplyInPassthrough(t *testing.T) {
	got, _ := parse(t, "+(C) ...+ (C)", nil)
	if got != "(C) ... ©" {
		t.Errorf("got %q", got)
	}
}

func TestSpans(t *testing.T) {
	pos := func(off int) ast.Position { return ast.Position{File: "f", Line: 7, Col: 10 + off} }
	in, _ := New(attrs{"n": "XY"}, Options{}).Parse("a *bc* {n}", pos)
	if len(in) != 3 {
		t.Fatalf("nodes: %s", show(in))
	}
	for i, want := range [][2]int{{10, 12}, {12, 16}, {16, 20}} {
		s := in[i].Pos()
		if s.Start.Col != want[0] || s.End.Col != want[1] || s.Start.Line != 7 {
			t.Errorf("node %d (%s) span %v..%v, want cols %v", i, in[i].Kind(), s.Start, s.End, want)
		}
	}
	strong := in[1].(*ast.Strong)
	if c := strong.Content[0].Pos(); c.Start.Col != 13 || c.End.Col != 15 {
		t.Errorf("content span %v", c)
	}
	// default positions: one line from column 1
	in, _ = New(nil, Options{}).Parse("x *y*", nil)
	if in[1].Pos().Start.Col != 3 || in[1].Pos().Start.Line != 1 {
		t.Errorf("default span %v", in[1].Pos())
	}
}

func TestHardBreakSpan(t *testing.T) {
	pos := func(off int) ast.Position { return ast.Position{Line: 1, Col: 1 + off} }
	in, _ := New(nil, Options{}).Parse("a +\nb", pos)
	if len(in) != 3 || in[1].Kind() != "line-break" || in[1].Pos().Start.Col != 2 {
		t.Errorf("tree %s %v", show(in), in)
	}
}

func TestDepthLimit(t *testing.T) {
	in, d := New(nil, Options{MaxDepth: 2}).Parse("**__``x``__**", nil)
	if len(d) != 1 || d[0].Code != "inline.depth" {
		t.Errorf("diagnostics %v", d)
	}
	if show(in) != "[strong [em [code x]]]" {
		t.Errorf("tree %s", show(in))
	}
	in, d = New(nil, Options{MaxDepth: 1}).Parse("**__``x``__**", nil)
	if len(d) != 1 || !strings.Contains(show(in), "``x``") {
		t.Errorf("tree %s, diagnostics %v", show(in), d)
	}
}

func TestExpansionLimit(t *testing.T) {
	p := New(attrs{"big": strings.Repeat("x", 1000)}, Options{MaxExpanded: 5000})
	in, d := p.Parse(strings.Repeat("{big}", 10), nil)
	if len(d) != 1 || !strings.Contains(show(in), "{big}") {
		t.Errorf("diagnostics %v, text %d bytes", d, len(show(in)))
	}
	if n := len(show(in)); n > 5000+5*5 {
		t.Errorf("expanded to %d bytes", n)
	}
	// the budget is shared by calls
	in, d = p.Parse("{big}", nil)
	if len(d) != 0 && !strings.Contains(show(in), "{big}") {
		t.Errorf("second call: %v", d)
	}
}

func TestWorkLimitKeepsTheScanLinear(t *testing.T) {
	for _, mark := range []string{"*", "_", "`", "+", "**", "__"} {
		src := strings.Repeat("a "+mark, 300_000)
		start := time.Now()
		in, d := New(nil, Options{}).Parse(src, nil)
		if el := time.Since(start); el > 15*time.Second {
			t.Errorf("%q: took %v", mark, el)
		}
		if ast.PlainText(in) == "" {
			t.Errorf("%q: no text", mark)
		}
		_ = d
	}
}
