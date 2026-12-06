package bidi

import "testing"

// FuzzParagraph: the text of a document is any Unicode, mixed directions,
// control characters and broken surrogates included.
func FuzzParagraph(f *testing.F) {
	for _, s := range []string{
		"Hello", "שלום עולם", "abc אבג 123", "\u202a\u202b\u202c\u202d\u202e",
		"\u2066a\u2067b\u2068c\u2069", "\xff\xfe", "", "a\nb c",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		var p Paragraph
		if _, err := p.SetString(s); err != nil {
			return
		}
		n := len(p.types)
		if o, err := p.Order(); err == nil {
			for i := 0; i < o.NumRuns(); i++ {
				_ = o.Run(i)
			}
		}
		if n > 1 {
			_, _ = p.Line(0, n/2)
		}
	})
}
