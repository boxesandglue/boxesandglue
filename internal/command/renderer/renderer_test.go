package renderer

import (
	"strings"
	"testing"

	"github.com/dihedron/galley/internal/cli/clitest"
)

func TestList(t *testing.T) {
	env, out, _ := clitest.New()
	var c List
	c.SetEnv(env)
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || !strings.HasPrefix(lines[0], "plain") || !strings.HasPrefix(lines[1], "themed") {
		t.Fatalf("list output (sorted, one renderer a line):\n%s", out.String())
	}
	if !strings.Contains(lines[1], ".yaml") || strings.Contains(lines[0], ".yaml") {
		t.Errorf("only the themed renderer shows a theme format:\n%s", out.String())
	}
}

func TestShow(t *testing.T) {
	env, out, _ := clitest.New()
	c := Show{}
	c.Args.Name = "themed"
	c.SetEnv(env)
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"themed", "Version", "2", ".sty", "output", "out.sty", ".yaml"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("show output lacks %q:\n%s", want, out.String())
		}
	}
	c.Args.Name = "nope"
	err := c.Execute(nil)
	if err == nil || !strings.Contains(err.Error(), "plain") {
		t.Errorf("an unknown renderer should fail and list the known ones: %v", err)
	}
}

func TestShowARendererWithNoTheme(t *testing.T) {
	env, out, _ := clitest.New()
	c := Show{}
	c.Args.Name = "plain"
	c.SetEnv(env)
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "Theme       : none") {
		t.Errorf("show output:\n%s", out.String())
	}
}
