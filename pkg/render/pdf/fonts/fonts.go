// Package fonts holds the fonts the PDF renderer has when a theme names no
// file: Noto Serif, Noto Sans and Noto Sans Mono (Latin, Greek and Cyrillic),
// under the SIL Open Font License 1.1 (OFL.txt). The files are the ones the
// Noto project publishes, unmodified; SHA256SUMS lists their checksums.
package fonts

import (
	"embed"
	"slices"
)

//go:embed *.ttf OFL.txt
var files embed.FS

// Face is one font file of a family.
type Face struct {
	Bold, Italic bool
	Data         []byte
}

type member struct {
	file         string
	bold, italic bool
}

var families = map[string][]member{
	"Noto Serif": {
		{"NotoSerif-Regular.ttf", false, false}, {"NotoSerif-Bold.ttf", true, false},
		{"NotoSerif-Italic.ttf", false, true}, {"NotoSerif-BoldItalic.ttf", true, true},
	},
	"Noto Sans": {
		{"NotoSans-Regular.ttf", false, false}, {"NotoSans-Bold.ttf", true, false},
		{"NotoSans-Italic.ttf", false, true}, {"NotoSans-BoldItalic.ttf", true, true},
	},
	// Noto Sans Mono has no italic: the theme gets none.
	"Noto Sans Mono": {
		{"NotoSansMono-Regular.ttf", false, false}, {"NotoSansMono-Bold.ttf", true, false},
	},
}

// Names returns the names of the families, sorted.
func Names() []string {
	var out []string
	for n := range families {
		out = append(out, n)
	}
	slices.Sort(out)
	return out
}

// Family returns the faces of a family, regular first; false for an unknown
// name.
func Family(name string) ([]Face, bool) {
	ms, ok := families[name]
	if !ok {
		return nil, false
	}
	out := make([]Face, 0, len(ms))
	for _, m := range ms {
		data, err := files.ReadFile(m.file)
		if err != nil { // the files are embedded: a missing one is a build error
			panic("fonts: " + err.Error())
		}
		out = append(out, Face{Bold: m.bold, Italic: m.italic, Data: data})
	}
	return out, true
}

// License returns the text of the SIL Open Font License that covers the fonts.
func License() []byte {
	b, _ := files.ReadFile("OFL.txt")
	return b
}
