package metadata

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrint(t *testing.T) {
	var b bytes.Buffer
	Print(&b)
	if got := b.String(); !strings.HasPrefix(got, "galley v") || strings.Count(got, "\n") != 1 {
		t.Errorf("Print = %q", got)
	}
	b.Reset()
	PrintFull(&b)
	for _, want := range []string{"Name", "BSD-3-Clause", "Compiler", "Build Commit"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("PrintFull lacks %q", want)
		}
	}
}
