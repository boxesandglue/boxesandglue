package subset

import (
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

func tag(s string) ot.Tag { return ot.MakeTag(s[0], s[1], s[2], s[3]) }

func TestInputLayoutFeatures(t *testing.T) {
	check := func(t *testing.T, in *Input, want map[string]bool) {
		t.Helper()
		for f, keep := range want {
			if got := in.ShouldKeepFeature(tag(f)); got != keep {
				t.Errorf("ShouldKeepFeature(%s) = %v, want %v", f, got, keep)
			}
		}
	}

	t.Run("default list", func(t *testing.T) {
		check(t, NewInput(), map[string]bool{
			"ccmp": true, "liga": true, "kern": true, "mark": true,
			"init": true, "pref": true, "vert": true,
			"ss01": false, "dlig": false, "smcp": false, "tnum": false,
		})
	})
	t.Run("KeepFeature adds to the default list", func(t *testing.T) {
		in := NewInput()
		in.KeepFeature(tag("dlig"))
		check(t, in, map[string]bool{"dlig": true, "liga": true, "ss01": false})
	})
	t.Run("DropFeature", func(t *testing.T) {
		in := NewInput()
		in.DropFeature(tag("kern"))
		check(t, in, map[string]bool{"kern": false, "liga": true})
	})
	t.Run("SetLayoutFeatures replaces", func(t *testing.T) {
		in := NewInput()
		in.SetLayoutFeatures(tag("kern"))
		check(t, in, map[string]bool{"kern": true, "liga": false, "ccmp": false})
		in.SetLayoutFeatures()
		check(t, in, map[string]bool{"kern": false})
	})
	t.Run("KeepAllFeatures", func(t *testing.T) {
		in := NewInput()
		in.KeepAllFeatures()
		check(t, in, map[string]bool{"ss01": true, "dlig": true, "liga": true})
		in.DropFeature(tag("ss01"))
		in.KeepFeature(tag("liga"))
		check(t, in, map[string]bool{"ss01": false, "dlig": true, "liga": true})
	})
}

func TestInputLayoutScripts(t *testing.T) {
	in := NewInput()
	for _, s := range []string{"DFLT", "latn", "arab"} {
		if !in.ShouldKeepScript(tag(s)) {
			t.Errorf("default: ShouldKeepScript(%s) = false", s)
		}
	}
	in.SetLayoutScripts(tag("latn"))
	if !in.ShouldKeepScript(tag("latn")) || in.ShouldKeepScript(tag("arab")) {
		t.Error("SetLayoutScripts(latn) not applied")
	}
	in.KeepAllScripts()
	if !in.ShouldKeepScript(tag("arab")) {
		t.Error("KeepAllScripts not applied")
	}
}
