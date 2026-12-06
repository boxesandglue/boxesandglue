package cli_test

import (
	"strings"
	"testing"

	"github.com/dihedron/galley/internal/cli"
	"github.com/dihedron/galley/internal/cli/clitest"
)

func TestHolder(t *testing.T) {
	var h cli.Holder
	if _, err := h.Env(); err == nil {
		t.Error("Env worked before SetEnv")
	}
	env, _, _ := clitest.New()
	h.SetEnv(env)
	if got, err := h.Env(); err != nil || got != env {
		t.Errorf("Env = %v, %v", got, err)
	}
}

func TestRenderer(t *testing.T) {
	env, _, _ := clitest.New()
	if r, err := env.Renderer("plain"); err != nil || r == nil {
		t.Errorf("plain: %v, %v", r, err)
	}
	for name, want := range map[string]string{"": "no output format", "nope": "unknown output format"} {
		if _, err := env.Renderer(name); err == nil || !strings.Contains(err.Error(), want) || !strings.Contains(err.Error(), "themed") {
			t.Errorf("%q: %v, want %q and the list of formats", name, err, want)
		}
	}
}
