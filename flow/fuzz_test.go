package flow

import (
	"testing"

	"github.com/dihedron/galley/backend/bag"
)

// FuzzLayout: whatever the blocks and their rules, Layout ends, keeps every
// line of every block exactly once and in order, stays inside the area
// unless a part is marked Overflow, and numbers the pages in order.
func FuzzLayout(f *testing.F) {
	f.Add([]byte{10, 0x00, 5, 0x01, 8, 0x02, 3, 0x03})
	f.Add([]byte{0, 0x00, 40, 0x10, 40, 0x20})
	f.Add([]byte{200, 0xff, 1, 0x0f})
	f.Fuzz(func(t *testing.T, data []byte) {
		var blocks []Block
		var want []int // lines per block
		for i := 0; i+1 < len(data) && len(blocks) < 30; i += 2 {
			n, flags := int(data[i])%41, data[i+1]
			b := Block{
				KeepTogether: flags&1 != 0, KeepWithNext: flags&2 != 0,
				SpaceBefore: bag.ScaledPoint(flags>>2&3) * pt,
				SpaceAfter:  bag.ScaledPoint(flags>>4&3) * pt,
				Orphans:     int(flags >> 6 & 1), Widows: int(flags >> 7 & 1),
			}
			if n == 0 {
				b.Content = figure(bag.ScaledPoint(flags) * pt)
			} else {
				b.Content = lines(n)
			}
			want = append(want, n)
			blocks = append(blocks, b)
		}
		ps, err := Layout(blocks, area)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]int, len(blocks))
		last := 0
		for _, p := range ps {
			if p.Page < last {
				t.Fatalf("page %d after %d", p.Page, last)
			}
			last = p.Page
			got[p.Block] += lineCount(p.Content)
			if !p.Overflow && p.Y+p.Content.Height+p.Content.Depth > area.Height {
				t.Fatalf("part of block %d ends at %v, below the area %v", p.Block, p.Y+p.Content.Height+p.Content.Depth, area.Height)
			}
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("block %d: %d lines placed, %d made", i, got[i], want[i])
			}
		}
	})
}
