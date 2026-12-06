package asg

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/dihedron/galley/internal/cli"
)

func run(t *testing.T, in string) (string, string, error) {
	t.Helper()
	var out, errb bytes.Buffer
	c := &Adapt{}
	c.SetEnv(&cli.Env{Stdin: strings.NewReader(in), Stdout: &out, Stderr: &errb})
	err := c.Execute(nil)
	return out.String(), errb.String(), err
}

func TestAdaptBlock(t *testing.T) {
	out, _, err := run(t, `{"type":"block","path":"a.adoc","contents":"= T\n\n{x} text","options":{"attributes":{"x":"v","y":false,"z":true,"n":null,"i":3}}}`)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatal(err)
	}
	b := doc["blocks"].([]any)[0].(map[string]any)
	if in := b["inlines"].([]any)[0].(map[string]any); in["value"] != "v text" {
		t.Errorf("inline %v", in)
	}
	if attrs := doc["attributes"].(map[string]any); attrs["z"] != "" || attrs["i"] != "3" || attrs["y"] != nil {
		t.Errorf("attributes %v", attrs)
	}
}

func TestAdaptInline(t *testing.T) {
	out, errb, err := run(t, `{"type":"inline","contents":"*s* footnote:[n]","options":{}}`)
	if err != nil {
		t.Fatal(err)
	}
	var nodes []map[string]any
	if err := json.Unmarshal([]byte(out), &nodes); err != nil {
		t.Fatal(err)
	}
	if nodes[0]["variant"] != "strong" || !strings.Contains(errb, "asg.omitted") {
		t.Errorf("nodes %v, stderr %q", nodes, errb)
	}
}

func TestAdaptRejectsBadInput(t *testing.T) {
	for name, in := range map[string]string{
		"not json": "{",
		"no type":  `{"contents":"x"}`,
		"empty":    "",
	} {
		if _, _, err := run(t, in); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestAdaptTooLarge(t *testing.T) {
	c := &Adapt{}
	var out bytes.Buffer
	c.SetEnv(&cli.Env{Stdin: strings.NewReader(strings.Repeat(" ", maxInput+1)), Stdout: &out, Stderr: &out})
	if err := c.Execute(nil); err == nil || !strings.Contains(err.Error(), "larger") {
		t.Errorf("error %v", err)
	}
}

func TestAdaptNeedsEnvironment(t *testing.T) {
	if err := (&Adapt{}).Execute(nil); err == nil {
		t.Error("no error without an environment")
	}
}
