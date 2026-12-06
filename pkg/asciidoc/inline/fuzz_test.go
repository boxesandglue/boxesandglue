package inline

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// FuzzParse checks that no input panics, that the tree is valid and that the
// text of the tree does not outgrow the input plus the attribute expansion.
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"*a* _b_ `c`", "**a**__b__``c``", "+x+ ++y++ +++z+++", "{a}{b}{c-d}", `\*x* \{a} \(C)`,
		"a +\nb +\n", "(C)...->=><-<=it's", "\\", "{", "*", "`+*+`", "{a", "{}", strings.Repeat("*_", 50),
		"link:x[a *b*] https://x.org[t^] a@b.org <<id,t>> [[a]] image:a.png[A,1,2]", "footnote:[x] indexterm:[a,b] ((t)) (((a,b)))",
		"[.r]#m# ^s^ ~s~ pass:q[<b>] stem:[x] $$r$$ a -- b a--b {sp}{cpp}", "\\link:x[y] \\<<a>>",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		a := attrs{"a": "*v*", "b": "x", "c-d": "(C)"}
		in, _ := New(a, Options{MaxExpanded: 1000}).Parse(s, nil)
		doc := &ast.Document{Title: in}
		raw, err := json.Marshal(doc)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ast.Decode(raw); err != nil {
			t.Fatalf("round trip: %v", err)
		}
		if got := len(ast.PlainText(in)); got > 3*len(s)+1000+16 {
			t.Fatalf("text of %d bytes from %d", got, len(s))
		}
	})
}
