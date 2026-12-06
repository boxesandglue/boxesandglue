package lang

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const patterns = "1c\n"

func TestHyphenateReturnsDistances(t *testing.T) {
	l, err := NewFromReader(strings.NewReader("1c"))
	if err != nil {
		t.Fatal(err)
	}
	l.Lefthyphenmin, l.Righthyphenmin = 1, 1
	// breaks before the 2nd and 3rd c of "cacac": after rune 2 and 4, distances 2, 2
	if got, want := l.Hyphenate("cacac"), []int{2, 2}; !slices.Equal(got, want) {
		t.Errorf("Hyphenate = %v, want %v", got, want)
	}
}

func TestHyphenateRespectsMinimums(t *testing.T) {
	l, _ := NewFromReader(strings.NewReader("1c"))
	l.Lefthyphenmin, l.Righthyphenmin = 2, 3
	if got := l.Hyphenate("acbbb"); len(got) != 0 {
		t.Errorf("break after one letter allowed: %v", got)
	}
	l.Lefthyphenmin, l.Righthyphenmin = 1, 1
	l.Wordhyphenmin = 10
	if got := l.Hyphenate("abcdef"); got != nil {
		t.Errorf("short word hyphenated: %v", got)
	}
}

func TestCopyKeepsPatternsAndOwnMinimums(t *testing.T) {
	l, _ := NewFromReader(strings.NewReader(patterns))
	l.Name = "xx"
	c := l.Copy()
	c.Lefthyphenmin, c.Righthyphenmin = 1, 1
	if l.Lefthyphenmin != 2 {
		t.Error("changing the copy changed the original")
	}
	if len(c.Hyphenate("abcabc")) == 0 {
		t.Error("copy lost the patterns")
	}
	if c.String() != "xx" {
		t.Errorf("String = %q", c.String())
	}
}

func TestLoadPatternFile(t *testing.T) {
	fn := filepath.Join(t.TempDir(), "p.txt")
	if err := os.WriteFile(fn, []byte(patterns), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPatternFile(fn); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPatternFile(fn + ".missing"); err == nil {
		t.Error("missing file: no error")
	}
}
