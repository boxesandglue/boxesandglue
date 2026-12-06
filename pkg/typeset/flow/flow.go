// Package flow breaks a sequence of formatted blocks into pages: the page
// builder. A block is a vertical list the caller has formatted (a paragraph,
// a table row, a figure) with rules for where it may break; Layout says which
// part of which block goes on which page, and Ship writes the pages.
//
// The name of the package is a placeholder (see .specs/galley-public-api.md).
package flow

import (
	"errors"
	"fmt"

	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/node"
)

// Area is the text area of a page.
type Area struct {
	Width, Height bag.ScaledPoint
}

// Block is one item of the flow. The builder takes the nodes of Content: do
// not use them again after Layout.
type Block struct {
	// Content is the formatted block. A paragraph is a chain of line boxes
	// (HList) with glue between them and can be split between lines; any
	// other content is one piece.
	Content *node.VList
	// SpaceBefore and SpaceAfter are the room around the block. Neither is
	// kept at the top or bottom edge of a page.
	SpaceBefore, SpaceAfter bag.ScaledPoint
	// KeepTogether: the block is never split.
	KeepTogether bool
	// KeepWithNext: the block is never alone at the bottom of a page.
	KeepWithNext bool
	// Orphans and Widows are the least number of lines of a split block that
	// stay at the bottom of a page and go to the top of the next. Zero means
	// 2, TeX's \clubpenalty and \widowpenalty habit.
	Orphans, Widows int
	// Repeat, when set, is the header to repeat at the top of each page that
	// the run of blocks with the same Repeat goes on to: the rows of a table
	// carry the table's header. The header itself is placed once by the
	// caller, as the first block, usually with KeepWithNext.
	Repeat *Repeat
	// BreakBefore starts the block on a new page, unless it is already at the
	// top of one (a page break of the document).
	BreakBefore bool
	// Tag is returned in the placements of the block, for a table of
	// contents or an index.
	Tag any
}

// Repeat is a header that goes again at the top of a page where a table, or
// any run of blocks that share it, continues. A copy is placed each time.
type Repeat struct {
	Header *node.VList
}

// Placement is a part of a block on a page.
type Placement struct {
	Block int             // index of the block
	Tag   any             // the block's tag
	Page  int             // page number, from 1
	Y     bag.ScaledPoint // distance of the top of the part from the top of the area
	// Content is the part: the block's own list if it was not split.
	Content *node.VList
	// Continued: the block began on an earlier page. Continues: it goes on
	// on a later one.
	Continued, Continues bool
	// Overflow: the part is taller than the area and is placed alone at the
	// top of a page.
	Overflow bool
	// Repeated: a copy of a Repeat header; Block is the block it precedes.
	Repeated bool
}

const defaultLines = 2

// piece is what is left to place of a block.
type piece struct {
	block     int
	content   *node.VList
	continued bool
}

// Layout breaks the blocks into pages.
func Layout(blocks []Block, area Area) ([]Placement, error) {
	if area.Height <= 0 {
		return nil, errors.New("flow: the area has no height")
	}
	for i, b := range blocks {
		if b.Content == nil {
			return nil, fmt.Errorf("flow: block %d has no content", i)
		}
	}
	var out []Placement
	page := 1
	used := bag.ScaledPoint(0) // height used on the page, including the spaces
	// placed counts the parts placed on the page, not the repeated header:
	// a page with only the header is still at its top
	placed := 0
	top := func() bool { return placed == 0 }

	// last is the Repeat of the block placed last; a new page carries it to
	// the next block as pending, which repeats the header if it is the same
	last, pending := (*Repeat)(nil), (*Repeat)(nil)
	nextPage := func() {
		page++
		used, placed = 0, 0
		pending = last
	}

	for i := 0; i < len(blocks); i++ {
		b := &blocks[i]
		p := piece{block: i, content: b.Content}
		if b.BreakBefore && !top() {
			nextPage()
		}
		for {
			if pending != nil {
				if h := pending.Header; top() && b.Repeat == pending && h != nil && extent(h)+minimalOf(b) <= area.Height {
					cp := h.Copy().(*node.VList)
					out = append(out, Placement{Block: i, Page: page, Y: 0, Content: cp, Repeated: true})
					used += extent(cp)
				}
				pending = nil
			}
			before := b.SpaceBefore
			if top() {
				before = 0
			}
			room := area.Height - used - before
			orphans, widows := b.limits()
			ls := splitLines(p.content)
			h := extent(p.content)

			// keep with next: the block and the start of what follows
			if b.KeepWithNext && !top() && i+1 < len(blocks) && h <= room {
				if h+b.SpaceAfter+minimalRun(blocks, i+1) > room {
					nextPage()
					continue
				}
			}

			if h <= room {
				out = append(out, place(p, page, used+before, false, false, b))
				used += before + h + b.SpaceAfter
				placed++
				last = b.Repeat
				break
			}

			// does not fit: split it, or move it
			canSplit := !b.KeepTogether && ls.n() >= orphans+widows
			if canSplit {
				k := ls.maxFit(room)
				if k > ls.n()-widows {
					k = ls.n() - widows
				}
				if k >= orphans {
					first, rest := ls.split(k)
					out = append(out, place(piece{block: i, content: first, continued: p.continued}, page, used+before, false, true, b))
					p = piece{block: i, content: rest, continued: true}
					last = b.Repeat
					nextPage()
					continue
				}
				if top() {
					// not even the orphans fit a whole page: split where it can
					if k = max(ls.maxFit(room), 1); k < ls.n() {
						first, rest := ls.split(k)
						out = append(out, place(piece{block: i, content: first, continued: p.continued}, page, 0, false, true, b))
						p = piece{block: i, content: rest, continued: true}
						last = b.Repeat
						nextPage()
						continue
					}
				}
			}
			if !top() {
				nextPage()
				continue
			}
			// alone at the top of a page and still too tall: place it, say so
			out = append(out, place(p, page, 0, true, false, b))
			used += h + b.SpaceAfter
			placed++
			last = b.Repeat
			break
		}
	}
	return out, nil
}

// limits returns the orphans and widows of the block, with the defaults.
func (b *Block) limits() (orphans, widows int) {
	orphans, widows = b.Orphans, b.Widows
	if orphans <= 0 {
		orphans = defaultLines
	}
	if widows <= 0 {
		widows = defaultLines
	}
	return
}

func place(p piece, page int, y bag.ScaledPoint, overflow, continues bool, b *Block) Placement {
	return Placement{
		Block: p.block, Tag: b.Tag, Page: page, Y: y, Content: p.content,
		Continued: p.continued, Continues: continues, Overflow: overflow,
	}
}

// extent is the height of a list on the page: height plus depth.
func extent(vl *node.VList) bag.ScaledPoint {
	return vl.Height + vl.Depth
}

// minimalRun is the height that must follow a block that keeps with the next
// one: the space before the next block and its first Orphans lines (all of it
// when it cannot be split), and, when that block keeps with its next too, the
// run goes on.
func minimalRun(blocks []Block, i int) bag.ScaledPoint {
	var total bag.ScaledPoint
	for ; i < len(blocks); i++ {
		b := &blocks[i]
		total += b.SpaceBefore + minimalOf(b)
		if !b.KeepWithNext {
			break
		}
		total += b.SpaceAfter
	}
	return total
}

// minimalOf is the least height of a block that a page must have room for:
// its first Orphans lines, or all of it when it cannot be split.
func minimalOf(b *Block) bag.ScaledPoint {
	orphans, widows := b.limits()
	ls := splitLines(b.Content)
	if b.KeepTogether || ls.n() < orphans+widows {
		return extent(b.Content)
	}
	return ls.prefix(orphans)
}

// lineSet is the line boxes of a paragraph-like list, or nothing for a list
// that is not made of line boxes and glue alone.
type lineSet struct {
	vl    *node.VList
	boxes []node.Node       // the HList nodes
	upto  []bag.ScaledPoint // height of the list from its start through box i
}

func splitLines(vl *node.VList) lineSet {
	l := lineSet{vl: vl}
	var sum bag.ScaledPoint
	for e := vl.List; e != nil; e = e.Next() {
		switch e.(type) {
		case *node.HList:
			_, h, d := e.Sizes(node.Vertical)
			sum += h + d
			l.boxes = append(l.boxes, e)
			l.upto = append(l.upto, sum)
		case *node.Glue:
			_, h, d := e.Sizes(node.Vertical)
			sum += h + d
		default:
			return lineSet{vl: vl} // something else in the list: one piece
		}
	}
	return l
}

func (l lineSet) n() int { return len(l.boxes) }

// prefix is the height of the first k lines.
func (l lineSet) prefix(k int) bag.ScaledPoint { return l.upto[k-1] }

// maxFit is the largest number of lines whose height is at most room.
func (l lineSet) maxFit(room bag.ScaledPoint) int {
	k := 0
	for k < len(l.upto) && l.upto[k] <= room {
		k++
	}
	return k
}

// split cuts the list after line k (1 <= k < n) and returns the two parts,
// the glue between them dropped.
func (l lineSet) split(k int) (first, rest *node.VList) {
	last, next := l.boxes[k-1], l.boxes[k]
	// everything between the two line boxes is glue: it is dropped
	last.SetNext(nil)
	next.SetPrev(nil)
	first, rest = node.Vpack(l.vl.List), node.Vpack(next)
	first.Attributes, rest.Attributes = l.vl.Attributes, l.vl.Attributes
	return first, rest
}
