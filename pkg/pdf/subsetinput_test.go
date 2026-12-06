package pdf

import (
	"os"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
	"github.com/dihedron/galley/pkg/text/textshape/subset"
)

// TestPDFSubsetDropsTables checks that embedded fonts carry no layout,
// name, post, gasp or VDMX table. The subsetter keeps name, post and gasp
// by default like hb-subset, so the control subset with the default input
// must still have them, otherwise the test proves nothing.
func TestPDFSubsetDropsTables(t *testing.T) {
	const fontFile = "../../testdata/fonts/CrimsonPro-Regular2048.ttf"
	data, err := os.ReadFile(fontFile)
	if err != nil {
		t.Skipf("font fixture missing: %v", err)
	}
	font, err := ot.ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	run := func(input *subset.Input) *ot.Font {
		t.Helper()
		input.AddUnicode('H')
		plan, err := subset.CreatePlan(font, input)
		if err != nil {
			t.Fatal(err)
		}
		out, err := plan.Execute()
		if err != nil {
			t.Fatal(err)
		}
		sub, err := ot.ParseFont(out, 0)
		if err != nil {
			t.Fatal(err)
		}
		return sub
	}

	control := run(subset.NewInput())
	for _, tag := range []ot.Tag{ot.TagName, ot.TagPost} {
		if font.HasTable(tag) && !control.HasTable(tag) {
			t.Errorf("default subset dropped %s, the control is void", tag)
		}
	}

	sub := run(newPDFSubsetInput())
	dropped := []ot.Tag{
		ot.TagGSUB, ot.TagGPOS, ot.TagGDEF,
		ot.TagName, ot.TagPost, ot.TagGasp, ot.MakeTag('V', 'D', 'M', 'X'),
	}
	for _, tag := range dropped {
		if sub.HasTable(tag) {
			t.Errorf("embedded font subset has %s", tag)
		}
	}
	for _, tag := range []ot.Tag{ot.TagHead, ot.TagGlyf, ot.TagHmtx} {
		if !sub.HasTable(tag) {
			t.Errorf("embedded font subset lacks %s", tag)
		}
	}
}
