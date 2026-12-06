package flow

import (
	"testing"

	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/node"
)

const pt = bag.ScaledPoint(65536)

// lines makes a paragraph-like vertical list of n line boxes, each 10pt high
// and 2pt deep, with 2pt of glue between them: a line takes 12pt, 14pt with
// its glue, as FormatParagraph builds them.
func lines(n int) *node.VList {
	var head node.Node
	for i := 0; i < n; i++ {
		hl := node.NewHList()
		hl.Height, hl.Depth, hl.Width = 10*pt, 2*pt, 100*pt
		hl.Attributes = node.H{"origin": "line"}
		head = node.InsertAfter(head, node.Tail(head), hl)
		if i < n-1 {
			g := node.NewGlue()
			g.Width = 2 * pt
			head = node.InsertAfter(head, node.Tail(head), g)
		}
	}
	return node.Vpack(head)
}

// figure is a block without line boxes: it cannot be split.
func figure(h bag.ScaledPoint) *node.VList {
	r := node.NewRule()
	r.Height, r.Width = h, 100*pt
	return node.Vpack(r)
}

func lineCount(vl *node.VList) int {
	n := 0
	for e := vl.List; e != nil; e = e.Next() {
		if _, ok := e.(*node.HList); ok {
			n++
		}
	}
	return n
}

// area of 100pt: 7 lines of a paragraph take 7*12 + 6*2 = 96pt.
var area = Area{Width: 100 * pt, Height: 100 * pt}

func pagesOf(ps []Placement) []int {
	var out []int
	for _, p := range ps {
		out = append(out, p.Page)
	}
	return out
}

func TestEverythingFitsOnOnePage(t *testing.T) {
	ps, err := Layout([]Block{
		{Content: lines(2), SpaceAfter: 6 * pt, Tag: "a"},
		{Content: lines(2), SpaceBefore: 3 * pt, SpaceAfter: 6 * pt, Tag: "b"},
	}, area)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[0].Page != 1 || ps[1].Page != 1 {
		t.Fatalf("placements = %v", pagesOf(ps))
	}
	if ps[0].Y != 0 {
		t.Errorf("first block at %v, want the top (0)", ps[0].Y)
	}
	// first block 14+... = 2 lines: 12 + 2 + 12 = 26pt, then 6pt after, 3pt before
	if want := 35 * pt; ps[1].Y != want {
		t.Errorf("second block at %v, want %v (26 + 6 + 3 pt)", ps[1].Y, want)
	}
	if ps[0].Tag != "a" || ps[1].Tag != "b" || ps[1].Block != 1 {
		t.Errorf("tags or indexes lost: %+v %+v", ps[0], ps[1])
	}
	if ps[0].Continued || ps[0].Continues {
		t.Error("an unsplit block is marked as continued")
	}
}

func TestParagraphSplitsBetweenLines(t *testing.T) {
	// 10 lines: 7 fit on a page (96pt), 3 go to the next
	ps, err := Layout([]Block{{Content: lines(10)}}, area)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 {
		t.Fatalf("%d placements, want 2", len(ps))
	}
	if a, b := lineCount(ps[0].Content), lineCount(ps[1].Content); a != 7 || b != 3 {
		t.Errorf("lines %d + %d, want 7 + 3", a, b)
	}
	if !ps[0].Continues || ps[0].Continued || !ps[1].Continued || ps[1].Continues {
		t.Errorf("continuation flags: %+v %+v", ps[0], ps[1])
	}
	if ps[1].Page != 2 || ps[1].Y != 0 {
		t.Errorf("second part at page %d, y %v", ps[1].Page, ps[1].Y)
	}
	if h := ps[0].Content.Height + ps[0].Content.Depth; h != 96*pt {
		t.Errorf("first part is %v high, want 96pt", h)
	}
}

func TestOrphansMoveTheBlockWhole(t *testing.T) {
	// a first block leaves room for one line only (100 - 84 = 16: one line of 12, not two)
	ps, err := Layout([]Block{
		{Content: lines(6), SpaceAfter: 0}, // 6*12 + 5*2 = 82pt
		{Content: lines(5)},
	}, area)
	if err != nil {
		t.Fatal(err)
	}
	// 18pt left: one line fits (12), two would need 26; orphans = 2, so the second block moves whole
	if len(ps) != 2 || ps[1].Page != 2 || lineCount(ps[1].Content) != 5 {
		t.Fatalf("placements %v, lines in the second %d", pagesOf(ps), lineCount(ps[len(ps)-1].Content))
	}
}

func TestWidowsPullAnotherLineOver(t *testing.T) {
	// 8 lines: 7 would fit, leaving 1 for the next page; widows = 2 takes one more over
	ps, err := Layout([]Block{{Content: lines(8)}}, area)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := lineCount(ps[0].Content), lineCount(ps[1].Content); a != 6 || b != 2 {
		t.Errorf("lines %d + %d, want 6 + 2", a, b)
	}
}

func TestOwnOrphansAndWidows(t *testing.T) {
	ps, err := Layout([]Block{{Content: lines(8), Orphans: 1, Widows: 1}}, area)
	if err != nil {
		t.Fatal(err)
	}
	if a, b := lineCount(ps[0].Content), lineCount(ps[1].Content); a != 7 || b != 1 {
		t.Errorf("lines %d + %d, want 7 + 1", a, b)
	}
}

func TestKeepTogetherMovesTheBlock(t *testing.T) {
	ps, err := Layout([]Block{
		{Content: lines(4)},                     // 54pt
		{Content: lines(5), KeepTogether: true}, // 68pt: does not fit in the 46 left
	}, area)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 2 || ps[1].Page != 2 || ps[1].Y != 0 || lineCount(ps[1].Content) != 5 {
		t.Errorf("placements %v", pagesOf(ps))
	}
}

func TestKeepWithNextMovesTheHeading(t *testing.T) {
	// the heading fits at the bottom, the next paragraph does not even give
	// two lines on that page: the heading goes with it
	ps, err := Layout([]Block{
		{Content: lines(6)}, // 82pt
		{Content: figure(10 * pt), KeepWithNext: true, Tag: "heading"},
		{Content: lines(5)},
	}, area)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Tag == "heading" && p.Page != 2 {
			t.Errorf("the heading stayed on page %d, alone at the bottom", p.Page)
		}
	}
}

func TestKeepWithNextStaysWhenTheNextFitsEnough(t *testing.T) {
	ps, err := Layout([]Block{
		{Content: figure(10 * pt), KeepWithNext: true, Tag: "heading"},
		{Content: lines(12)},
	}, area)
	if err != nil {
		t.Fatal(err)
	}
	if ps[0].Page != 1 || ps[1].Page != 1 {
		t.Errorf("heading on page %d, text starts on %d; both belong on 1", ps[0].Page, ps[1].Page)
	}
}

func TestSpacesAtThePageEdgesAreDropped(t *testing.T) {
	ps, err := Layout([]Block{
		{Content: lines(7), SpaceAfter: 20 * pt},  // fills the page; the 20pt after is dropped
		{Content: lines(2), SpaceBefore: 20 * pt}, // top of page 2: no space before
	}, area)
	if err != nil {
		t.Fatal(err)
	}
	if ps[1].Page != 2 || ps[1].Y != 0 {
		t.Errorf("second block at page %d, y %v; want page 2, y 0", ps[1].Page, ps[1].Y)
	}
}

func TestBlockTallerThanAPageIsPlacedAndMarked(t *testing.T) {
	ps, err := Layout([]Block{
		{Content: lines(1)},
		{Content: figure(300 * pt), Tag: "big"},
		{Content: lines(1)},
	}, area)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 3 || !ps[1].Overflow || ps[1].Page != 2 || ps[1].Y != 0 {
		t.Fatalf("placements: %+v", ps)
	}
	if ps[2].Page != 3 {
		t.Errorf("the block after the overflow is on page %d, want 3", ps[2].Page)
	}
}

func TestLayoutIsDeterministic(t *testing.T) {
	mk := func() []Block {
		return []Block{{Content: lines(20)}, {Content: lines(9), KeepTogether: true}, {Content: figure(30 * pt)}}
	}
	a, _ := Layout(mk(), area)
	b, _ := Layout(mk(), area)
	if len(a) != len(b) {
		t.Fatalf("%d and %d placements", len(a), len(b))
	}
	for i := range a {
		if a[i].Page != b[i].Page || a[i].Y != b[i].Y || lineCount(a[i].Content) != lineCount(b[i].Content) {
			t.Errorf("placement %d differs", i)
		}
	}
}

func TestEmptyAndBadInput(t *testing.T) {
	if ps, err := Layout(nil, area); err != nil || len(ps) != 0 {
		t.Errorf("no blocks: %v, %v", ps, err)
	}
	if _, err := Layout([]Block{{Content: lines(1)}}, Area{}); err == nil {
		t.Error("an area of no height: no error")
	}
	if _, err := Layout([]Block{{}}, area); err == nil {
		t.Error("a block without content: no error")
	}
}

// table makes the blocks of a table: a header row, then n body rows of 30pt,
// the body rows carrying the header to repeat.
func table(n int) ([]Block, *Repeat) {
	rep := &Repeat{Header: figure(10 * pt)}
	blocks := []Block{{Content: figure(10 * pt), KeepWithNext: true, Tag: "header"}}
	for i := 0; i < n; i++ {
		blocks = append(blocks, Block{Content: figure(30 * pt), Repeat: rep, Tag: i})
	}
	return blocks, rep
}

func TestHeaderRepeatsWhenTheTableContinues(t *testing.T) {
	blocks, _ := table(5) // header 10 + 3 rows = 100 on page 1; page 2: header + 2 rows
	ps, err := Layout(blocks, area)
	if err != nil {
		t.Fatal(err)
	}
	var page2 []Placement
	for _, p := range ps {
		if p.Page == 2 {
			page2 = append(page2, p)
		}
	}
	if len(page2) != 3 {
		t.Fatalf("page 2 has %d placements, want the repeated header and 2 rows", len(page2))
	}
	if !page2[0].Repeated || page2[0].Y != 0 || page2[0].Content.Height != 10*pt {
		t.Errorf("first on page 2: %+v", page2[0])
	}
	if page2[1].Y != 10*pt || page2[2].Y != 40*pt {
		t.Errorf("rows at %v and %v, want 10pt and 40pt", page2[1].Y, page2[2].Y)
	}
	for _, p := range ps {
		if p.Page == 1 && p.Repeated {
			t.Error("a repeated header on the first page")
		}
	}
}

func TestEachRepeatedHeaderIsACopy(t *testing.T) {
	blocks, rep := table(8) // three pages
	ps, err := Layout(blocks, area)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[*node.VList]bool{rep.Header: true}
	for _, p := range ps {
		if p.Repeated {
			if seen[p.Content] {
				t.Errorf("page %d shares its header list with another", p.Page)
			}
			seen[p.Content] = true
		}
	}
	if len(seen) != 3 { // the original and two copies
		t.Errorf("%d distinct header lists, want 3", len(seen))
	}
}

func TestNoHeaderForWhatFollowsTheTable(t *testing.T) {
	blocks, _ := table(3) // 10 + 90 = 100: the table fills page 1
	blocks = append(blocks, Block{Content: lines(2)})
	ps, err := Layout(blocks, area)
	if err != nil {
		t.Fatal(err)
	}
	last := ps[len(ps)-1]
	if last.Page != 2 || last.Y != 0 || last.Repeated {
		t.Errorf("the paragraph after the table: %+v", last)
	}
	for _, p := range ps {
		if p.Repeated {
			t.Error("a header was repeated for the paragraph")
		}
	}
}

func TestAnotherTableDoesNotTakeTheHeader(t *testing.T) {
	a, _ := table(3)
	b, _ := table(1)
	ps, err := Layout(append(a, b...), area)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if p.Repeated {
			t.Errorf("repeated header on page %d: the second table starts with its own", p.Page)
		}
	}
}

func TestHeaderTooTallToRepeatIsLeftOut(t *testing.T) {
	rep := &Repeat{Header: figure(90 * pt)}
	blocks := []Block{
		{Content: figure(30 * pt), Repeat: rep},
		{Content: figure(30 * pt), Repeat: rep},
		{Content: figure(30 * pt), Repeat: rep},
		{Content: figure(30 * pt), Repeat: rep},
	}
	ps, err := Layout(blocks, area) // 3 rows per page; 90 + 30 > 100 for a repeat
	if err != nil {
		t.Fatal(err) // and it must end
	}
	for _, p := range ps {
		if p.Repeated {
			t.Error("a header that leaves no room for a row was repeated")
		}
	}
	if ps[len(ps)-1].Page != 2 {
		t.Errorf("last page %d, want 2", ps[len(ps)-1].Page)
	}
}

// A repeated header must not make the top of the page look used: a row that
// keeps with the next one, and a pair taller than the page, would then move
// to the next page forever, header and all.
func TestKeepWithNextAfterARepeatedHeaderEnds(t *testing.T) {
	rep := &Repeat{Header: figure(10 * pt)}
	var blocks []Block
	for i := 0; i < 4; i++ {
		blocks = append(blocks, Block{Content: figure(55 * pt), Repeat: rep, KeepWithNext: true})
	}
	ps, err := Layout(blocks, area)
	if err != nil {
		t.Fatal(err)
	}
	if got := ps[len(ps)-1].Page; got > 4 {
		t.Errorf("%d pages for 4 rows", got)
	}
}

func TestBreakBeforeStartsANewPage(t *testing.T) {
	ps, err := Layout([]Block{
		{Content: lines(2)},
		{Content: lines(2), BreakBefore: true},
		{Content: lines(2)},
	}, area)
	if err != nil {
		t.Fatal(err)
	}
	if got := pagesOf(ps); len(got) != 3 || ps[1].Page != 2 || ps[2].Page != 2 || ps[1].Y != 0 {
		t.Errorf("pages %v, y of the second %v", got, ps[1].Y)
	}
	// at the top of a page already, or first of all: no empty page
	ps, err = Layout([]Block{{Content: lines(2), BreakBefore: true}, {Content: lines(1), BreakBefore: true}}, area)
	if err != nil || ps[0].Page != 1 || ps[1].Page != 2 {
		t.Errorf("first block: %v %v", pagesOf(ps), err)
	}
}
