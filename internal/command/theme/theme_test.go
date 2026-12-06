package theme

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dihedron/galley/internal/cli/clitest"
)

func TestDumpWritesTheDefaultTheme(t *testing.T) {
	env, out, _ := clitest.New()
	c := Dump{Format: "themed"}
	c.SetEnv(env)
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "color: black") {
		t.Errorf("dump = %q", out.String())
	}
}

func TestDumpToAFile(t *testing.T) {
	env, out, _ := clitest.New()
	file := filepath.Join(t.TempDir(), "my.yaml")
	c := Dump{Format: "themed", Output: file}
	c.SetEnv(env)
	if err := c.Execute(nil); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(file); err != nil || !strings.Contains(string(b), "color: black") {
		t.Errorf("file = %q, %v", b, err)
	}
	if out.Len() != 0 {
		t.Errorf("stdout got %q", out.String())
	}
	// an existing file is not overwritten unless asked
	if err := c.Execute(nil); err == nil {
		t.Error("an existing file was overwritten without --force")
	}
	c.Force = true
	if err := c.Execute(nil); err != nil {
		t.Errorf("--force: %v", err)
	}
}

func TestDumpRefusesWhatHasNoTheme(t *testing.T) {
	env, _, _ := clitest.New()
	for format, want := range map[string]string{"plain": "no theme", "nope": "unknown", "": "no output format"} {
		c := Dump{Format: format}
		c.SetEnv(env)
		err := c.Execute(nil)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("-b %q: %v, want an error with %q", format, err, want)
		}
	}
}

func TestCheck(t *testing.T) {
	env, out, errb := clitest.New()
	dir := t.TempDir()
	good := filepath.Join(dir, "good.yaml")
	bad := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(good, []byte("color: red\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("color: red\n\nfont: x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := Check{Format: "themed"}
	c.Args.Files = []string{good}
	c.SetEnv(env)
	if err := c.Execute(nil); err != nil {
		t.Fatalf("a good theme: %v", err)
	}
	if !strings.Contains(out.String(), "good.yaml: ok") {
		t.Errorf("stdout = %q", out.String())
	}
	c.Args.Files = []string{good, bad}
	err := c.Execute(nil)
	if err == nil {
		t.Fatal("a bad theme was accepted")
	}
	if want := bad + ":3:1: error: unknown key font [theme.key]"; !strings.Contains(errb.String(), want) {
		t.Errorf("stderr = %q, want it to contain %q", errb.String(), want)
	}
	c.Args.Files = []string{filepath.Join(dir, "missing.yaml")}
	if err := c.Execute(nil); err == nil {
		t.Error("a missing file was accepted")
	}
	nul := filepath.Join(dir, "nul.yaml")
	_ = os.WriteFile(nul, []byte{0}, 0o600)
	c.Args.Files = []string{nul}
	if err := c.Execute(nil); err == nil {
		t.Error("a theme the renderer cannot use was accepted")
	}
}

func TestWithoutEnvironmentBothFail(t *testing.T) {
	if err := (&Dump{Format: "themed"}).Execute(nil); err == nil {
		t.Error("Dump without an environment succeeded")
	}
	c := Check{Format: "themed"}
	c.Args.Files = []string{"x"}
	if err := c.Execute(nil); err == nil {
		t.Error("Check without an environment succeeded")
	}
}

func TestCheckRefusesUnknownFormatAndUnreadableFiles(t *testing.T) {
	env, _, _ := clitest.New()
	c := Check{Format: "nope"}
	c.Args.Files = []string{"x"}
	c.SetEnv(env)
	if err := c.Execute(nil); err == nil {
		t.Error("an unknown format was accepted")
	}
	c = Check{Format: "themed"}
	c.Args.Files = []string{filepath.Join(t.TempDir(), "missing.yaml"), t.TempDir()}
	c.SetEnv(env)
	if err := c.Execute(nil); err == nil || !strings.Contains(err.Error(), "2 of 2") {
		t.Errorf("err = %v", err)
	}
}

func TestDumpToAnUnwritablePath(t *testing.T) {
	env, _, _ := clitest.New()
	c := Dump{Format: "themed", Output: filepath.Join(t.TempDir(), "no", "such", "dir.yaml")}
	c.SetEnv(env)
	if err := c.Execute(nil); err == nil {
		t.Error("an unwritable path was accepted")
	}
}
