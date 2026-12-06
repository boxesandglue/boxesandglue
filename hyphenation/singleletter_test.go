package hyphenation

import (
	"slices"
	"strings"
	"testing"
)

// TeX patterns may be a single letter ("1c"): Italian, Hindi, Gujarati and
// Kannada rely on them. They used to be skipped, as the search began at
// substrings of two characters.
func TestSingleLetterPatterns(t *testing.T) {
	for name, tc := range map[string]struct {
		patterns, word string
		want           []int
	}{
		"before a letter":     {"1c", "bicicletta", []int{2, 4}},
		"after a letter":      {"a1", "banana", []int{2, 4}},
		"around a letter":     {"1n1", "banana", []int{2, 3, 4, 5}},
		"even number forbids": {"1c\n2c", "bicicletta", nil},
		"longer pattern wins": {"1c\n2cl", "bicicletta", []int{2}},
		"last letter":         {"a1", "ba", nil},
		"non Latin script":    {"1न", "बननन", []int{1, 2, 3}},
	} {
		t.Run(name, func(t *testing.T) {
			l, err := New(strings.NewReader(tc.patterns))
			if err != nil {
				t.Fatal(err)
			}
			got := l.Hyphenate(tc.word)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Hyphenate(%q) with %q = %v, want %v", tc.word, tc.patterns, got, tc.want)
			}
		})
	}
}

func TestDebugHyphenateShowsPatternsAndResult(t *testing.T) {
	l, err := New(strings.NewReader("a1n\nn1a"))
	if err != nil {
		t.Fatal(err)
	}
	out := l.DebugHyphenate("banana")
	for _, want := range []string{"max:", "final:", "a1n", "n1a"} {
		if !strings.Contains(out, want) {
			t.Errorf("DebugHyphenate output has no %q:\n%s", want, out)
		}
	}
}

// FuzzNewAndHyphenate: pattern files are data the caller supplies, and so are
// the words.
func FuzzNewAndHyphenate(f *testing.F) {
	f.Add("1c\n.ach4\nat3est\n4if.", "bicicletta")
	f.Add("1न", "बननन")
	f.Add("", "")
	f.Fuzz(func(t *testing.T, patterns, word string) {
		l, err := New(strings.NewReader(patterns))
		if err != nil {
			return
		}
		for _, p := range l.Hyphenate(word) {
			if p < 1 || p > len([]rune(word)) {
				t.Fatalf("break %d outside the word %q", p, word)
			}
		}
		_ = l.DebugHyphenate(word)
	})
}
