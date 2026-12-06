package node

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDebugToStringAndFile(t *testing.T) {
	g := NewGlue()
	g.Width = 65536
	s := DebugToString(g)
	if !strings.Contains(s, "<glue") {
		t.Fatalf("no glue element in:\n%s", s)
	}
	fn := filepath.Join(t.TempDir(), "n.xml")
	if err := DebugToFile(g, fn); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(fn)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "<glue") {
		t.Errorf("file has no glue element:\n%s", b)
	}
	if err := DebugToFile(g, filepath.Join(t.TempDir(), "no", "dir.xml")); err == nil {
		t.Error("unwritable path: no error")
	}
	Debug(g) // writes to stdout; must not panic
}
