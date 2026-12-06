package inline

import (
	"strings"
	"testing"
	"time"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

func TestMacros(t *testing.T) {
	a := attrs{"u": "a.html", "cpp": "X"}
	for _, tc := range []struct{ name, in, want string }{
		// M-1 mark and roles
		{"M-1", "a #b# c", "a [mark b] c"},
		{"M-1", "a##b##c", "a[mark b]c"},
		{"M-1", "#a b#", "[mark a b]"},
		{"M-1", "[.big]*x*", "[strong.big x]"},
		{"M-1", "[.a.b]#x#", "[mark.a.b x]"},
		{"M-1", "[role]#x#", "[mark.role x]"},
		{"M-1", "[#id.r]_x_", "[em.r x]"},
		{"M-1", "[.r]`x`", "[code.r x]"},
		{"M-1", "[.x] *y*", "[.x] [strong y]"},
		{"M-1", "[.x]*y", "[.x]*y"},
		{"M-1", "[]*y*", "[][strong y]"},
		{"M-1", "&#169; issue #12", "&#169; issue #12"},
		// M-2 superscript and subscript
		{"M-2", "E=mc^2^", "E=mc[sup 2]"},
		{"M-2", "H~2~O", "H[sub 2]O"},
		{"M-2", "~a~ ~b~", "[sub a] [sub b]"},
		{"M-2", "a ^b c^", "a ^b c^"},
		{"M-2", "^^", "^^"},
		{"M-2", "x^y", "x^y"},
		// M-3 links
		{"M-3", "https://x.org", "[link https://x.org]"},
		{"M-3", "see https://x.org.", "see [link https://x.org]."},
		{"M-3", "(https://x.org/a)", "([link https://x.org/a])"},
		{"M-3", "https://x.org[X *y*]", "[link https://x.org X [strong y]]"},
		{"M-3", "https://x.org[T^]", "[link https://x.org T window=_blank]"},
		{"M-3", "ftp://h/f irc://h/c file:///etc", "[link ftp://h/f] [link irc://h/c] [link file:///etc]"},
		{"M-3", "link:a/b.html[T]", "[link a/b.html T]"},
		{"M-3", "link:x[]", "[link x]"},
		{"M-3", "link:{u}[T]", "[link a.html T]"},
		{"M-3", "link:a b[T]", "link:a b[T]"},
		{"M-3", "link:nobrackets", "link:nobrackets"},
		{"M-3", "mailto:a@b.org[Mail]", "[link mailto:a@b.org Mail]"},
		{"M-3", "mailto:a@b.org", "[link mailto:a@b.org a@b.org]"},
		{"M-3", "write to a@b.org now", "write to [link mailto:a@b.org a@b.org] now"},
		{"M-3", "@user and a@b and x@y.z", "@user and a@b and x@y.z"},
		{"M-3", "xhttps://x.org", "xhttps://x.org"},
		{"M-3", "http://", "http://"},
		{"M-3", "_https://x.org_", "[em [link https://x.org]]"},
		// M-4 xrefs
		{"M-4", "<<id>>", "[xref id]"},
		{"M-4", "<<id,See *here*>>", "[xref id See [strong here]]"},
		{"M-4", "xref:file.adoc#id[T]", "[xref file.adoc#id T]"},
		{"M-4", "<<id", "<<id"},
		{"M-4", "<<>>", "<<>>"},
		{"M-4", "a <- b", "a ← b"},
		// M-5 anchors
		{"M-5", "[[id]]", "[anchor id]"},
		{"M-5", "[[id,Ref]]", "[anchor id Ref]"},
		{"M-5", "anchor:id[Ref]", "[anchor id Ref]"},
		{"M-5", "[[1bad]]", "[[1bad]]"},
		{"M-5", "[[id", "[[id"},
		// M-6 images
		{"M-6", "image:a-b_c.png[]", "[image a-b_c.png a b c]"},
		{"M-6", "image:a.png[Alt,10,20]", "[image a.png Alt height=20 width=10]"},
		{"M-6", "image:a.png[Alt,link=x]", "[image a.png Alt link=x]"},
		{"M-6", `image:a.png["A, B"]`, "[image a.png A, B]"},
		{"M-6", "image::a.png[]", "image::a.png[]"},
		// M-7 footnotes
		{"M-7", "footnote:[Note *b*]", "[fn Note [strong b]]"},
		{"M-7", "footnote:n1[Text]", "[fn:n1 Text]"},
		{"M-7", "footnoteref:n1[Text]", "[fn:n1 Text]"},
		{"M-7", "footnoteref:[n1,Text]", "[fn:n1 Text]"},
		{"M-7", "footnote:n1[]", "[fn:n1]"},
		{"M-7", `footnote:[a \] b]`, "[fn a ] b]"},
		// M-8 index terms
		{"M-8", "((term))", "[idx! term]"},
		{"M-8", "(((a,b, c)))", "[idx a,b,c]"},
		{"M-8", "indexterm:[x,y]", "[idx x,y]"},
		{"M-8", "indexterm2:[x]", "[idx! x]"},
		{"M-8", "(( ))", "(( ))"},
		{"M-8", "((a", "((a"},
		// M-9 passthroughs and stem
		{"M-9", "+++<b>x</b>+++", "[pass <b>x</b>]"},
		{"M-9", "$$a*b*$$", "[pass a*b*]"},
		{"M-9", "pass:q,a[<u>x</u>]", "[pass:q,a <u>x</u>]"},
		{"M-9", "pass:[<u>]", "[pass <u>]"},
		{"M-9", "stem:[x^2]", "[stem x^2]"},
		{"M-9", `latexmath:[\alpha]`, `[stem:latexmath \alpha]`},
		{"M-9", "asciimath:[a]", "[stem:asciimath a]"},
		{"M-9", "+++x", "+++x"},
		{"M-9", "$$x", "$$x"},
		// M-10 dashes
		{"M-10", "a -- b", "a\u2009—\u2009b"},
		{"M-10", "-- b", "\u2009—\u2009b"},
		{"M-10", "a--b", "a—\u200bb"},
		{"M-10", "a---b", "a---b"},
		{"M-10", "a-b", "a-b"},
		// M-11 built-in attributes
		{"M-11", "{sp}{nbsp}|{vbar}{plus}", " \u00a0||+"},
		{"M-11", "{two-colons}{two-semicolons}{pp}", "::;;++"},
		{"M-11", "{cpp}", "X"},
		{"M-11", "{empty}x", "x"},
		{"M-11", "{lt}b{gt} {amp} {startsb}x{endsb}", "<b> & [x]"},
		{"M-11", "{asterisk}a{asterisk} {caret}{tilde}{backslash}", "*a* ^~\\"},
		{"M-11", "{lsquo}{rsquo}{ldquo}{rdquo}{deg}{apos}{quot}{brvbar}{zwsp}{wj}", "‘’“”°'\"¦\u200b\u2060"},
		// M-12 escapes
		{"M-12", `\link:x[T]`, "link:x[T]"},
		{"M-12", `\https://x.org`, "https://x.org"},
		{"M-12", `\<<id>>`, "<<id>>"},
		{"M-12", `\[[id]]`, "[[id]]"},
		{"M-12", `\((t))`, "((t))"},
		{"M-12", `\^a^`, "^a^"},
		{"M-12", `\~a~`, "~a~"},
		{"M-12", `\#a#`, "#a#"},
		{"M-12", `\image:a.png[]`, "image:a.png[]"},
		{"M-12", `\footnote:[x]`, "footnote:[x]"},
		{"M-12", `\+++x+++`, "+++x+++"},
		{"M-12", `\$$x$$`, "$$x$$"},
		{"M-12", `\ok`, `\ok`},
		// F-4 curved quotes
		{"F-4", "\"`a b`\"", "“a b”"},
		{"F-4", "'`a`' and \"`*b*`\"", "‘a’ and “[strong b]”"},
		{"F-4", "\"`open", "\"`open"},
		{"F-4", "say \"` x`\"", "say \"` x`\""},
		{"F-4", "a\"`b`\"", "a\"[code b]\""},
		{"F-4", "\"`a`\"b", "\"[code a]\"b"},
		{"F-4", "plain \"quotes\" and 'single'", "plain \"quotes\" and 'single'"},
		// M-13 bounds
		{"M-13", `link:x[a\]b]`, "[link x a]b]"},
	} {
		got, d := parse(t, tc.in, a)
		if got != tc.want {
			t.Errorf("%s %q = %q, want %q (diagnostics %v)", tc.name, tc.in, got, tc.want, d)
		}
	}
}

func TestUIMacros(t *testing.T) {
	on := attrs{"experimental": ""}
	for _, tc := range []struct{ in, want string }{
		{"press kbd:[Ctrl+Alt+T]", "press [kbd Ctrl|Alt|T]"},
		{"kbd:[+]", "[kbd +]"},
		{"btn:[OK]", "[btn OK]"},
		{"menu:File[Save > Save As]", "[menu File|Save|Save As]"},
		{"menu:File[]", "[menu File]"},
		{`\kbd:[x]`, "kbd:[x]"},
		{"kbd:[]", "[kbd ]"},
	} {
		if got, _ := parse(t, tc.in, on); got != tc.want {
			t.Errorf("%q = %q, want %q", tc.in, got, tc.want)
		}
	}
	if got, _ := parse(t, "kbd:[x] btn:[y]", nil); got != "kbd:[x] btn:[y]" {
		t.Errorf("without experimental: %q", got)
	}
}

func TestMacroSpans(t *testing.T) {
	pos := func(off int) ast.Position { return ast.Position{Line: 1, Col: 1 + off} }
	in, _ := New(nil, Options{}).Parse("see link:x[T] and a@b.org", pos)
	if len(in) != 4 {
		t.Fatalf("tree %s", show(in))
	}
	if s := in[1].Pos(); s.Start.Col != 5 || s.End.Col != 14 {
		t.Errorf("link span %v..%v", s.Start, s.End)
	}
	if s := in[3].Pos(); s.Start.Col != 19 || s.End.Col != 26 {
		t.Errorf("email span %v..%v", s.Start, s.End)
	}
	if s := in[0].Pos(); s.End.Col != 5 {
		t.Errorf("text before the macro ends at %v", s.End)
	}
}

func TestMacroNestingLimit(t *testing.T) {
	in, d := New(nil, Options{MaxDepth: 2}).Parse("footnote:[**__``x``__**]", nil)
	if len(d) != 1 || d[0].Code != "inline.depth" {
		t.Errorf("diagnostics %v", d)
	}
	if got := show(in); got != "[fn [strong [em ``x``]]]" {
		t.Errorf("tree %s", got)
	}
}

func TestMacroWorkIsLinear(t *testing.T) {
	for _, opener := range []string{
		"link:x[", "image:x[", "footnote:[", "<<a", "[[a", "((a", "(((a", "https://x[", "[.a]", "^a", "~a",
		"pass:[", "+++", "$$", "a@b.org[", "xref:a[", "indexterm:[", "[[a,", "#a ", "-- ",
	} {
		src := strings.Repeat(opener, (1<<20)/len(opener))
		start := time.Now()
		in, _ := New(nil, Options{}).Parse(src, nil)
		if el := time.Since(start); el > 15*time.Second {
			t.Errorf("%q: took %v", opener, el)
		}
		t.Logf("%q %v", opener, time.Since(start))
		if len(in) == 0 {
			t.Errorf("%q: no nodes", opener)
		}
	}
}

func TestExpansionInTargetIsLimited(t *testing.T) {
	p := New(attrs{"big": strings.Repeat("x", 100)}, Options{MaxExpanded: 250})
	in, _ := p.Parse(strings.Repeat("link:{big}[t] ", 5), nil)
	n := 0
	for _, x := range in {
		if l, ok := x.(*ast.Link); ok && strings.Contains(l.Target, "{big}") {
			n++
		}
	}
	if n != 3 {
		t.Errorf("%d links keep the reference, want 3: %s", n, show(in))
	}
}
