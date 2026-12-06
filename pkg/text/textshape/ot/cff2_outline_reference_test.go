package ot

// Reference check of CFF2 outlines against fontTools at several
// locations of the design space.
//
// The fontTools script picks the locations from fvar as normalized
// F2DOT14 values (the default, each axis at -1, -0.25, 0.5 and 1, and a
// few combinations of all axes) and draws every glyph at each with
// getGlyphSet(normalized=True). GlyphOutline of CFF2 draws at the same
// coordinates, and the two paths must agree.

import (
	"bufio"
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// cff2OutlineDumpScript writes a line "L c1,c2,..." per location
// (normalized F2DOT14 coordinates, empty for the default), followed by a
// line per glyph as in cffOutlineDumpScript.
const cff2OutlineDumpScript = `
import sys
from fontTools.ttLib import TTFont
from fontTools.pens.recordingPen import RecordingPen
f = TTFont(sys.argv[1])
axes = [a.axisTag for a in f["fvar"].axes] if "fvar" in f else []
n = len(axes)
locs = [None]
for j in range(n):
    for v in (-16384, -4096, 8192, 16384):
        c = [0] * n
        c[j] = v
        locs.append(c)
if n > 1:
    locs.append([16384] * n)
    locs.append([-16384] * n)
    locs.append([(11469 if j % 2 == 0 else -6554) for j in range(n)])
    locs.append([(-6554 if j % 2 == 0 else 11469) for j in range(n)])
out = sys.stdout
for c in locs:
    if c is None:
        out.write("L\n")
        gs = f.getGlyphSet()
    else:
        out.write("L %s\n" % ",".join(str(v) for v in c))
        gs = f.getGlyphSet(location={t: v / 16384 for t, v in zip(axes, c)}, normalized=True)
    for gid, name in enumerate(f.getGlyphOrder()):
        pen = RecordingPen()
        gs[name].draw(pen)
        ops = []
        for op, args in pen.value:
            if op == "moveTo":
                ops.append("M %r %r" % args[0])
            elif op == "lineTo":
                ops.append("L %r %r" % args[0])
            elif op == "curveTo":
                ops.append("C " + " ".join("%r %r" % p for p in args))
        out.write("%d\t%s\n" % (gid, "|".join(ops)))
`

// cff2OutlineKnownBad lists the number of glyph drawings (glyph times
// location) per font that differ today. More differences fail the test,
// fewer are logged so the number can be lowered.
//
// Baseline 2026-11-28: all drawings match.
var cff2OutlineKnownBad = map[string]int{}

func TestCFF2OutlinesAgainstFontTools(t *testing.T) {
	dir := os.Getenv("HB_SUBSET_DATA")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip("HB_SUBSET_DATA not set")
		}
		dir = filepath.Join(home, "tmp", "harfbuzz", "test", "subset", "data")
	}
	if err := exec.Command("python3", "-I", "-c", "import fontTools").Run(); err != nil {
		t.Skip("python3 with fontTools not available")
	}

	// Paths relative to the test directory of the HarfBuzz checkout.
	hbTest := filepath.Dir(filepath.Dir(dir))
	for _, rel := range []string{
		// two axes, avar, vsindex in the Private DICT
		"subset/data/fonts/AdobeVFPrototype.otf",
		// vsindex in the CharStrings
		"subset/data/fonts/AdobeVFPrototype_vsindex.otf",
		// VarData with 32-bit deltas
		"subset/data/fonts/32bit_var_store.otf",
		"subset/data/fonts/Cantarell-VF-ABC.otf",
		// two Font DICTs, FDSelect format 0 and 3
		"subset/data/fonts/NotoSansJP-VF.subset.otf",
		"subset/data/fonts/SourceSerif4Variable-Roman_subset.otf",
		"subset/data/fonts/SourceSerif4Variable-Roman-HelloWorld.otf",
		"shape/data/in-house/fonts/NotoSansCJK-VF.abc.otf",
		"api/fonts/TestCFF2VF.otf",
		// INDEX with 4-byte offsets
		"api/fonts/AdobeVFPrototype.abc.long_off.otf",
		// no fvar, no blends
		"api/fonts/noto_handwriting-cff2_colr_1.otf",
		"shape/data/text-rendering-tests/fonts/TestRVRN-CFF2.otf",
		"shape/data/text-rendering-tests/fonts/TestHVAROne.otf",
	} {
		name := filepath.Base(rel)
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(hbTest, rel)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Skipf("%s not found", path)
			}
			face, err := LoadFaceFromData(data, 0)
			if err != nil {
				t.Fatal(err)
			}
			cff2 := face.CFF2()
			if cff2 == nil {
				t.Fatal("no CFF2 table parsed")
			}
			out, err := exec.Command("python3", "-I", "-c", cff2OutlineDumpScript, path).Output()
			if err != nil {
				t.Fatalf("fontTools: %v", err)
			}
			var coords []int
			var drawings, bad, locations int
			sc := bufio.NewScanner(bytes.NewReader(out))
			sc.Buffer(nil, 1<<20)
			for sc.Scan() {
				line := sc.Text()
				if loc, ok := strings.CutPrefix(line, "L"); ok {
					coords = nil
					for _, s := range strings.Split(strings.TrimSpace(loc), ",") {
						if s == "" {
							continue
						}
						v, err := strconv.Atoi(s)
						if err != nil {
							t.Fatal(err)
						}
						coords = append(coords, v)
					}
					locations++
					continue
				}
				gidStr, path, _ := strings.Cut(line, "\t")
				gid, err := strconv.Atoi(gidStr)
				if err != nil {
					t.Fatal(err)
				}
				want, err := parseCFFRefPath(path)
				if err != nil {
					t.Fatalf("glyph %d: %v", gid, err)
				}
				var outline GlyphOutline
				if coords == nil {
					outline, _ = face.GlyphOutline(GlyphID(gid))
				} else {
					outline, _ = cff2.GlyphOutline(GlyphID(gid), coords)
				}
				d := diffCFFRefPath(normalizeCFFRefPath(want), normalizeCFFRefPath(cffOutlineSegments(outline)))
				drawings++
				if d != "" {
					if bad < 5 {
						t.Logf("glyph %d at %v: %s", gid, coords, d)
					}
					bad++
				}
			}
			if err := sc.Err(); err != nil {
				t.Fatal(err)
			}
			t.Logf("%d glyphs at %d locations", cff2.NumGlyphs(), locations)
			known := cff2OutlineKnownBad[name]
			if bad > known {
				t.Errorf("REGRESSION: %d of %d drawings differ (known: %d)", bad, drawings, known)
			} else if bad < known {
				t.Logf("PROGRESS: %d of %d drawings differ (known: %d), update cff2OutlineKnownBad", bad, drawings, known)
			}
		})
	}
}
