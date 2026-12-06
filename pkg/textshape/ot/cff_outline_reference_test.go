package ot

// Reference check of CFF outlines against fontTools.
//
// Every glyph of a font is drawn with GlyphOutline and with fontTools'
// RecordingPen (absolute coordinates), and the two paths must agree. The
// fonts come from the test directory of a HarfBuzz checkout (found via
// HB_SUBSET_DATA, which points to its test/subset/data); a missing font
// or python3 with fontTools skips.

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// cffOutlineDumpScript writes one line per glyph: the glyph ID followed by
// the pen operations, "M x y", "L x y" or "C x1 y1 x2 y2 x3 y3", separated
// by "|". A contour that does not end on its start point gets no closing
// line, matching GlyphOutline; the comparison drops closing lines on both
// sides anyway.
const cffOutlineDumpScript = `
import sys
from fontTools.ttLib import TTFont
from fontTools.pens.recordingPen import RecordingPen
f = TTFont(sys.argv[1])
gs = f.getGlyphSet()
out = sys.stdout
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

// cffRefPoint is a point of a reference path.
type cffRefPoint struct{ x, y float64 }

// cffRefSegment is one pen operation: 'M', 'L' or 'C' with 1 or 3 points.
type cffRefSegment struct {
	op  byte
	pts []cffRefPoint
}

// normalizeCFFRefPath drops a closing line to the contour start, which
// HarfBuzz' draw session adds (hb-draw.hh close_path) and fontTools does
// not.
func normalizeCFFRefPath(segs []cffRefSegment) []cffRefSegment {
	var out []cffRefSegment
	start := -1
	flush := func() {
		if start < 0 || len(out)-start < 2 {
			return
		}
		last := out[len(out)-1]
		s := out[start].pts[0]
		if last.op == 'L' && last.pts[0] == s {
			out = out[:len(out)-1]
		}
	}
	for _, seg := range segs {
		if seg.op == 'M' {
			flush()
			start = len(out)
		}
		out = append(out, seg)
	}
	flush()
	return out
}

func parseCFFRefPath(s string) ([]cffRefSegment, error) {
	if s == "" {
		return nil, nil
	}
	var segs []cffRefSegment
	for _, part := range strings.Split(s, "|") {
		fields := strings.Fields(part)
		seg := cffRefSegment{op: fields[0][0]}
		for i := 1; i+1 < len(fields); i += 2 {
			x, err := strconv.ParseFloat(fields[i], 64)
			if err != nil {
				return nil, err
			}
			y, err := strconv.ParseFloat(fields[i+1], 64)
			if err != nil {
				return nil, err
			}
			seg.pts = append(seg.pts, cffRefPoint{x, y})
		}
		segs = append(segs, seg)
	}
	return segs, nil
}

func cffOutlineSegments(o GlyphOutline) []cffRefSegment {
	var segs []cffRefSegment
	for _, s := range o.Segments {
		p := func(i int) cffRefPoint { return cffRefPoint{float64(s.Args[i].X), float64(s.Args[i].Y)} }
		switch s.Op {
		case SegmentMoveTo:
			segs = append(segs, cffRefSegment{'M', []cffRefPoint{p(0)}})
		case SegmentLineTo:
			segs = append(segs, cffRefSegment{'L', []cffRefPoint{p(0)}})
		case SegmentCubeTo:
			segs = append(segs, cffRefSegment{'C', []cffRefPoint{p(0), p(1), p(2)}})
		case SegmentQuadTo:
			segs = append(segs, cffRefSegment{'Q', []cffRefPoint{p(0), p(1)}})
		}
	}
	return segs
}

// diffCFFRefPath returns the first difference of two normalized paths.
func diffCFFRefPath(want, got []cffRefSegment) string {
	if len(want) != len(got) {
		return fmt.Sprintf("%d segments, want %d", len(got), len(want))
	}
	for i := range want {
		if want[i].op != got[i].op || len(want[i].pts) != len(got[i].pts) {
			return fmt.Sprintf("segment %d: %c, want %c", i, got[i].op, want[i].op)
		}
		for j := range want[i].pts {
			w, g := want[i].pts[j], got[i].pts[j]
			// GlyphOutline stores float32.
			if math.Abs(w.x-g.x) > 0.01 || math.Abs(w.y-g.y) > 0.01 {
				return fmt.Sprintf("segment %d point %d: (%g %g), want (%g %g)", i, j, g.x, g.y, w.x, w.y)
			}
		}
	}
	return ""
}

// cffOutlineKnownBad lists the number of glyphs per font whose outline
// differs today. More differences fail the test, fewer are logged so the
// number can be lowered.
//
// Baseline 2026-11-27: all glyphs match.
var cffOutlineKnownBad = map[string]int{}

func TestCFFOutlinesAgainstFontTools(t *testing.T) {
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
		// name-keyed, local subrs
		"subset/data/fonts/SourceSansPro-Regular.otf",
		// CID-keyed (textshape#9): FDSelect format 3 with 8, 2 and 3 Font
		// DICTs, format 0 with 256, and 256 Font DICTs over 65535 glyphs
		"subset/data/fonts/SourceHanSans-Regular_subset.otf",
		"subset/data/fonts/gsub_alternate_substitution.otf",
		"api/fonts/SourceHanSans-Regular.41,4C2E.identity.otf",
		"shape/data/text-rendering-tests/fonts/FDArrayTest257.otf",
		"shape/data/text-rendering-tests/fonts/FDArrayTest65535.otf",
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
			out, err := exec.Command("python3", "-I", "-c", cffOutlineDumpScript, path).Output()
			if err != nil {
				t.Fatalf("fontTools: %v", err)
			}
			var glyphs, bad int
			sc := bufio.NewScanner(bytes.NewReader(out))
			sc.Buffer(nil, 1<<20)
			for sc.Scan() {
				gidStr, path, _ := strings.Cut(sc.Text(), "\t")
				gid, err := strconv.Atoi(gidStr)
				if err != nil {
					t.Fatal(err)
				}
				want, err := parseCFFRefPath(path)
				if err != nil {
					t.Fatalf("glyph %d: %v", gid, err)
				}
				outline, _ := face.GlyphOutline(GlyphID(gid))
				d := diffCFFRefPath(normalizeCFFRefPath(want), normalizeCFFRefPath(cffOutlineSegments(outline)))
				glyphs++
				if d != "" {
					if bad < 5 {
						t.Logf("glyph %d: %s", gid, d)
					}
					bad++
				}
			}
			if err := sc.Err(); err != nil {
				t.Fatal(err)
			}
			known := cffOutlineKnownBad[name]
			if bad > known {
				t.Errorf("REGRESSION: %d of %d glyphs differ (known: %d)", bad, glyphs, known)
			} else if bad < known {
				t.Logf("PROGRESS: %d of %d glyphs differ (known: %d), update cffOutlineKnownBad", bad, glyphs, known)
			}
		})
	}
}
