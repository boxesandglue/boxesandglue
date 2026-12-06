package asg

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestRegisterMatchesTheCode checks rule M-3 of .specs/galley-asg.md: every
// "conformance: R-nn" in the code is a row of docs/conformance.md, and every
// row is named in the code.
func TestRegisterMatchesTheCode(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	table, err := os.ReadFile(filepath.Join(root, "docs", "conformance.md"))
	if err != nil {
		t.Fatal(err)
	}
	rows := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\| (R-\d+) \|`).FindAllStringSubmatch(string(table), -1) {
		rows[m[1]] = true
	}
	inCode := map[string]bool{}
	mark := regexp.MustCompile(`conformance: (R-\d+)`)
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() && (d.Name() == "node_modules" || d.Name() == ".git") {
			return fs.SkipDir
		}
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		for _, m := range mark.FindAllStringSubmatch(string(b), -1) {
			inCode[m[1]] = true
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for id := range inCode {
		if !rows[id] {
			t.Errorf("%s is in the code but not in docs/conformance.md", id)
		}
	}
	for id := range rows {
		if !inCode[id] {
			t.Errorf("%s is in docs/conformance.md but not in the code", id)
		}
	}
	if len(rows) == 0 {
		t.Error("the register has no rows")
	}
}
