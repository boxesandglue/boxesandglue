package frontend

import (
	"github.com/boxesandglue/boxesandglue/backend/document"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// splitLinksAtLineEnds gives every line of vl its own hyperlink pairs. The
// shipout draws a link from its start node to its stop node as one rectangle,
// so a link that runs over the end of a line would cover the gap between its
// start on one line and its end on the next, and miss its own text. A link
// that is still open at the end of a line is closed after the last ink of that
// line and opened again before the first ink of the next one, with copies of
// its start node. The spaces at the line edges and the linebreaker's edge
// glues stay outside the link. A stop whose start is not in vl, as in the
// rest of a paragraph that FormatParagraphTail breaks anew, gets a copy of
// its start as well.
func splitLinksAtLineEnds(vl *node.VList) {
	if vl == nil {
		return
	}
	var open []openLink // outer first
	for n := vl.List; n != nil; n = n.Next() {
		if line, ok := n.(*node.HList); ok && line.List != nil {
			open = splitLinksOnLine(line, open)
		}
	}
}

// openLink is a hyperlink that is open at a line end: its start node and the
// start node on the current line, a copy on the lines after the first, nil
// while the link has no ink on the line.
type openLink struct {
	orig, here *node.StartStop
	// prev is true until the link has its copy on the current line.
	prev bool
}

func isLinkStart(n node.Node) (*node.StartStop, bool) {
	s, ok := n.(*node.StartStop)
	return s, ok && s.StartNode == nil && s.Action == node.ActionHyperlink
}

func isLinkStop(n node.Node) (*node.StartStop, bool) {
	s, ok := n.(*node.StartStop)
	return s, ok && s.StartNode != nil && s.StartNode.Action == node.ActionHyperlink
}

func continuation(orig *node.StartStop) *node.StartStop {
	c := orig.Copy().(*node.StartStop)
	c.Attributes = setAttribute(c.Attributes, document.AttrLinkContinued, true)
	return c
}

// splitLinksOnLine puts the pairs of the links that pass line into it and
// returns the links that are open at its end.
func splitLinksOnLine(line *node.HList, open []openLink) []openLink {
	var nodes []node.Node
	for n := line.List; n != nil; n = n.Next() {
		nodes = append(nodes, n)
	}
	first, last := -1, -1
	for i, n := range nodes {
		if linkInk(n) {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		// No ink: the links go on to the next line, the markers stay.
		for _, n := range nodes {
			if s, ok := isLinkStart(n); ok {
				open = append(open, openLink{orig: s, here: s})
			} else if s, ok := isLinkStop(n); ok {
				open = removeOpen(open, s.StartNode)
			}
		}
		return open
	}

	open = append([]openLink(nil), open...)
	for k := range open {
		open[k].prev = true
	}
	// Stops on this line whose start is neither open nor on this line. One
	// before the first ink ends a link that has nothing on this line.
	started := map[*node.StartStop]bool{}
	for _, l := range open {
		started[l.orig] = true
	}
	var orphans []*node.StartStop
	drop := map[*node.StartStop]bool{}
	for i, n := range nodes {
		if s, ok := isLinkStart(n); ok {
			started[s] = true
		} else if s, ok := isLinkStop(n); ok && !started[s.StartNode] {
			if i < first {
				drop[s] = true
			} else {
				orphans = append(orphans, s)
				started[s.StartNode] = true
			}
		}
	}

	out := make([]node.Node, 0, len(nodes)+2*len(open)+len(orphans))
	closeAt := -1 // index in out right after the last ink
	for i, n := range nodes {
		if i == first {
			for k := range open {
				open[k].here = continuation(open[k].orig)
				open[k].prev = false
				out = append(out, open[k].here)
			}
			for _, s := range orphans {
				c := continuation(s.StartNode)
				open = append(open, openLink{orig: s.StartNode, here: c})
				out = append(out, c)
			}
		}
		if s, ok := isLinkStart(n); ok {
			if i > last {
				// After the last ink: the link starts on the next line.
				open = append(open, openLink{orig: s})
				continue
			}
			open = append(open, openLink{orig: s, here: s})
		} else if s, ok := isLinkStop(n); ok {
			if drop[s] {
				continue
			}
			k := indexOpen(open, s.StartNode)
			if k >= 0 && (open[k].here == nil || open[k].prev) {
				// Nothing of the link on this line: it starts after the
				// last ink or it ended with the line before.
				open = append(open[:k], open[k+1:]...)
				continue
			}
			if k >= 0 {
				s.StartNode = open[k].here
				open = append(open[:k], open[k+1:]...)
			}
		}
		out = append(out, n)
		if i == last {
			closeAt = len(out)
		}
	}

	// Close what is still open after the last ink, inner links first.
	var stops []node.Node
	for k := len(open) - 1; k >= 0; k-- {
		if open[k].here == nil {
			continue
		}
		stop := node.NewStartStop()
		stop.Action = node.ActionHyperlink
		stop.StartNode = open[k].here
		stops = append(stops, stop)
	}
	out = append(out[:closeAt], append(stops, out[closeAt:]...)...)

	line.List = nil
	var tail node.Node
	for _, n := range out {
		n.SetPrev(tail)
		n.SetNext(nil)
		if tail == nil {
			line.List = n
		} else {
			tail.SetNext(n)
		}
		tail = n
	}
	return open
}

// indexOpen returns the index in open of the link that start begins, as its
// original start or as the start on the current line, or -1.
func indexOpen(open []openLink, start *node.StartStop) int {
	for k := len(open) - 1; k >= 0; k-- {
		if open[k].orig == start || (open[k].here != nil && open[k].here == start) {
			return k
		}
	}
	return -1
}

func removeOpen(open []openLink, start *node.StartStop) []openLink {
	if k := indexOpen(open, start); k >= 0 {
		return append(open[:k], open[k+1:]...)
	}
	return open
}

// linkInk reports whether n belongs inside a link that runs over a line edge:
// everything but glue, penalties and the markers themselves.
func linkInk(n node.Node) bool {
	switch n.(type) {
	case *node.Glue, *node.Penalty, *node.StartStop, *node.Lang:
		return false
	}
	return true
}

func setAttribute(h node.H, key string, value any) node.H {
	if h == nil {
		h = node.H{}
	}
	h[key] = value
	return h
}
