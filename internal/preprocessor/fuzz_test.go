package preprocessor

import "testing"

// FuzzReader feeds arbitrary documents, with files that include each other,
// and checks that the reader ends, keeps its limits and does not panic.
func FuzzReader(f *testing.F) {
	for _, s := range []string{
		"include::a.adoc[]", "include::a.adoc[lines=1..2;4,tags=x]", "ifdef::a,b[]\nx\nendif::[]",
		"ifeval::[{a} > 1]\nx\nendif::[]", "ifdef::x[text]", "\\include::a.adoc[]", "---\nfm\n---\nx",
		"include::a.adoc[indent=3,leveloffset=+1,tags=*;!y]", "include::../x[]", "endif::[]",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		root := tree(t, map[string]string{
			"a.adoc": "// tag::x[]\none\n// end::x[]\ninclude::b.adoc[]\ntwo\n",
			"b.adoc": "include::a.adoc[]\nifdef::q[]\nq\nendif::[]",
		})
		o := Options{Root: root, Attrs: attrs{"a": "2", "b": ""}, SkipFrontMatter: true,
			MaxLines: 5000, MaxIncludes: 50, MaxNesting: 16}
		r := New("main.adoc", []byte(src), o)
		n := 0
		for {
			if _, ok := r.Next(); !ok {
				break
			}
			if n++; n > o.MaxLines {
				t.Fatalf("more than %d lines returned", o.MaxLines)
			}
		}
	})
}
