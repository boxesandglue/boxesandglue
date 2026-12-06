package document

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dihedron/galley/internal/cli"
	"github.com/dihedron/galley/internal/renderers"
)

const sample = "= Title\n:who: me\n\n== One\n\nfirst\nline\n\n== Two\n\nsecond\n"
const sampleText = "Title\n\n# One\n\nfirst\nline\n\n# Two\n\nsecond\n"

func env(t *testing.T) (*cli.Env, *bytes.Buffer, *bytes.Buffer) {
	t.Helper()
	reg, err := renderers.New()
	if err != nil {
		t.Fatal(err)
	}
	out, errb := &bytes.Buffer{}, &bytes.Buffer{}
	return &cli.Env{Registry: reg, Stdin: strings.NewReader(""), Stdout: out, Stderr: errb}, out, errb
}

func write(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func convert(e *cli.Env, mut func(*Convert), files ...string) error {
	c := Convert{Backend: "text", Safe: "safe"}
	c.Args.Files = files
	if mut != nil {
		mut(&c)
	}
	c.SetEnv(e)
	return c.Execute(nil)
}

func TestConvertBesideTheInput(t *testing.T) {
	dir := t.TempDir()
	in := write(t, dir, "doc.adoc", sample)
	e, out, _ := env(t)
	if err := convert(e, nil, in); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "doc.txt")); got != sampleText {
		t.Errorf("output = %q", got)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q", out.String())
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 2 {
		t.Errorf("files left: %v", entries)
	}
}

func TestConvertToAFileAndADirectory(t *testing.T) {
	dir := t.TempDir()
	in := write(t, dir, "doc.adoc", sample)
	e, _, _ := env(t)
	target := filepath.Join(dir, "out", "x.txt")
	if err := os.Mkdir(filepath.Dir(target), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := convert(e, func(c *Convert) { c.Output = target }, in); err != nil {
		t.Fatal(err)
	}
	if got := read(t, target); got != sampleText {
		t.Errorf("-o: %q", got)
	}
	d := filepath.Join(dir, "newdir")
	if err := convert(e, func(c *Convert) { c.Dir = d }, in); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(d, "doc.txt")); got != sampleText {
		t.Errorf("-D: %q", got)
	}
}

func TestConvertStandardInputAndOutput(t *testing.T) {
	e, out, _ := env(t)
	e.Stdin = strings.NewReader(sample)
	if err := convert(e, nil, "-"); err != nil {
		t.Fatal(err)
	}
	if out.String() != sampleText {
		t.Errorf("stdout = %q", out.String())
	}
	dir := t.TempDir()
	in := write(t, dir, "doc.adoc", sample)
	e, out, _ = env(t)
	if err := convert(e, func(c *Convert) { c.Output = "-" }, in); err != nil {
		t.Fatal(err)
	}
	if out.String() != sampleText {
		t.Errorf("-o -: %q", out.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "doc.txt")); err == nil {
		t.Error("-o - wrote a file")
	}
}

func TestConvertAttributesAndIncludes(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "part.adoc", "included text")
	in := write(t, dir, "doc.adoc", "ifdef::on[]\nyes\nendif::[]\n\nifndef::off[]\nnot off\nendif::[]\n\ninclude::part.adoc[]\n")
	e, out, _ := env(t)
	if err := convert(e, func(c *Convert) { c.Output = "-"; c.Attributes = []string{"on", "off!", "x=1"} }, in); err != nil {
		t.Fatal(err)
	}
	if out.String() != "yes\n\nnot off\n\nincluded text\n" {
		t.Errorf("stdout = %q", out.String())
	}
	e, out, errb := env(t)
	if err := convert(e, func(c *Convert) { c.Output = "-"; c.Safe = "secure" }, in); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "not off\n\npart.adoc\n") || errb.Len() != 0 {
		t.Errorf("secure: %q %q", out.String(), errb.String())
	}
}

func TestConvertReportsDiagnosticsOnStandardError(t *testing.T) {
	dir := t.TempDir()
	in := write(t, dir, "doc.adoc", "endif::[]\n\ntext")
	e, out, errb := env(t)
	if err := convert(e, func(c *Convert) { c.Output = "-" }, in); err != nil {
		t.Fatal(err)
	}
	if out.String() != "text\n" || !strings.Contains(errb.String(), "doc.adoc:1:1: cond.unmatched") {
		t.Errorf("stdout %q stderr %q", out.String(), errb.String())
	}
}

func TestConvertRefusals(t *testing.T) {
	dir := t.TempDir()
	in := write(t, dir, "doc.adoc", sample)
	e, _, _ := env(t)
	for name, tc := range map[string]struct {
		mut   func(*Convert)
		files []string
		want  string
	}{
		"no files":       {nil, nil, "no input"},
		"unknown format": {func(c *Convert) { c.Backend = "nope" }, []string{in}, "unknown output format"},
		"bad safe mode":  {func(c *Convert) { c.Safe = "x" }, []string{in}, "safe mode"},
		"bad attribute":  {func(c *Convert) { c.Attributes = []string{"=1"} }, []string{in}, "attribute"},
		"o and D":        {func(c *Convert) { c.Output = "a"; c.Dir = "b" }, []string{in}, "not both"},
		"o with two":     {func(c *Convert) { c.Output = "a" }, []string{in, in}, "one input"},
		"missing input":  {nil, []string{filepath.Join(dir, "none.adoc")}, "none.adoc"},
		"missing dest":   {func(c *Convert) { c.Output = filepath.Join(dir, "no", "such", "x.txt") }, []string{in}, "destination"},
		"missing theme":  {func(c *Convert) { c.Theme = filepath.Join(dir, "t.yaml") }, []string{in}, "t.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			err := convert(e, tc.mut, tc.files...)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestConvertSeveralFilesKeepsGoingAndFails(t *testing.T) {
	dir := t.TempDir()
	a := write(t, dir, "a.adoc", "A")
	b := write(t, dir, "b.adoc", "B")
	e, _, errb := env(t)
	err := convert(e, nil, a, filepath.Join(dir, "missing.adoc"), b)
	if err == nil || !strings.Contains(err.Error(), "1 of 3") {
		t.Errorf("err = %v", err)
	}
	if read(t, filepath.Join(dir, "a.txt")) != "A\n" || read(t, filepath.Join(dir, "b.txt")) != "B\n" {
		t.Error("the good files were not converted")
	}
	if !strings.Contains(errb.String(), "missing.adoc") {
		t.Errorf("stderr = %q", errb.String())
	}
}

func TestParsePrintsTheTree(t *testing.T) {
	dir := t.TempDir()
	in := write(t, dir, "doc.adoc", sample)
	e, out, _ := env(t)
	p := Parse{Format: "ast"}
	p.Args.File = in
	p.SetEnv(e)
	if err := p.Execute(nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"type": "document"`, `"type": "section"`, `"value": "first\nline"`, `"who": "me"`} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %s:\n%s", want, out.String())
		}
	}
	p.Format = "xml"
	if err := p.Execute(nil); err == nil {
		t.Error("an unknown tree format must fail")
	}
}

func TestWithoutEnvironment(t *testing.T) {
	if err := (&Convert{}).Execute(nil); err == nil {
		t.Error("Convert without environment")
	}
	if err := (&Parse{}).Execute(nil); err == nil {
		t.Error("Parse without environment")
	}
}

func TestConvertResolvesXrefs(t *testing.T) {
	dir := t.TempDir()
	in := write(t, dir, "doc.adoc", "== Target\n\nsee <<_target>> and <<missing>>")
	e, out, errb := env(t)
	if err := convert(e, func(c *Convert) { c.Output = "-" }, in); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "see Target and [missing]") || !strings.Contains(errb.String(), "xref.unresolved") {
		t.Errorf("stdout %q stderr %q", out.String(), errb.String())
	}
}

func TestParseASG(t *testing.T) {
	dir := t.TempDir()
	in := write(t, dir, "doc.adoc", "text *b* footnote:[n]")
	e, out, errb := env(t)
	p := &Parse{Format: "asg"}
	p.Args.File = in
	p.SetEnv(e)
	if err := p.Execute(nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), `"name": "document"`) || !strings.Contains(out.String(), `"variant": "strong"`) || !strings.Contains(errb.String(), "asg.omitted") {
		t.Errorf("stdout %q stderr %q", out.String(), errb.String())
	}
	p = &Parse{Format: "other"}
	p.Args.File = in
	p.SetEnv(e)
	if err := p.Execute(nil); err == nil {
		t.Error("an unknown tree format must fail")
	}
}
