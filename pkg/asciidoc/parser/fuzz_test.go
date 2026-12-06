package parser

import (
	"context"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// FuzzParse checks that no input makes Parse panic or return no document, and
// that the tree survives the JSON round trip.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"= T\nA\nv1\n:a: b\n\n== S\n\ntext", ".t\n[[i,r]]\n[q#x.r%o,k=\"v\"]\np", ":leveloffset: +1\n== a\n:leveloffset: -9\n=== b",
		"////\nx", "ifdef::a[]\n== x\nendif::[]", "[", "[[", ".", ":a: \\\n\\\n", "======= x",
		"----\ncode\n----", "====\n****\nx\n****\n====", "* a\n** b\n+\ntext\n* c", "t:: d\nu::: e", "[quote, A, B]\n____\nx", "NOTE: hi", "  lit", "image::a.png[x,1,2]", "|===\n2+|a |b\n.2+|c\n|===", "[cols=\"2*,a\"]\n|===\na|* x\n|===", ",===\n\"a\nb\",c\n,===", ":===\na\\:b:c\n:===", "[cols=\"999*\"]\n|===\n9999*|x\n|===", "'''\n<<<",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		doc, _ := Parse(context.Background(), "f.adoc", []byte(src), Options{MaxBlocks: 1000})
		if doc == nil {
			t.Fatal("no document")
		}
		b, err := doc.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ast.Decode(b); err != nil {
			t.Fatalf("round trip: %v\n%s", err, b)
		}
	})
}
