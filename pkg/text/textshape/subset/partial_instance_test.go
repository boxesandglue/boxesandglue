package subset

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// partialInstanceTables are the tables TestPartialInstanceAgainstHBSubset
// compares through fontTools dumps: those whose partial instancing is
// ported (textshape#8 C2; GSUB with its FeatureVariations since C4b;
// avar since C4c2: the objects of an avar2 table are packed in another
// order than by HarfBuzz' serializer).
var partialInstanceTables = []string{"GDEF", "GSUB", "GPOS", "HVAR", "VVAR", "MVAR", "avar"}

// partialInstanceRawTables are the tables TestPartialInstanceAgainstHBSubset
// compares byte by byte (textshape#8 C3: gvar, cvar and cvt, and the
// glyf instance at the new default; C4a: fvar and STAT; C5: CFF2).
var partialInstanceRawTables = []ot.Tag{
	ot.TagGvar, ot.TagCvar, ot.TagCvt, ot.TagGlyf, ot.TagLoca, ot.TagHmtx, ot.TagVmtx, ot.TagMaxp,
	ot.TagFvar, ot.TagSTAT, ot.TagCFF2,
}

// partialInstanceKnownDiffs are the cases of
// TestPartialInstanceAgainstHBSubset that differ from hb-subset (HarfBuzz
// main d7964c5c1), with the reason:
//
//   - RobotoFlex-Variable.ttf/2 (every axis with a new default): the
//     instanced GDEF (126535 bytes) does not fit the buffer hb-subset
//     estimates from the source GDEF (43035 + 8192 bytes), GDEF is
//     serialized three times, and every run of GDEF::subset calls
//     remap_varidx_after_instantiation on the map the run before already
//     remapped. Most devices then map to "no variations" and are dropped,
//     the rest point to wrong rows. Remapping three times reproduces
//     hb-subset's GPOS exactly; textshape remaps once.
//   - googlesansflex_subset.ttf/2 with IUP (every axis with a new default;
//     without IUP hb-subset fails with "Operation failed") and
//     google_symbols_subset_test.ttf/2 (9 regions twice in hb-subset's
//     gvar, found once the FeatureVariations closure matched, C4b): hb-subset
//     leaves tuples with the same region unmerged. After the rebase of
//     one axis removes it from a region (a tombstone in the region's
//     hb_hashmap_t), setting the new tent of another axis whose probe
//     chain passes that tombstone writes into the tombstone and keeps the
//     old item: the region holds wght twice, lookups find the new tent,
//     but hash and equality see both, so merge_tuple_variations keeps
//     the tuples apart. The gvar of hb-subset is larger and its deltas are
//     rounded per tuple; textshape merges by content (hb_hashmap_t::set_with_hash
//     in hb-map.hh:269-329).
var partialInstanceKnownDiffs = map[string]string{
	"RobotoFlex-Variable.ttf/2":        "hb-subset remaps the GDEF variation indices once per GDEF retry",
	"google_symbols_subset_test.ttf/2": "hb-subset's region hash maps keep a stale axis after a tombstone",
	"googlesansflex_subset.ttf/2":      "hb-subset's region hash maps keep a stale axis after a tombstone",
}

// partialInstanceExtraSpecs are further instance specs per font: narrow
// ranges of the avar2 font RobotoDelta whose avar2 reachable ranges cull
// gvar tuples (textshape#8 C4c2), which the generic specs do not.
var partialInstanceExtraSpecs = map[string][]string{
	"RobotoDelta-Roman-VF-subset.ttf": {
		"wght=900:1000", "opsz=8:9", "opsz=100:144", "wdth=25:30",
		"wght=100:150,opsz=8:10", "YOPQ=250:280",
	},
}

// partialInstanceSpecs returns hb-subset --instance specs for partial
// instances of a font with the given axes: the first axis pinned off its
// default, every axis limited to a range around its default, every axis
// limited with a new default, and the first axis pinned at its default
// with the others limited.
func partialInstanceSpecs(axes []ot.AxisInfo) []string {
	r := func(v float32) float32 { return float32(math.Round(float64(v)*100) / 100) }
	var specs []string
	if len(axes) > 1 {
		a := axes[0]
		specs = append(specs, fmt.Sprintf("%s=%g", a.Tag, r(a.MinValue+(a.MaxValue-a.MinValue)*0.25)))
	}
	var ranged, newDefault, pinFirst []string
	for i, a := range axes {
		lo := r(a.MinValue + (a.DefaultValue-a.MinValue)*0.3)
		hi := r(a.MaxValue - (a.MaxValue-a.DefaultValue)*0.4)
		ranged = append(ranged, fmt.Sprintf("%s=%g:%g", a.Tag, lo, hi))
		def := r(lo + (hi-lo)*0.6)
		newDefault = append(newDefault, fmt.Sprintf("%s=%g:%g:%g", a.Tag, lo, def, hi))
		if i == 0 {
			pinFirst = append(pinFirst, fmt.Sprintf("%s=%g", a.Tag, a.DefaultValue))
		} else {
			pinFirst = append(pinFirst, fmt.Sprintf("%s=%g:%g", a.Tag, lo, hi))
		}
	}
	specs = append(specs, strings.Join(ranged, ","), strings.Join(newDefault, ","))
	if len(axes) > 1 {
		specs = append(specs, strings.Join(pinFirst, ","))
	}
	return specs
}

// TestPartialInstanceAgainstHBSubset instances the variable fonts of the
// HarfBuzz subset tests partially, with every code point, with and
// without FlagOptimizeIUPDeltas, and compares GDEF, GSUB, GPOS, HVAR, VVAR
// and MVAR with hb-subset through fontTools dumps, gvar, cvar, cvt, glyf,
// loca, hmtx, vmtx, maxp, fvar, STAT and CFF2 byte by byte (avar by dump,
// its avar2 objects are ordered differently). TEXTSHAPE_CFF2_FONTS adds
// fonts (paths separated by colons). It runs only with HB_SUBSET_BIN set
// to an hb-subset built from the HarfBuzz checkout (see
// hb-subset-from-checkout).
func TestPartialInstanceAgainstHBSubset(t *testing.T) {
	if os.Getenv("HB_SUBSET_BIN") == "" {
		t.Skip("HB_SUBSET_BIN not set")
	}
	if err := exec.Command("python3", "-I", "-c", "import fontTools").Run(); err != nil {
		t.Skip("python3 with fontTools not available")
	}
	hbSubset := hbSubsetBinary(t)
	fontsDir := filepath.Join(hbSubsetDataDir(t), "fonts")
	paths, _ := filepath.Glob(filepath.Join(fontsDir, "*.[ot]tf"))
	if extra := os.Getenv("TEXTSHAPE_CFF2_FONTS"); extra != "" {
		paths = append(paths, strings.Split(extra, ":")...)
	}
	tmp := t.TempDir()

	type pcase struct {
		name, spec, ours, hb string
		oursFont, hbFont     string
		rawBad               []string
	}
	var cases []pcase
	var manifest strings.Builder
	tags := strings.Join(partialInstanceTables, ",")
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		font, err := ot.ParseFont(data, 0)
		if err != nil || !font.HasTable(ot.TagFvar) {
			continue
		}
		fvarData, _ := font.TableData(ot.TagFvar)
		fvar, err := ot.ParseFvar(fvarData)
		if err != nil {
			t.Fatalf("%s: fvar: %v", path, err)
		}
		var runes []rune
		if cmapData, err := font.TableData(ot.TagCmap); err == nil {
			if cmap, err := ot.ParseCmap(cmapData); err == nil {
				for r := range cmap.CollectMapping() {
					runes = append(runes, r)
				}
			}
		}
		specs := append(partialInstanceSpecs(fvar.AxisInfos()), partialInstanceExtraSpecs[filepath.Base(path)]...)
		for si, spec := range specs {
			for _, iup := range []bool{false, true} {
				name := fmt.Sprintf("%s/%d", filepath.Base(path), si)
				if iup {
					name += ".iup"
				}
				hbOut := filepath.Join(tmp, fmt.Sprintf("hb%04d%s", len(cases), filepath.Ext(path)))
				args := []string{"--unicodes=*", "--drop-tables+=COLR,CPAL", "--instance=" + spec, "--output-file=" + hbOut, path}
				if iup {
					args = append(args, "--optimize")
				}
				if msg, err := exec.Command(hbSubset, args...).CombinedOutput(); err != nil {
					t.Logf("%s (%s): hb-subset: %v %s", name, spec, err, msg)
					continue
				}
				input := NewInput()
				input.DropTable(ot.MakeTag('C', 'O', 'L', 'R'))
				input.DropTable(ot.MakeTag('C', 'P', 'A', 'L'))
				if _, err := applyHBSubsetInstance(input, font, spec); err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				for _, r := range runes {
					input.AddUnicode(r)
				}
				if iup {
					input.Flags |= FlagOptimizeIUPDeltas
				}
				plan, err := CreatePlan(font, input)
				if err != nil {
					t.Fatalf("%s: %v", name, err)
				}
				res, err := plan.Execute()
				if err != nil {
					t.Errorf("%s (%s): %v", name, spec, err)
					continue
				}
				ours := filepath.Join(tmp, fmt.Sprintf("ts%04d%s", len(cases), filepath.Ext(path)))
				if err := os.WriteFile(ours, res, 0o644); err != nil {
					t.Fatal(err)
				}
				c := pcase{name: name, spec: spec, ours: ours + ".txt", hb: hbOut + ".txt", oursFont: ours, hbFont: hbOut}
				hbData, err := os.ReadFile(hbOut)
				if err != nil {
					t.Fatal(err)
				}
				c.rawBad = diffRawTables(t, res, hbData, partialInstanceRawTables)
				fmt.Fprintf(&manifest, "%s\t%s\t%s\n%s\t%s\t%s\n", ours, c.ours, tags, hbOut, c.hb, tags)
				cases = append(cases, c)
			}
		}
	}

	script := filepath.Join(tmp, "dump.py")
	manifestPath := filepath.Join(tmp, "manifest.txt")
	if err := os.WriteFile(script, []byte(hbSubsetDumpScript), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, []byte(manifest.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if msg, err := exec.Command("python3", "-I", script, manifestPath).CombinedOutput(); err != nil {
		t.Fatalf("dump: %v\n%s", err, msg)
	}
	bad := 0
	for _, c := range cases {
		a, err1 := os.ReadFile(c.ours)
		b, err2 := os.ReadFile(c.hb)
		if err1 != nil || err2 != nil {
			t.Fatalf("%s: dumps missing", c.name)
		}
		got, want := splitHBDump(string(a)), splitHBDump(string(b))
		var diff []string
		for _, tag := range partialInstanceTables {
			if got[tag] != want[tag] {
				diff = append(diff, tag)
			}
		}
		diff = append(diff, c.rawBad...)
		reason, known := partialInstanceKnownDiffs[strings.TrimSuffix(c.name, ".iup")]
		if known && len(diff) == 0 {
			t.Logf("%s matches now (known: %s)", c.name, reason)
		}
		if len(diff) > 0 {
			bad++
			if known {
				t.Logf("%s: %s differ (known: %s)", c.name, strings.Join(diff, ","), reason)
			} else {
				t.Errorf("%s (%s): %s differ", c.name, c.spec, strings.Join(diff, ","))
			}
			if d := os.Getenv("HB_SUBSET_DIFF_DIR"); d != "" {
				prefix := filepath.Join(d, strings.ReplaceAll(c.name, "/", "_"))
				_ = os.MkdirAll(d, 0o755)
				_ = os.WriteFile(prefix+".actual.txt", a, 0o644)
				_ = os.WriteFile(prefix+".expected.txt", b, 0o644)
				if f, err := os.ReadFile(c.oursFont); err == nil {
					_ = os.WriteFile(prefix+".actual"+filepath.Ext(c.oursFont), f, 0o644)
				}
				if f, err := os.ReadFile(c.hbFont); err == nil {
					_ = os.WriteFile(prefix+".expected"+filepath.Ext(c.hbFont), f, 0o644)
				}
			}
		}
	}
	t.Logf("%d partial instances compared, %d differ", len(cases), bad)
}

// diffRawTables returns the tags of the tables that differ between two
// fonts, byte by byte (missing in one of them counts as different).
func diffRawTables(t *testing.T, a, b []byte, tags []ot.Tag) []string {
	fa, err := ot.ParseFont(a, 0)
	if err != nil {
		t.Fatal(err)
	}
	fb, err := ot.ParseFont(b, 0)
	if err != nil {
		t.Fatal(err)
	}
	var bad []string
	for _, tag := range tags {
		da, errA := fa.TableData(tag)
		db, errB := fb.TableData(tag)
		if (errA == nil) != (errB == nil) || string(da) != string(db) {
			bad = append(bad, strings.TrimSpace(tag.String()))
		}
	}
	return bad
}
