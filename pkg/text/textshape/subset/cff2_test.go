package subset

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// TestCFF2SubsetAgainstHBSubset subsets the CFF2 fonts of the HarfBuzz
// tests with several glyph sets, with and without FlagRetainGIDs, and
// compares the CFF2 table with the one hb-subset writes, byte by byte.
// TEXTSHAPE_CFF2_FONTS adds fonts (paths separated by colons), for
// example large ones with many Font DICTs.
func TestCFF2SubsetAgainstHBSubset(t *testing.T) {
	hbSubset := hbSubsetBinary(t)
	fonts := cff2TestFonts(t)

	tmp := t.TempDir()
	cases := 0
	for _, path := range fonts {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Logf("skip %s: %v", path, err)
			continue
		}
		font, err := ot.ParseFont(data, 0)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		n := font.NumGlyphs()
		for _, set := range cff2TestGlyphSets(n) {
			for _, retain := range []bool{false, true} {
				name := fmt.Sprintf("%s/%s", filepath.Base(path), set.name)
				// COLR is dropped: textshape neither subsets it nor
				// adds its layer glyphs to the closure.
				args := []string{"--gids=" + cff2GIDRanges(set.gids), "--no-layout-closure", "--drop-tables+=COLR,CPAL"}
				var flags Flags = FlagNoLayoutClosure
				if retain {
					name += "/retain-gids"
					args = append(args, "--retain-gids")
					flags |= FlagRetainGIDs
				}
				out := filepath.Join(tmp, "hb.otf")
				args = append(args, "--output-file="+out, path)
				if msg, err := exec.Command(hbSubset, args...).CombinedOutput(); err != nil {
					t.Fatalf("%s: hb-subset: %v\n%s", name, err, msg)
				}
				hbData, err := os.ReadFile(out)
				if err != nil {
					t.Fatal(err)
				}
				hbFont, err := ot.ParseFont(hbData, 0)
				if err != nil {
					t.Fatalf("%s: hb-subset output: %v", name, err)
				}
				want, err := hbFont.TableData(ot.TagCFF2)
				if err != nil {
					t.Fatalf("%s: hb-subset wrote no CFF2: %v", name, err)
				}

				input := NewInput()
				input.Flags = flags
				for _, g := range set.gids {
					input.AddGlyph(ot.GlyphID(g))
				}
				plan, err := CreatePlan(font, input)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				res, err := plan.Execute()
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				ourFont, err := ot.ParseFont(res, 0)
				if err != nil {
					t.Fatalf("%s: our output: %v", name, err)
				}
				got, err := ourFont.TableData(ot.TagCFF2)
				if err != nil {
					t.Fatalf("%s: no CFF2: %v", name, err)
				}
				cases++
				if !bytes.Equal(got, want) {
					t.Errorf("%s: CFF2 differs (%d bytes, hb-subset %d)", name, len(got), len(want))
					if d := os.Getenv("HB_SUBSET_DIFF_DIR"); d != "" {
						prefix := filepath.Join(d, strings.ReplaceAll(name, "/", "_"))
						_ = os.MkdirAll(d, 0o755)
						_ = os.WriteFile(prefix+".expected.otf", hbData, 0o644)
						_ = os.WriteFile(prefix+".actual.otf", res, 0o644)
					}
				}
			}
		}
	}
	t.Logf("%d CFF2 subsets compared", cases)
}

// hbSubsetMinVersion is the oldest hb-subset the comparisons accept:
// textshape follows HarfBuzz main from 2026-11-28 on (.notdef outline
// dropped for CFF and CFF2 since 15.2.0).
var hbSubsetMinVersion = [3]int{15, 2, 0}

// hbSubsetBinary returns the hb-subset to compare with: HB_SUBSET_BIN or
// the one in PATH. It skips the test when the binary is older than
// hbSubsetMinVersion. The HarfBuzz tests expect the version of the
// checkout in HB_SUBSET_DATA; an installed release can round
// differently.
func hbSubsetBinary(t *testing.T) string {
	bin := os.Getenv("HB_SUBSET_BIN")
	if bin == "" {
		bin = "hb-subset"
	}
	path, err := exec.LookPath(bin)
	if err != nil {
		t.Skip("hb-subset not available")
	}
	out, err := exec.Command(path, "--version").Output()
	if err != nil {
		t.Skipf("%s --version: %v", path, err)
	}
	// "hb-subset (HarfBuzz) 15.2.0"
	var v [3]int
	fields := strings.Fields(strings.SplitN(string(out), "\n", 2)[0])
	if len(fields) == 0 {
		t.Skipf("%s: no version", path)
	}
	if _, err := fmt.Sscanf(fields[len(fields)-1], "%d.%d.%d", &v[0], &v[1], &v[2]); err != nil {
		t.Skipf("%s: version %q: %v", path, fields[len(fields)-1], err)
	}
	for i := range v {
		if v[i] != hbSubsetMinVersion[i] {
			if v[i] < hbSubsetMinVersion[i] {
				t.Skipf("%s is version %d.%d.%d, the comparison needs %d.%d.%d or later (set HB_SUBSET_BIN)",
					path, v[0], v[1], v[2], hbSubsetMinVersion[0], hbSubsetMinVersion[1], hbSubsetMinVersion[2])
			}
			break
		}
	}
	return path
}

// cff2TestFonts returns the CFF2 fonts of the HarfBuzz tests and those in
// TEXTSHAPE_CFF2_FONTS (paths separated by colons).
func cff2TestFonts(t *testing.T) []string {
	dir := os.Getenv("HB_SUBSET_DATA")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip("HB_SUBSET_DATA not set")
		}
		dir = filepath.Join(home, "tmp", "harfbuzz", "test", "subset", "data")
	}
	hbTest := filepath.Dir(filepath.Dir(dir))
	var fonts []string
	for _, rel := range []string{
		"subset/data/fonts/AdobeVFPrototype.otf",
		"subset/data/fonts/AdobeVFPrototype_vsindex.otf",
		"subset/data/fonts/32bit_var_store.otf",
		"subset/data/fonts/Cantarell-VF-ABC.otf",
		"subset/data/fonts/NotoSansJP-VF.subset.otf",
		"subset/data/fonts/SourceSerif4Variable-Roman_subset.otf",
		"subset/data/fonts/SourceSerif4Variable-Roman-HelloWorld.otf",
		"shape/data/in-house/fonts/NotoSansCJK-VF.abc.otf",
		"api/fonts/TestCFF2VF.otf",
		"api/fonts/AdobeVFPrototype.abc.long_off.otf",
		"api/fonts/noto_handwriting-cff2_colr_1.otf",
		"shape/data/text-rendering-tests/fonts/TestRVRN-CFF2.otf",
		"shape/data/text-rendering-tests/fonts/TestHVAROne.otf",
	} {
		fonts = append(fonts, filepath.Join(hbTest, rel))
	}
	if extra := os.Getenv("TEXTSHAPE_CFF2_FONTS"); extra != "" {
		fonts = append(fonts, filepath.SplitList(extra)...)
	}
	return fonts
}

// TestCFF2InstanceAgainstHBSubset instances the CFF2 fonts of
// cff2TestFonts at several locations (every axis at its minimum, maximum,
// a quarter, the middle and an odd value) and compares the tables that
// full instancing of CFF2 writes with the ones of hb-subset --instance,
// byte by byte: CFF2, hmtx, hhea, vmtx, vhea, OS/2, post and head
// (without checkSumAdjustment). It runs only with HB_SUBSET_BIN: it needs
// hb-subset built from the HarfBuzz checkout, releases differ (12.3.2
// computes other metrics for 32bit_var_store.otf at wght=200).
func TestCFF2InstanceAgainstHBSubset(t *testing.T) {
	if os.Getenv("HB_SUBSET_BIN") == "" {
		t.Skip("HB_SUBSET_BIN not set")
	}
	hbSubset := hbSubsetBinary(t)
	tmp := t.TempDir()
	cases := 0
	tags := []ot.Tag{ot.TagCFF2, ot.TagHmtx, ot.TagHhea, ot.TagVmtx, ot.TagVhea, ot.TagOS2, ot.TagPost, ot.TagHead}
	var instance []byte // the CFF2 instance of the case, before its downgrade
	for _, path := range cff2TestFonts(t) {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Logf("skip %s: %v", path, err)
			continue
		}
		font, err := ot.ParseFont(data, 0)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		fvarData, err := font.TableData(ot.TagFvar)
		if err != nil {
			continue
		}
		fvar, err := ot.ParseFvar(fvarData)
		if err != nil {
			t.Fatalf("%s: fvar: %v", path, err)
		}
		axes := fvar.AxisInfos()
		for li, loc := range []func(a ot.AxisInfo) float32{
			func(a ot.AxisInfo) float32 { return a.MinValue },
			func(a ot.AxisInfo) float32 { return a.MaxValue },
			func(a ot.AxisInfo) float32 { return a.MinValue + (a.MaxValue-a.MinValue)/4 },
			func(a ot.AxisInfo) float32 { return (a.MinValue + a.MaxValue) / 2 },
			func(a ot.AxisInfo) float32 { return a.MinValue + (a.MaxValue-a.MinValue)*0.637 },
		} {
			for _, set := range cff2TestGlyphSets(font.NumGlyphs())[:2] {
				for _, downgrade := range []bool{false, true} {
					name := fmt.Sprintf("%s/%s/loc%d", filepath.Base(path), set.name, li)
					input := NewInput()
					input.Flags = FlagNoLayoutClosure
					tags := tags
					if downgrade {
						name += "/downgrade"
						input.Flags |= FlagDowngradeCFF2
						tags = append([]ot.Tag{ot.TagCFF}, tags[1:]...)
					}
					var spec []string
					for _, a := range axes {
						v := float32(math.Round(float64(loc(a))*100) / 100)
						spec = append(spec, fmt.Sprintf("%s=%g", a.Tag, v))
						input.PinAxisLocation(font, a.Tag, v)
					}
					for _, g := range set.gids {
						input.AddGlyph(ot.GlyphID(g))
					}
					out := filepath.Join(tmp, "hb.otf")
					args := []string{"--gids=" + cff2GIDRanges(set.gids), "--no-layout-closure", "--drop-tables+=COLR,CPAL",
						"--instance=" + strings.Join(spec, ","), "--output-file=" + out, path}
					if downgrade {
						args = append(args, "--downgrade-cff2")
					}
					if msg, err := exec.Command(hbSubset, args...).CombinedOutput(); err != nil {
						t.Fatalf("%s: hb-subset: %v\n%s", name, err, msg)
					}
					hbData, err := os.ReadFile(out)
					if err != nil {
						t.Fatal(err)
					}
					hbFont, err := ot.ParseFont(hbData, 0)
					if err != nil {
						t.Fatalf("%s: hb-subset output: %v", name, err)
					}
					plan, err := CreatePlan(font, input)
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					res, err := plan.Execute()
					if err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					ourFont, err := ot.ParseFont(res, 0)
					if err != nil {
						t.Fatalf("%s: our output: %v", name, err)
					}
					cases++
					var bad []string
					if downgrade {
						if msg := checkCFF2Downgrade(hbFont, ourFont, instance); msg != "" {
							bad = append(bad, "CFF ("+msg+")")
						}
					} else {
						instance = res
					}
					for _, tag := range tags {
						if downgrade && tag == ot.TagCFF {
							continue
						}
						want, _ := hbFont.TableData(tag)
						got, _ := ourFont.TableData(tag)
						if tag == ot.TagHead && len(want) >= 12 && len(got) >= 12 {
							want = append([]byte(nil), want...)
							got = append([]byte(nil), got...)
							copy(want[8:12], []byte{0, 0, 0, 0})
							copy(got[8:12], []byte{0, 0, 0, 0})
						}
						if !bytes.Equal(got, want) {
							bad = append(bad, tag.String())
						}
					}
					if len(bad) > 0 {
						t.Errorf("%s (%s): %s differ", name, strings.Join(spec, ","), strings.Join(bad, ","))
						if d := os.Getenv("HB_SUBSET_DIFF_DIR"); d != "" {
							prefix := filepath.Join(d, strings.ReplaceAll(name, "/", "_"))
							_ = os.MkdirAll(d, 0o755)
							_ = os.WriteFile(prefix+".expected.otf", hbData, 0o644)
							_ = os.WriteFile(prefix+".actual.otf", res, 0o644)
						}
					}
				}
			}
		}
	}
	t.Logf("%d CFF2 instances compared", cases)
}

type cff2TestGlyphSet struct {
	name string
	gids []int
}

// cff2TestGlyphSets returns the glyph sets for a font with n glyphs: all
// of them (at most 3000), the first few, every third and a sparse set.
func cff2TestGlyphSets(n int) []cff2TestGlyphSet {
	seq := func(from, to, step int) []int {
		var s []int
		for g := from; g < to && g < n; g += step {
			s = append(s, g)
		}
		return s
	}
	sparse := map[int]bool{0: true, n - 1: true, n / 2: true, n / 3: true}
	if n > 1 {
		sparse[1] = true
	}
	var sp []int
	for g := range sparse {
		sp = append(sp, g)
	}
	sort.Ints(sp)
	return []cff2TestGlyphSet{
		{"all", seq(0, 3000, 1)},
		{"first", seq(0, 6, 1)},
		{"third", append([]int{0}, seq(1, 3000, 3)...)},
		{"sparse", sp},
	}
}

// cff2GIDRanges writes sorted glyph IDs as hb-subset's --gids ranges.
func cff2GIDRanges(gids []int) string {
	var parts []string
	for i := 0; i < len(gids); {
		j := i
		for j+1 < len(gids) && gids[j+1] == gids[j]+1 {
			j++
		}
		if j > i {
			parts = append(parts, fmt.Sprintf("%d-%d", gids[i], gids[j]))
		} else {
			parts = append(parts, fmt.Sprint(gids[i]))
		}
		i = j + 1
	}
	return strings.Join(parts, ",")
}

// TestCFF2BlendHintCount checks that the subroutine walkers keep the n
// blended values of a blend on the stack: stems declared with blended
// operands count for the hintmask, whose mask length depends on them.
// None of the CFF2 test fonts has such a CharString.
func TestCFF2BlendHintCount(t *testing.T) {
	dir := os.Getenv("HB_SUBSET_DATA")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip("HB_SUBSET_DATA not set")
		}
		dir = filepath.Join(home, "tmp", "harfbuzz", "test", "subset", "data")
	}
	data, err := os.ReadFile(filepath.Join(dir, "fonts", "AdobeVFPrototype.otf"))
	if err != nil {
		t.Skip(err)
	}
	font, err := ot.ParseFont(data, 0)
	if err != nil {
		t.Fatal(err)
	}
	table, err := font.TableData(ot.TagCFF2)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ot.ParseCFF2(table, font.NumGlyphs())
	if err != nil {
		t.Fatal(err)
	}
	k := c.VarStore.RegionIndexCount(0)
	if k == 0 {
		t.Fatal("VarData 0 has no regions")
	}

	// blended pushes n default values, n*k deltas and n, then blend
	blended := func(k int, values ...int) []byte {
		var b []byte
		for _, v := range values {
			b = append(b, encodeCharStringInt(v)...)
		}
		for i := 0; i < len(values)*k; i++ {
			b = append(b, encodeCharStringInt(1)...)
		}
		b = append(b, encodeCharStringInt(len(values))...)
		return append(b, 16)
	}
	for _, tc := range []struct {
		name     string
		prefix   []byte
		k, hints int
	}{
		// hstem with two blended stems, two implicit vstems before
		// hintmask: 4 hints
		{"ivs 0", nil, k, 4},
		// vsindex 7 selects no VarData: blend has no deltas to drop
		{"vsindex 7", append(encodeCharStringInt(7), 15), 0, 4},
	} {
		cs := append([]byte{}, tc.prefix...)
		cs = append(cs, blended(tc.k, 10, 20, 50, 20)...)
		cs = append(cs, 1) // hstem
		cs = append(cs, blended(tc.k, 30, 40, 90, 40)...)
		cs = append(cs, 19, 0xf0) // hintmask, 1 mask byte
		cs = append(cs, encodeCharStringInt(5)...)
		cs = append(cs, encodeCharStringInt(5)...)
		cs = append(cs, 5) // rlineto

		vars := &csVarState{vs: c.VarStore}
		if got := computeTotalHintCount(cs, nil, nil, 107, 107, vars); got != tc.hints {
			t.Errorf("%s: %d hints, want %d", tc.name, got, tc.hints)
		}
		if got := computeTotalHintCount(cs, nil, nil, 107, 107, nil); got == tc.hints {
			t.Errorf("%s: without the CFF2 state the hints still count %d", tc.name, got)
		}
	}
}
