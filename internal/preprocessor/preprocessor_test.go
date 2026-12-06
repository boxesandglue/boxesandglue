package preprocessor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type attrs map[string]string

func (a attrs) Get(n string) (string, bool) { v, ok := a[n]; return v, ok }

// run reads every line of src.
func run(t *testing.T, src string, o Options) ([]string, []Diagnostic) {
	t.Helper()
	r := New("main.adoc", []byte(src), o)
	var out []string
	for {
		l, ok := r.Next()
		if !ok {
			break
		}
		out = append(out, l.Text)
	}
	return out, r.Diagnostics()
}

func same(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("lines = %q, want %q", got, want)
	}
}

// tree makes a directory with the files and returns a Root on it.
func tree(t *testing.T, files map[string]string) *os.Root {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

func TestNormalisation(t *testing.T) {
	got, _ := run(t, "\ufeffone  \r\ntwo\t\rthree\nfour", Options{})
	same(t, got, []string{"one", "two", "three", "four"})
	got, _ = run(t, "", Options{})
	same(t, got, nil)
	got, _ = run(t, "a\n", Options{})
	same(t, got, []string{"a"})
}

func TestOrigin(t *testing.T) {
	r := New("m.adoc", []byte("a\nb"), Options{})
	r.Next()
	l, _ := r.Next()
	if l.File != "m.adoc" || l.No != 2 {
		t.Errorf("origin = %s:%d", l.File, l.No)
	}
}

func TestFrontMatter(t *testing.T) {
	src := "---\ntitle: x\n---\nbody"
	got, _ := run(t, src, Options{SkipFrontMatter: true})
	same(t, got, []string{"body"})
	got, _ = run(t, src, Options{})
	same(t, got, []string{"---", "title: x", "---", "body"})
	got, d := run(t, "---\nnever closed", Options{SkipFrontMatter: true})
	same(t, got, []string{"---", "never closed"})
	if len(d) != 1 {
		t.Errorf("diagnostics = %v", d)
	}
}

func TestConditionals(t *testing.T) {
	a := attrs{"x": "1", "y": ""}
	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"ifdef set":         {"ifdef::x[]\nin\nendif::[]\nout", []string{"in", "out"}},
		"ifdef unset":       {"ifdef::z[]\nin\nendif::[]\nout", []string{"out"}},
		"ifndef":            {"ifndef::z[]\nin\nendif::[]", []string{"in"}},
		"ifndef set":        {"ifndef::x[]\nin\nendif::[]", nil},
		"any":               {"ifdef::z,x[]\nin\nendif::[]", []string{"in"}},
		"any none":          {"ifdef::z,w[]\nin\nendif::[]", nil},
		"all":               {"ifdef::x+y[]\nin\nendif::[]", []string{"in"}},
		"all fails":         {"ifdef::x+z[]\nin\nendif::[]", nil},
		"single line":       {"ifdef::x[inline]\nnext", []string{"inline", "next"}},
		"single line false": {"ifdef::z[inline]\nnext", []string{"next"}},
		"named endif":       {"ifdef::x[]\nin\nendif::x[]\nout", []string{"in", "out"}},
		"nested false":      {"ifdef::z[]\nifdef::x[]\nno\nendif::[]\nno\nendif::[]\nout", []string{"out"}},
		"nested true":       {"ifdef::x[]\nifdef::z[]\nno\nendif::[]\nyes\nendif::[]", []string{"yes"}},
		"escaped":           {"\\ifdef::x[]\ntext", []string{"ifdef::x[]", "text"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, d := run(t, tc.src, Options{Attrs: a})
			same(t, got, tc.want)
			if len(d) != 0 {
				t.Errorf("diagnostics = %v", d)
			}
		})
	}
}

func TestConditionalProblems(t *testing.T) {
	for name, src := range map[string]string{
		"stray endif":   "endif::[]",
		"wrong name":    "ifdef::x[]\nendif::y[]\nendif::[]",
		"unterminated":  "ifdef::x[]\nin",
		"bad eval":      "ifeval::[1 ~ 2]",
		"empty ifdef":   "ifdef::[]\nendif::[]",
		"ifeval target": "ifeval::x[1 == 1]\nendif::[]",
	} {
		t.Run(name, func(t *testing.T) {
			_, d := run(t, src, Options{Attrs: attrs{"x": ""}})
			if len(d) == 0 {
				t.Error("no diagnostic")
			}
		})
	}
}

func TestIfeval(t *testing.T) {
	a := attrs{"n": "3", "s": "abc", "v": "1.5"}
	for expr, want := range map[string]bool{
		"1 == 1":            true,
		"{n} == 3":          true,
		"{n} > 2":           true,
		"{n} >= 3":          true,
		"{n} < 3":           false,
		"{n} <= 3":          true,
		"{n} != 3":          false,
		"{v} < 2":           true,
		`"{s}" == "abc"`:    true,
		`'{s}' != "abc"`:    false,
		"true == true":      true,
		"true != false":     true,
		`"a" < "b"`:         true,
		`"a" < 1`:           false,
		"{missing} == 1":    false,
		`"{missing}" == ""`: true,
	} {
		got, d := run(t, "ifeval::["+expr+"]\nyes\nendif::[]", Options{Attrs: a})
		if (len(got) == 1) != want || len(d) != 0 {
			t.Errorf("%s: lines %q, diagnostics %v, want %v", expr, got, d, want)
		}
	}
}

func TestConditionalsReadAttributesWhenPulled(t *testing.T) {
	a := attrs{}
	r := New("m", []byte("a\nifdef::late[]\nb\nendif::[]\nc"), Options{Attrs: a})
	r.Next()
	a["late"] = "" // the parser consumed an attribute entry after the first line
	var rest []string
	for l, ok := r.Next(); ok; l, ok = r.Next() {
		rest = append(rest, l.Text)
	}
	same(t, rest, []string{"b", "c"})
}

func TestInclude(t *testing.T) {
	root := tree(t, map[string]string{
		"a.adoc":         "A1\nA2\nA3\nA4\nA5",
		"sub/b.adoc":     "B1\ninclude::c.adoc[]",
		"sub/c.adoc":     "C1",
		"tags.adoc":      "x\n// tag::one[]\n1a\n// tag::two[]\n2a\n// end::two[]\n1b\n// end::one[]\ny\n// tag::three[]\n3\n// end::three[]",
		"indented.adoc":  "    four\n      six\n\ttab",
		"nested/x.adoc":  "X",
		"../outside.txt": "secret",
	})
	o := Options{Root: root}
	for name, tc := range map[string]struct {
		src  string
		want []string
	}{
		"whole":                       {"include::a.adoc[]", []string{"A1", "A2", "A3", "A4", "A5"}},
		"lines range":                 {"include::a.adoc[lines=2..3]", []string{"A2", "A3"}},
		"lines list":                  {"include::a.adoc[lines=1;3..4]", []string{"A1", "A3", "A4"}},
		"lines comma":                 {`include::a.adoc[lines="1,5"]`, []string{"A1", "A5"}},
		"lines to end":                {"include::a.adoc[lines=4..-1]", []string{"A4", "A5"}},
		"relative":                    {"include::sub/b.adoc[]", []string{"B1", "C1"}},
		"tag":                         {"include::tags.adoc[tag=two]", []string{"2a"}},
		"tag outer":                   {"include::tags.adoc[tag=one]", []string{"1a", "2a", "1b"}},
		"tags":                        {"include::tags.adoc[tags=two;three]", []string{"2a", "3"}},
		"tags star":                   {"include::tags.adoc[tags=*]", []string{"1a", "2a", "1b", "3"}},
		"tags all":                    {"include::tags.adoc[tags=**]", []string{"x", "1a", "2a", "1b", "y", "3"}},
		"tags exclude":                {"include::tags.adoc[tags=**;!two]", []string{"x", "1a", "1b", "y", "3"}},
		"tags untagged":               {"include::tags.adoc[tags=!*]", []string{"x", "y"}},
		"no tag filter keeps markers": {"include::tags.adoc[lines=2..3]", []string{"// tag::one[]", "1a"}},
		"indent":                      {"include::indented.adoc[indent=2]", []string{"  four", "    six", "  tab"}},
		"indent zero":                 {"include::indented.adoc[indent=0]", []string{"four", "  six", "tab"}},
		"around":                      {"before\ninclude::nested/x.adoc[]\nafter", []string{"before", "X", "after"}},
		"escaped":                     {"\\include::a.adoc[]", []string{"include::a.adoc[]"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, d := run(t, tc.src, o)
			same(t, got, tc.want)
			if len(d) != 0 {
				t.Errorf("diagnostics = %v", d)
			}
		})
	}
}

func TestIncludeOrigin(t *testing.T) {
	root := tree(t, map[string]string{"sub/b.adoc": "B1\nB2"})
	r := New("m.adoc", []byte("include::sub/b.adoc[lines=2]"), Options{Root: root})
	l, ok := r.Next()
	if !ok || l.File != "sub/b.adoc" || l.No != 2 {
		t.Errorf("line = %+v", l)
	}
}

func TestLeveloffset(t *testing.T) {
	root := tree(t, map[string]string{"a.adoc": "= T"})
	got, _ := run(t, "include::a.adoc[leveloffset=+1]", Options{Root: root})
	same(t, got, []string{":leveloffset: +1", "= T", ":leveloffset!:"})
	got, _ = run(t, "include::a.adoc[leveloffset=2]", Options{Root: root, Attrs: attrs{"leveloffset": "1"}})
	same(t, got, []string{":leveloffset: 2", "= T", ":leveloffset: 1"})
}

func TestIncludeProblems(t *testing.T) {
	root := tree(t, map[string]string{
		"self.adoc": "include::self.adoc[]",
		"p.adoc":    "include::q.adoc[]",
		"q.adoc":    "include::p.adoc[]",
		"ok.adoc":   "ok",
		"dir/f":     "f",
	})
	for name, src := range map[string]string{
		"missing":         "include::none.adoc[]",
		"self":            "include::self.adoc[]",
		"cycle":           "include::p.adoc[]",
		"traversal":       "include::../outside.txt[]",
		"absolute":        "include::/etc/passwd[]",
		"uri":             "include::https://example.com/x.adoc[]",
		"directory":       "include::dir[]",
		"bad lines":       "include::ok.adoc[lines=x..y]",
		"bad leveloffset": "include::ok.adoc[leveloffset=up]",
		"bad indent":      "include::ok.adoc[indent=-1]",
	} {
		t.Run(name, func(t *testing.T) {
			got, d := run(t, src, Options{Root: root})
			if len(d) == 0 {
				t.Errorf("no diagnostic; lines %q", got)
			}
		})
	}
	got, d := run(t, "include::none.adoc[opts=optional]\nnext", Options{Root: root})
	same(t, got, []string{"next"})
	if len(d) != 0 {
		t.Errorf("optional: %v", d)
	}
	_, d = run(t, "include::ok.adoc[]", Options{})
	if len(d) == 0 {
		t.Error("an include with no Root was read")
	}
}

func TestSymlinkOutOfRootIsRefused(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "s.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.Symlink(filepath.Join(outside, "s.txt"), filepath.Join(dir, "link.adoc")); err != nil {
		t.Skip("no symlinks:", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = root.Close() }()
	got, d := run(t, "include::link.adoc[]", Options{Root: root})
	if len(got) != 1 || !strings.HasPrefix(got[0], "Unresolved directive") || len(d) == 0 {
		t.Errorf("lines %q, diagnostics %v", got, d)
	}
}

func TestSecureModeTurnsIncludesIntoLinks(t *testing.T) {
	root := tree(t, map[string]string{"a.adoc": "A"})
	got, d := run(t, "include::a.adoc[]", Options{Root: root, Mode: Secure})
	same(t, got, []string{"link:a.adoc[]"})
	if len(d) != 0 {
		t.Errorf("diagnostics %v", d)
	}
}

func TestLimits(t *testing.T) {
	root := tree(t, map[string]string{
		"d1.adoc":  "include::d2.adoc[]",
		"d2.adoc":  "include::d3.adoc[]",
		"d3.adoc":  "deep",
		"big.adoc": strings.Repeat("x\n", 100),
		"one.adoc": "1",
	})
	_, d := run(t, "include::d1.adoc[]", Options{Root: root, MaxDepth: 2})
	if len(d) == 0 {
		t.Error("include depth not limited")
	}
	src := strings.Repeat("include::one.adoc[]\n", 10)
	_, d = run(t, src, Options{Root: root, MaxIncludes: 3})
	if len(d) == 0 {
		t.Error("include count not limited")
	}
	_, d = run(t, "include::big.adoc[]", Options{Root: root, MaxFileBytes: 10})
	if len(d) == 0 {
		t.Error("file size not limited")
	}
	got, d := run(t, strings.Repeat("a\n", 100), Options{MaxLines: 10})
	if len(got) != 10 || len(d) == 0 {
		t.Errorf("lines = %d, diagnostics %v", len(got), d)
	}
	src = strings.Repeat("ifdef::x[]\n", 10)
	_, d = run(t, src, Options{Attrs: attrs{"x": ""}, MaxNesting: 5})
	if len(d) == 0 {
		t.Error("conditional nesting not limited")
	}
}

func TestTotalBytesLimit(t *testing.T) {
	root := tree(t, map[string]string{"a.adoc": strings.Repeat("x\n", 10)})
	_, d := run(t, strings.Repeat("include::a.adoc[]\n", 3), Options{Root: root, MaxTotalBytes: 45})
	if len(d) == 0 {
		t.Error("total bytes not limited")
	}
}

func TestIncludeInAFalseBranchIsNotRead(t *testing.T) {
	root := tree(t, map[string]string{})
	got, d := run(t, "ifdef::no[]\ninclude::missing.adoc[]\nendif::[]\nafter", Options{Root: root})
	same(t, got, []string{"after"})
	if len(d) != 0 {
		t.Errorf("diagnostics = %v", d)
	}
}

func TestIncludeInASingleLineConditional(t *testing.T) {
	root := tree(t, map[string]string{"a.adoc": "A"})
	got, _ := run(t, "ifdef::x[include::a.adoc[]]", Options{Root: root, Attrs: attrs{"x": ""}})
	same(t, got, []string{"A"})
}

func TestAttributeInIncludeTarget(t *testing.T) {
	root := tree(t, map[string]string{"part-1.adoc": "P"})
	got, _ := run(t, "include::part-{n}.adoc[]", Options{Root: root, Attrs: attrs{"n": "1"}})
	same(t, got, []string{"P"})
}
