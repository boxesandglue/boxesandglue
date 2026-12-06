package ot

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// TestAvar2ShapeAgainstHBShape shapes every mapped character of the avar
// version 2 fonts of the HarfBuzz subset tests at several locations and
// compares glyphs and advances with hb-shape. avar2 moves hidden axes
// through its ItemVariationStore (RobotoDelta: wght=600 also sets the
// parametric axes), so the advances depend on the avar2 deltas. It is
// skipped without hb-shape or the HarfBuzz checkout (HB_SUBSET_DATA,
// default ~/tmp/harfbuzz/test/subset/data).
func TestAvar2ShapeAgainstHBShape(t *testing.T) {
	hbShape, err := exec.LookPath("hb-shape")
	if err != nil {
		t.Skip("hb-shape not installed")
	}
	dataDir := os.Getenv("HB_SUBSET_DATA")
	if dataDir == "" {
		dataDir = filepath.Join(os.Getenv("HOME"), "tmp/harfbuzz/test/subset/data")
	}
	fonts := []string{
		"RobotoDelta-Roman-VF-subset.ttf",
		"RobotoDelta-NullVarStore-VF.ttf",
		"avar2-region-endpoints.ttf",
		"avar2-region-endpoints-negative.ttf",
	}
	glyphRe := regexp.MustCompile(`(\d+)(?:@-?\d+,-?\d+)?\+(-?\d+)`)
	checked := 0
	for _, name := range fonts {
		data, err := os.ReadFile(filepath.Join(dataDir, "fonts", name))
		if err != nil {
			t.Logf("%s: %v, skipped", name, err)
			continue
		}
		font, err := ParseFont(data, 0)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		avarData, _ := font.TableData(TagAvar)
		if avar, err := ParseAvar(avarData); err != nil || !avar.HasV2Data() {
			t.Fatalf("%s: no avar version 2 (%v)", name, err)
		}
		fvarData, _ := font.TableData(TagFvar)
		fvar, _ := ParseFvar(fvarData)
		cmapData, _ := font.TableData(TagCmap)
		cmap, err := ParseCmap(cmapData)
		if err != nil {
			t.Fatalf("%s: cmap: %v", name, err)
		}
		var runes []rune
		for r := range cmap.CollectMapping() {
			if r > ' ' {
				runes = append(runes, r)
			}
		}
		slices.Sort(runes)
		text := string(runes)

		// Each axis at its minimum and maximum, and all of them at 30%
		// between default and maximum.
		var specs [][]Variation
		var mid []Variation
		for _, a := range fvar.AxisInfos() {
			specs = append(specs, []Variation{{a.Tag, a.MinValue}}, []Variation{{a.Tag, a.MaxValue}})
			mid = append(mid, Variation{a.Tag, a.DefaultValue + (a.MaxValue-a.DefaultValue)*0.3})
		}
		specs = append(specs, mid)
		for _, vars := range specs {
			var parts []string
			for _, v := range vars {
				parts = append(parts, fmt.Sprintf("%s=%g", v.Tag, v.Value))
			}
			spec := strings.Join(parts, ",")
			out, err := exec.Command(hbShape, "--no-glyph-names", "--no-clusters",
				"--variations="+spec, filepath.Join(dataDir, "fonts", name), text).Output()
			if err != nil {
				t.Fatalf("%s %s: hb-shape: %v", name, spec, err)
			}
			var want []string
			for _, m := range glyphRe.FindAllStringSubmatch(string(out), -1) {
				want = append(want, m[1]+"+"+m[2])
			}

			shaper, err := NewShaper(font)
			if err != nil {
				t.Fatal(err)
			}
			shaper.SetVariations(vars)
			buf := NewBuffer()
			buf.AddString(text)
			buf.GuessSegmentProperties()
			shaper.Shape(buf, nil)
			var got []string
			for i := range buf.Info {
				got = append(got, strconv.Itoa(int(buf.Info[i].GlyphID))+"+"+strconv.Itoa(int(buf.Pos[i].XAdvance)))
			}
			if !slices.Equal(got, want) {
				t.Errorf("%s %s:\n got %v\nwant %v", name, spec, got, want)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Skip("no avar2 font found")
	}
	t.Logf("%d locations compared", checked)
}
