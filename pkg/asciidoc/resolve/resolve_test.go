package resolve

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/asciidoc/parser"
)

func resolved(t *testing.T, src string) (*ast.Document, []Diagnostic) {
	t.Helper()
	doc, _ := parser.Parse(context.Background(), "t.adoc", []byte(src), parser.Options{})
	return doc, Document(doc)
}

// xrefs returns the xrefs of the document in order.
func xrefs(doc *ast.Document) []*ast.Xref {
	var out []*ast.Xref
	walkInlines(doc, func(n ast.Inline) {
		if x, ok := n.(*ast.Xref); ok {
			out = append(out, x)
		}
	})
	return out
}

func footnotes(doc *ast.Document) []*ast.Footnote {
	var out []*ast.Footnote
	walkInlines(doc, func(n ast.Inline) {
		if f, ok := n.(*ast.Footnote); ok {
			out = append(out, f)
		}
	})
	return out
}

func codes(d []Diagnostic) string {
	var c []string
	for _, x := range d {
		c = append(c, x.Code)
	}
	return strings.Join(c, ",")
}

func TestInternalXrefs(t *testing.T) {
	src := `== First Section

[[anchor1,Anchor Text]]Some text.

[#blk]
.Block Title
====
inside
====

see <<_first_section>> and <<anchor1>> and <<blk>> and <<anchor1,custom *text*>> and xref:_first_section[] and <<#blk>>.
`
	doc, d := resolved(t, src)
	if len(d) != 0 {
		t.Fatalf("diagnostics %v", d)
	}
	got := xrefs(doc)
	want := []struct{ ref, text string }{
		{"_first_section", "First Section"}, {"anchor1", "Anchor Text"}, {"blk", "Block Title"},
		{"anchor1", "custom text"}, {"_first_section", "First Section"}, {"blk", "Block Title"},
	}
	if len(got) != len(want) {
		t.Fatalf("%d xrefs", len(got))
	}
	for i, w := range want {
		if got[i].Ref != w.ref || ast.PlainText(got[i].Content) != w.text || got[i].File != "" {
			t.Errorf("xref %d: ref %q text %q file %q, want %v", i, got[i].Ref, ast.PlainText(got[i].Content), got[i].File, w)
		}
	}
}

func TestNaturalXref(t *testing.T) {
	doc, d := resolved(t, "== Some Title\n\n== Other\n\nsee <<Some Title>> and <<Other>>.")
	x := xrefs(doc)
	if len(d) != 0 || x[0].Ref != "_some_title" || x[1].Ref != "_other" || ast.PlainText(x[0].Content) != "Some Title" {
		t.Errorf("%v %+v", d, x)
	}
}

func TestInterDocumentXrefs(t *testing.T) {
	doc, d := resolved(t, "<<other.adoc#frag>> <<dir/o.asciidoc>> xref:x.adoc#f[Text] <<a.ad#b,T>>")
	x := xrefs(doc)
	if len(d) != 0 || len(x) != 4 {
		t.Fatalf("%v %d", d, len(x))
	}
	for i, w := range []struct{ file, ref, text string }{
		{"other.adoc", "frag", "frag"}, {"dir/o.asciidoc", "", "dir/o.asciidoc"}, {"x.adoc", "f", "Text"}, {"a.ad", "b", "T"},
	} {
		if x[i].File != w.file || x[i].Ref != w.ref || ast.PlainText(x[i].Content) != w.text {
			t.Errorf("xref %d: %+v text %q", i, x[i], ast.PlainText(x[i].Content))
		}
	}
}

func TestUnresolvedXref(t *testing.T) {
	doc, d := resolved(t, "see <<nowhere>> and <<nowhere,Named>>.")
	x := xrefs(doc)
	if codes(d) != "xref.unresolved,xref.unresolved" || x[0].Ref != "" || ast.PlainText(x[0].Content) != "[nowhere]" || ast.PlainText(x[1].Content) != "Named" {
		t.Errorf("%v %+v", d, x)
	}
	if d[0].Span.Start.Line != 1 || d[0].Span.Start.Col != 5 {
		t.Errorf("span %v", d[0].Span)
	}
}

func TestDuplicateIDs(t *testing.T) {
	doc, d := resolved(t, "[[a]]one\n\n[#a]\ntwo\n\n== T\n\n[#_t]\nthree\n\n<<a>>")
	if codes(d) != "id.duplicate,id.duplicate" {
		t.Errorf("%v", d)
	}
	if x := xrefs(doc)[0]; x.Ref != "a" {
		t.Errorf("%+v", x)
	}
}

func TestFootnotes(t *testing.T) {
	doc, d := resolved(t, "a footnote:[One] b footnote:n[Two] c footnote:n[] d footnote:[Three] e footnote:zz[] f footnote:n[Again]")
	if codes(d) != "footnote.unresolved,footnote.duplicate" {
		t.Errorf("%v", d)
	}
	var nums []int
	for _, f := range footnotes(doc) {
		nums = append(nums, f.Number)
	}
	if want := "[1 2 2 3 0 4]"; fmt.Sprint(nums) != want {
		t.Errorf("numbers %v, want %s", nums, want)
	}
}

func TestReach(t *testing.T) {
	src := `= Title with <<a>>

[[a]]Target.

== Section with <<a>>

.Block title <<a>>
* item <<a>>
+
more <<a>>

term <<a>>:: description <<a>>

|===
|cell <<a>> a|nested <<a>>
|===

H~2~O *<<a>>*
`
	doc, d := resolved(t, src)
	if len(d) != 0 {
		t.Fatalf("%v", d)
	}
	n := 0
	for _, x := range xrefs(doc) {
		if x.Ref == "a" {
			n++
		}
	}
	if n != 10 {
		t.Errorf("%d resolved xrefs, want 10", n)
	}
}

func TestJSONRoundTrip(t *testing.T) {
	doc, _ := resolved(t, "[[a,Ref]]x <<a>> <<f.adoc#g>> footnote:[n]")
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	back, err := ast.Decode(raw)
	if err != nil {
		t.Fatal(err)
	}
	if x := xrefs(back)[1]; x.File != "f.adoc" || x.Ref != "g" {
		t.Errorf("%+v", x)
	}
}
