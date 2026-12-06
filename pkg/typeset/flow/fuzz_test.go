package flow

import (
	"testing"
	"time"

	"github.com/dihedron/galley/internal/nodearena"
	"github.com/dihedron/galley/pkg/typeset/bag"
)

// FuzzLayout: whatever the blocks and their rules, Layout ends, keeps every
// line of every block exactly once and in order, stays inside the area
// unless a part is marked Overflow, and numbers the pages in order.
func FuzzLayout(f *testing.F) {
	f.Add([]byte{10, 0x00, 0, 5, 0x01, 1, 8, 0x02, 1, 3, 0x03, 0})
	f.Add([]byte{0, 0x00, 0, 40, 0x10, 1, 40, 0x20, 1})
	f.Add([]byte{200, 0xff, 1, 1, 0x0f, 1})
	f.Fuzz(func(t *testing.T, data []byte) {
		// each run builds nodes from slabs of 8192; let the next run start with new ones
		defer nodearena.Release()
		var blocks []Block
		var want []int // lines per block
		rep := &Repeat{Header: figure(10 * pt)}
		for i := 0; i+2 < len(data) && len(blocks) < 30; i += 3 {
			n, flags := int(data[i])%41, data[i+1]
			b := Block{
				KeepTogether: flags&1 != 0, KeepWithNext: flags&2 != 0,
				SpaceBefore: bag.ScaledPoint(flags>>2&3) * pt,
				SpaceAfter:  bag.ScaledPoint(flags>>4&3) * pt,
				Orphans:     int(flags >> 6 & 1), Widows: int(flags >> 7 & 1),
			}
			if data[i+2]&1 != 0 {
				b.Repeat = rep
			}
			if n == 0 {
				b.Content = figure(bag.ScaledPoint(flags) * pt)
			} else {
				b.Content = lines(n)
			}
			want = append(want, n)
			blocks = append(blocks, b)
		}
		// Layout must end: a loop shows as a timeout with the input kept
		type result struct {
			ps  []Placement
			err error
		}
		done := make(chan result, 1)
		go func() {
			ps, err := Layout(blocks, area)
			done <- result{ps, err}
		}()
		var ps []Placement
		select {
		case r := <-done:
			if r.err != nil {
				t.Fatal(r.err)
			}
			ps = r.ps
		case <-time.After(5 * time.Second):
			t.Fatal("Layout does not end")
		}
		got := make([]int, len(blocks))
		last := 0
		for _, p := range ps {
			if p.Page < last {
				t.Fatalf("page %d after %d", p.Page, last)
			}
			last = p.Page
			if !p.Repeated {
				got[p.Block] += lineCount(p.Content)
			}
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
