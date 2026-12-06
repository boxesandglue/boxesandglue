package ot

import (
	"fmt"
	"strings"
	"testing"
)

// TestShapeTargetDirection shapes Latin text right to left, as a bidi
// override does. ensureNativeDirection flips the buffer to the native left to
// right, but the brackets are mirrored for the target direction and the
// buffer leaves Shape with it (hb-ot-shape.cc:1174, 1201, 658). The glyphs
// and clusters are those of hb-shape --direction=rtl.
func TestShapeTargetDirection(t *testing.T) {
	font := loadFont(t, "Roboto-Regular.ttf")
	shaper, err := NewShaper(font)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		dir  Direction
		want string
	}{
		{DirectionLTR, "12=0|69=1|70=2|13=3"},
		{DirectionRTL, "12=3|70=2|69=1|13=0"},
	} {
		buf := NewBuffer()
		buf.AddString("(ab)")
		buf.SetDirection(tc.dir)
		buf.GuessSegmentProperties()
		shaper.Shape(buf, nil)
		var parts []string
		for _, info := range buf.Info {
			parts = append(parts, fmt.Sprintf("%d=%d", info.GlyphID, info.Cluster))
		}
		if got := strings.Join(parts, "|"); got != tc.want {
			t.Errorf("direction %v: got %s, want %s", tc.dir, got, tc.want)
		}
		if buf.Direction != tc.dir {
			t.Errorf("direction %v: buffer leaves Shape with %v", tc.dir, buf.Direction)
		}
	}
}
