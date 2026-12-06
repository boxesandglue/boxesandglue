package command

import (
	"bytes"
	"strings"
	"testing"

	"github.com/dihedron/galley/internal/cli/clitest"
)

func TestExitCodes(t *testing.T) {
	for name, tc := range map[string]struct {
		args []string
		want int
		out  string // in stdout
		err  string // in stderr
	}{
		"version":                   {[]string{"version"}, ExitOK, "galley v", ""},
		"version alias":             {[]string{"v", "-v"}, ExitOK, "License", ""},
		"renderer list":             {[]string{"renderer", "list"}, ExitOK, "themed", ""},
		"renderer show":             {[]string{"renderer", "show", "themed"}, ExitOK, ".sty", ""},
		"unknown renderer":          {[]string{"renderer", "show", "nope"}, ExitFailure, "", "unknown output format"},
		"theme dump":                {[]string{"theme", "dump", "-b", "themed"}, ExitOK, "color: black", ""},
		"theme of a format without": {[]string{"theme", "dump", "-b", "plain"}, ExitFailure, "", "no theme"},
		"missing -b":                {[]string{"theme", "dump"}, ExitUsage, "", "backend"},
		"unknown command":           {[]string{"frobnicate"}, ExitUsage, "", "frobnicate"},
		"unknown flag":              {[]string{"version", "--nope"}, ExitUsage, "", "nope"},
		"help":                      {[]string{"--help"}, ExitOK, "Usage", ""},
		"no command":                {nil, ExitUsage, "", "specify one command"},
	} {
		t.Run(name, func(t *testing.T) {
			env, out, errb := clitest.New()
			if got := RunWith(tc.args, env); got != tc.want {
				t.Errorf("exit code %d, want %d\nstdout: %s\nstderr: %s", got, tc.want, out, errb)
			}
			if !strings.Contains(out.String(), tc.out) {
				t.Errorf("stdout %q lacks %q", out, tc.out)
			}
			if !strings.Contains(errb.String(), tc.err) {
				t.Errorf("stderr %q lacks %q", errb, tc.err)
			}
		})
	}
}

// FR-32: diagnostics and logs go to standard error only.
func TestResultsGoToStdoutAndProblemsToStderr(t *testing.T) {
	env, out, errb := clitest.New()
	RunWith([]string{"renderer", "show", "nope"}, env)
	if out.Len() != 0 {
		t.Errorf("an error wrote to stdout: %q", out)
	}
	if errb.Len() == 0 {
		t.Error("an error wrote nothing to stderr")
	}
}

func TestRunUsesTheBuiltInRenderers(t *testing.T) {
	var out, errb bytes.Buffer
	if code := Run([]string{"renderer", "list"}, &out, &errb); code != ExitOK || !strings.Contains(out.String(), "text") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, out.String(), errb.String())
	}
}
