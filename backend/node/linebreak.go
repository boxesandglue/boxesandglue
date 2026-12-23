package node

import (
	"fmt"
	"math"
	"strings"
	"sync/atomic"
	"unicode"

	"github.com/boxesandglue/boxesandglue/backend/bag"
)

var (
	positiveInf      = math.Inf(1.0)
	breakpointNextID atomic.Int64
)

// isForcedBreak reports whether n is a node that must end the current line.
// Penalty(-10000) is the classic forced-break signal; HardBreak is a typed
// forced break emitted by string atom processing for "\n".
func isForcedBreak(n Node) bool {
	switch t := n.(type) {
	case *Penalty:
		return t.Penalty <= -10000
	case *HardBreak:
		return true
	}
	return false
}

// The data structure here used to store the breakpoints is a two way linked
// list where the "next" pointer builds the chain of active nodes (all nodes to
// be considered when looking if the active can reach the current position) and
// the "from" pointer points to the line break of the previous line. The "from"
// pointer is set when creating a new breakpoint node and adding it to the list
// of active nodes.

// Breakpoint is a feasible break point.
type Breakpoint struct {
	Position Node
	Pre      Node
	from     *Breakpoint
	next     *Breakpoint
	id       int
	Line     int
	Fitness  int
	Width    bag.ScaledPoint
	lineSums
	calculatedExpand bag.ScaledPoint
	R                float64
	Demerits         int
	// Emergency is set on a line that no feasible break could end, which
	// the line breaker sets anyway. Its R is past Tolerance, or below -1
	// for an overfull line.
	Emergency bool
}

// lineSums are the running sums of the first pass: the natural width, the
// finite stretch and shrink, the font expansion and the infinite stretch
// orders.
type lineSums struct {
	sumW, sumY, sumZ                      bag.ScaledPoint
	sumExpand                             bag.ScaledPoint
	stretchFil, stretchFill, stretchFilll bag.ScaledPoint
}

func (bp *Breakpoint) String() string {
	ret := []string{}
	prefix := "cur"
	for e := bp; e != nil; e = e.from {
		ret = append(ret, fmt.Sprintf("%-7s %3d(id) %d(l) %10d(d) %d(f) (%s)", prefix, e.id, e.Line, e.Demerits, e.Fitness, showRecentNodes(e.Position, 10)))
		prefix = "  └───>"
	}
	return strings.Join(ret, "\n")
}

type linebreaker struct {
	activeNodesA   *Breakpoint
	inactiveNodesP *Breakpoint
	preva          *Breakpoint
	settings       *LinebreakSettings
	lineSums
	ts   *TabStops
	tabs []tabMark
	// firstTab is the index of the first tab on a line that starts at a
	// break at the node. Kept here rather than in Breakpoint, which is
	// allocated for every feasible break of every paragraph.
	firstTab map[Node]int
	org      lineOrigin
	runs     map[*Glue]*tabRun
	// keep is set inside a run that has no legal breakpoints.
	keep bool
	// cands are the legal breakpoints, under a Breaker.
	cands []candidate
	// measured is the last line computeAdjustmentRatio measured.
	measured lineMeasure
	// emergencyStretch is the EmergencyStretch of this pass: 0 in the pass
	// with Tolerance, the setting's in the last one.
	emergencyStretch bag.ScaledPoint
	// emergency is set once the pass sets an emergency line.
	emergency bool
	// edgeStretch and edgeShrink are the finite stretch and shrink of the
	// settings' LineStartGlue and LineEndGlue, which every line gets.
	edgeStretch, edgeShrink bag.ScaledPoint
	// easyLine is the first row from which every row has the same measure.
	// Breakpoints from there on are one class, whatever their line number,
	// as TeX's easy_line makes them (TeX: The Program §848).
	easyLine int
}

func newLinebreaker(settings *LinebreakSettings) *linebreaker {
	lb := &linebreaker{
		settings: settings,
		easyLine: max(
			indentRowSpan(settings.IndentRows, settings.IndentSteps),
			indentRowSpan(settings.IndentRightRows, settings.IndentRightSteps),
		),
	}
	lb.edgeStretch, lb.edgeShrink = settings.edgeStretchShrink()
	return lb
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// lineClass is the class of a breakpoint on line l: its line below
// easyLine, and easyLine for every line from there on.
func (lb *linebreaker) lineClass(l int) int {
	return min(l, lb.easyLine)
}

// computeAdjustmentRatio computes the Knuth-Plass adjustment ratio r for a
// candidate line from active node a to break trigger n. It additionally
// returns overfullNoShrink, which signals the "L > l_j AND Z = 0" case from
// Knuth-Plass 1981 §4 — a definitively overfull line with no shrink budget
// available. The paper writes r := ∞ here, but the active-deactivation
// criterion for this case is *not* simply r < -1; it has to be tested as a
// separate condition on the (L > l_j, Z = 0) state, which this flag carries.
func (lb *linebreaker) computeAdjustmentRatio(n Node, a *Breakpoint) (r float64, sumExpand bag.ScaledPoint, overfullNoShrink bool) {
	// compute the adjustment ratio r from a to n
	curW := lb.sumW
	switch t := n.(type) {
	case *Penalty:
		curW += t.Width
	case *Disc:
		// A Disc followed by glue breaks at a word boundary, the second
		// pass sets no hyphen there, so the hyphen is not measured either.
		if _, isGlue := t.Next().(*Glue); !isGlue {
			curW += t.PreWidth(lb.settings.HangingPunctuationEnd)
		}
	case *Glue:
		if lb.settings.HangingPunctuationEnd {
			if p := t.Prev(); p.Type() == TypeGlyph {
				if g := p.(*Glyph); len(g.Components) == 1 && unicode.IsPunct(rune(g.Components[0])) {
					curW -= g.Width
				}
			}
		}
	}
	// Past a tab stop the line is measured from the tab instead of from a.
	var x bag.ScaledPoint
	from := &a.lineSums
	aligned := false
	if len(lb.tabs) > 0 {
		if o := lb.origin(a, curW); o != nil {
			x, from, aligned = o.x, &o.lineSums, o.aligned
		}
	}
	thisLineWidth := x + curW - from.sumW
	// subtract the per-row insets: the measure a line has to fit into is the
	// hsize less whatever is taken off either end for this row.
	maxwd := lb.settings.HSize - lb.getIndent(a.Line) - lb.getIndentRight(a.Line)
	sumExpand = lb.sumExpand - from.sumExpand
	lb.measured = lineMeasure{width: thisLineWidth, maxwd: maxwd, from: from}
	if thisLineWidth < maxwd {
		// needs to stretch. In the last pass EmergencyStretch (TeX
		// \emergencystretch) is added to the per-line stretch capacity, a
		// budget so a feasible underfull break can be found when the only
		// glue on the line is the candidate breakpoint itself (whose own
		// stretch is discarded at the break).
		//
		// LineStartGlue / LineEndGlue (TeX \leftskip / \rightskip) are
		// inserted per line in the post-linebreak pass (see Linebreak),
		// so their stretch is not part of lb.sumY / lb.stretchFil etc.
		// If they carry fil-order stretch (the typical setup for
		// HAlignLeft / Right / Center), every underfull line is
		// effectively perfect: the fil-stretch absorbs whatever slack
		// remains. Treat that case as r=0 here so feasible breaks at
		// inter-word glue aren't rejected with r=+inf just because the
		// line itself has no normal stretch reservoir.
		hasFilStretch := aligned || (lb.stretchFil-from.stretchFil) > 0 || (lb.stretchFill-from.stretchFill) > 0 || (lb.stretchFilll-from.stretchFilll) > 0
		// A line that ends in a HardBreak is set with fill stretch at its
		// end, also in a justified paragraph (see the forced-break
		// suppression of justification in Linebreak), so it is measured
		// that way here: it fits like the last line of a paragraph, and
		// the text before a HardBreak breaks as it would as a paragraph
		// of its own.
		if _, ok := n.(*HardBreak); ok {
			hasFilStretch = true
		}
		if !hasFilStretch {
			if g := lb.settings.LineEndGlue; g != nil && g.StretchOrder >= StretchFil && g.Stretch > 0 {
				hasFilStretch = true
			}
			if g := lb.settings.LineStartGlue; g != nil && g.StretchOrder >= StretchFil && g.Stretch > 0 {
				hasFilStretch = true
			}
		}
		if hasFilStretch {
			r = 0
		} else {
			// Finite stretch in the edge glues (ragged2e's
			// \RaggedRightRightskip 0pt plus 2em) counts as the
			// line's own: a short line becomes loose, so a hyphen
			// that fills it can pay off. feasible and
			// calculateDemerits treat such a line apart.
			y := lb.sumY - from.sumY + sumExpand + lb.emergencyStretch + lb.edgeStretch
			if y > 0 {
				r = float64(maxwd-thisLineWidth) / float64(y)
			} else {
				r = positiveInf
			}
		}
	} else if maxwd < thisLineWidth {
		// needs to shrink
		z := lb.sumZ - from.sumZ + sumExpand + lb.edgeShrink
		if z > 0 {
			r = float64(maxwd-thisLineWidth) / float64(z)
		} else {
			// Definitively overfull, no shrink available. Knuth-Plass 1981 §4
			// writes r := ∞ here as a generic infeasibility sentinel; the
			// active-deactivation condition for this case is handled
			// separately at the call site (see mainLoop). r is positiveInf
			// here for symmetry with the underfull-no-stretch case.
			r = positiveInf
			overfullNoShrink = true
		}
	}
	return r, sumExpand, overfullNoShrink
}

// computeSum computes the sum of all glues from n
func (lb *linebreaker) computeSum(n Node) (bag.ScaledPoint, bag.ScaledPoint, bag.ScaledPoint, bag.ScaledPoint) {
	// compute tw=(sum w)after(b), ty=(sum y)after(b), and tz=(sum z)after(b)
	w, y, z := lb.sumW, lb.sumY, lb.sumZ
	e := lb.sumExpand
	stretchFil, stretchFill, stretchFilll := lb.stretchFil, lb.stretchFill, lb.stretchFilll
	// The glue after a Disc is discarded with the break like the glue after
	// any other break, the second pass drops it from the next line. n stays
	// the break itself, so a tab right after the Disc is kept below.
	start := n
	if d, isDisc := n.(*Disc); isDisc {
		start = n.Next()
		if d.ReplaceCount > 0 {
			// The nodes the Disc replaces are still ahead in the sums, the
			// next line drops them and starts with Post instead.
			for range d.ReplaceCount {
				if start == nil {
					break
				}
				w += lb.nodeWidth(start)
				e += lb.nodeExpand(start)
				start = start.Next()
			}
			for p := d.Post; p != nil; p = p.Next() {
				w -= lb.nodeWidth(p)
				e -= lb.nodeExpand(p)
			}
			// What follows Post is not discarded, as in TeX (TeX: The
			// Program §840).
			if d.Post != nil {
				start = nil
			}
		}
	}
	for e := start; e != nil && lb.discardedWith(e, n); e = e.Next() {
		if t, ok := e.(*Glue); ok {
			w += t.Width
			z += t.Shrink
			switch t.StretchOrder {
			case StretchFil:
				stretchFil += t.Stretch
			case StretchFill:
				stretchFill += t.Stretch
			case StretchFilll:
				stretchFilll += t.Stretch
			default:
				y += t.Stretch
			}
		}
	}
	return w, e, y, z
}

// insertListAfter links the list l in after cur.
func insertListAfter(cur, l Node) {
	tail := Tail(l)
	if next := cur.Next(); next != nil {
		tail.SetNext(next)
		next.SetPrev(tail)
	}
	cur.SetNext(l)
	l.SetPrev(cur)
}

// nodeWidth is the width the first pass adds for n.
func (lb *linebreaker) nodeWidth(n Node) bag.ScaledPoint {
	switch t := n.(type) {
	case *Glue:
		return t.Width
	case *Penalty, *Disc, *StartStop, *Lang:
		return 0
	}
	wd, _, _ := n.Sizes(Horizontal)
	return wd
}

// nodeExpand is the font expansion the first pass adds for n.
func (lb *linebreaker) nodeExpand(n Node) bag.ScaledPoint {
	if g, ok := n.(*Glyph); ok && lb.settings.FontExpansion != 0 {
		return bag.MultiplyFloat(g.Width, lb.settings.FontExpansion)
	}
	return 0
}

// discardedWith reports whether e, the break n itself or a node after it, is
// discarded with a break at n: glue and penalties up to the first node that
// stays, which is anything else, a tab or a forced break. A tab after a break
// stays on the line and positions what follows. After a forced break nothing
// is discarded: white space there is kept on purpose, such as the indent of a
// line in preformatted text. computeSum leaves these nodes out of the width
// after the break, and the second pass out of the next line.
func (lb *linebreaker) discardedWith(e, n Node) bool {
	if e != n && isForcedBreak(n) {
		return false
	}
	switch t := e.(type) {
	case *Glue:
		return e == n || !lb.isTab(t)
	case *Penalty:
		return e == n || t.Penalty > -10000
	case *HardBreak:
		return e == n
	}
	return false
}

func (lb *linebreaker) removeActiveNode(active *Breakpoint) {
	if lb.preva == nil {
		lb.activeNodesA = active.next
	} else {
		lb.preva.next = active.next
	}
	active.next = lb.inactiveNodesP
	lb.inactiveNodesP = active
}

// feasible reports whether a line with adjustment ratio r may be taken. TeX
// takes a line whose badness is at most \tolerance, and badness grows with
// |r| either way, so the line may stretch by at most Tolerance and shrink by
// at most Tolerance, never past its shrinkability (TeX: The Program §851).
//
// A line whose edge glue has finite stretch (ragged2e) is never infeasible
// for being short: a short line before a word that does not fit on it would
// otherwise leave no feasible break but an overfull one. Its badness keeps
// growing past Tolerance instead (raggedBadness).
func (lb *linebreaker) feasible(r float64) bool {
	if r > lb.settings.Tolerance && lb.edgeStretch > 0 {
		return true
	}
	return -min(1, lb.settings.Tolerance) <= r && r <= lb.settings.Tolerance
}

// maxRaggedBadness bounds raggedBadness, so that the squared demerits of
// a paragraph of many lines stay far from overflowing.
const maxRaggedBadness = 1000000

// raggedBadness is the badness of a stretched line whose edge glue has
// finite stretch. Unlike ratioBadness it does not stop at 10000 (r of about
// 4.6): a hole of 20em has to cost more than one of 10em, or the line
// breaker sees no difference between them and may put the larger one
// anywhere in the paragraph.
func raggedBadness(r float64) int {
	return int(min(math.Round(100*math.Pow(r, 3)), maxRaggedBadness))
}

func calculateFitnessClass(r float64) int {
	var c int
	switch {
	case r < -0.5:
		c = 0
	case r <= 0.5:
		c = 1
	case r <= 1.0:
		c = 2
	default:
		c = 3
	}
	return c
}

// breakPenalty is the cost of a break at n as Knuth-Plass counts it: 0 at a
// glue, the penalty's, a discretionary's plus the Hyphenpenalty, and -10000 at
// a HardBreak. flagged is set at a discretionary. As in TeX, 10000 or more is
// no break and -10000 or less a forced one, at a discretionary as well (TeX:
// The Program §831).
func (lb *linebreaker) breakPenalty(n Node) (pi int, flagged bool) {
	switch t := n.(type) {
	case *Penalty:
		return t.Penalty, false
	case *HardBreak:
		return -10000, false
	case *Disc:
		return lb.settings.Hyphenpenalty + t.Penalty, true
	}
	return 0, false
}

func (lb *linebreaker) calculateDemerits(active *Breakpoint, r float64, n Node) (fitnessClass int, demerits int) {
	// compute demerits d and fitness class c as TeX does (TeX: The
	// Program §859): the line penalty plus the badness, squared, and the
	// square of the break's penalty.
	curpenalty, curflagged := lb.breakPenalty(n)
	if lb.edgeStretch > 0 && r > 0 {
		d := lb.settings.LinePenalty + raggedBadness(r)
		demerits = d * d
	} else if d := lb.settings.LinePenalty + ratioBadness(r); abs(d) >= 10000 {
		demerits = 100000000
	} else {
		demerits = d * d
	}
	switch {
	case curpenalty > 0:
		demerits += curpenalty * curpenalty
	case curpenalty > -10000 && curpenalty < 0:
		demerits -= curpenalty * curpenalty
	}

	// A line after one that ends at a discretionary: TeX counts the
	// paragraph's end as a hyphenated break, so a hyphen on the second to
	// last line costs FinalHyphenDemerits instead.
	if _, ok := active.Position.(*Disc); ok {
		switch {
		case n.Next() == nil:
			demerits += lb.settings.FinalHyphenDemerits
		case curflagged:
			demerits += lb.settings.DoublehyphenDemerits
		}
	}

	// calculate fitness class
	fitnessClass = calculateFitnessClass(r)
	// if fitnessClass and active.Fitness differs by more then 1, add DemeritsFitness
	if fitnessClass > active.Fitness {
		if fitnessClass-active.Fitness > 1 {
			demerits += lb.settings.DemeritsFitness
		}
	} else {
		if active.Fitness-fitnessClass > 1 {
			demerits += lb.settings.DemeritsFitness
		}
	}

	// Detect *signed* integer overflow when accumulating with the active
	// path's demerits. A naively-negative result is not necessarily an
	// overflow: Knuth-Plass §4 lets demerits go negative legitimately when
	// a flagged break carries a negative penalty (a bonus, e.g. an
	// explicit hyphenpenalty < 0 to favour hyphenation). The classic
	// signed-overflow rule for a + b: overflow happened iff both addends
	// have the same sign and the result has the opposite sign. Any other
	// sign combination is a real arithmetic result and must pass through
	// unchanged.
	prev := demerits
	demerits += active.Demerits
	if prev > 0 && active.Demerits > 0 && demerits < 0 {
		demerits = math.MaxInt
	} else if prev < 0 && active.Demerits < 0 && demerits > 0 {
		demerits = math.MinInt
	}
	return
}

func (lb *linebreaker) getIndent(row int) bag.ScaledPoint {
	return lb.settings.IndentForRow(row)
}

// getIndentRight is getIndent for the right-hand inset.
func (lb *linebreaker) getIndentRight(row int) bag.ScaledPoint {
	return lb.settings.IndentRightForRow(row)
}

// IndentForRow returns the left inset of the given row (counted from 0)
// under these settings, see Indent, IndentRows and IndentSteps.
func (ls *LinebreakSettings) IndentForRow(row int) bag.ScaledPoint {
	if len(ls.IndentSteps) > 0 {
		return stepsForRow(ls.IndentSteps, row)
	}
	return indentForRow(ls.Indent, ls.IndentRows, row)
}

// IndentRightForRow returns the right inset of the given row (counted from
// 0) under these settings, see IndentRight, IndentRightRows and
// IndentRightSteps.
func (ls *LinebreakSettings) IndentRightForRow(row int) bag.ScaledPoint {
	if len(ls.IndentRightSteps) > 0 {
		return stepsForRow(ls.IndentRightSteps, row)
	}
	return indentForRow(ls.IndentRight, ls.IndentRightRows, row)
}

// indentRowSpan is the number of rows from the first one on whose inset on
// one side can differ from the rows after them.
func indentRowSpan(rows int, steps []IndentStep) int {
	if len(steps) == 0 {
		return abs(rows)
	}
	span := 0
	for _, s := range steps {
		if s.Rows <= 0 {
			break
		}
		span += s.Rows
	}
	return span
}

// stepsForRow is the inset the steps give a row.
func stepsForRow(steps []IndentStep, row int) bag.ScaledPoint {
	for _, s := range steps {
		if s.Rows <= 0 || row < s.Rows {
			return s.Inset
		}
		row -= s.Rows
	}
	return 0
}

// indentForRow selects the inset for a row: 0 rows means every row, a positive
// count means the first n, a negative count means every row except the first n.
func indentForRow(indent bag.ScaledPoint, rows, row int) bag.ScaledPoint {
	switch {
	case rows == 0:
		return indent
	case rows < 0:
		if row >= -1*rows {
			return indent
		}
		return bag.ScaledPoint(0)

	case rows > 0:
		if rows > row {
			return indent
		}
		return bag.ScaledPoint(0)
	}
	return bag.ScaledPoint(0)
}

// breakHere is called at each legal breakpoint n of the first pass.
func (lb *linebreaker) breakHere(n Node) {
	if lb.settings.Breaker != nil {
		lb.addCandidate(n)
		return
	}
	lb.mainLoop(n)
}

func (lb *linebreaker) mainLoop(n Node) {
	active := lb.activeNodesA
	lb.preva = nil
	pi, _ := lb.breakPenalty(n)
	forced := pi <= -10000

	// Best anchor for the emergency overfull-line fallback below: the latest
	// (max sumW = closest to n, so the forced overfull line is as short as
	// possible) breakpoint that gets deactivated *because its line is
	// overfull*, ties broken toward the fewest demerits. Accumulated across
	// all line-group iterations of this mainLoop call, because the emergency
	// only fires once the active list is fully drained.
	var bestOverfull *Breakpoint
	// Best anchor among the breakpoints a forced break deactivates without
	// their line being overfull: the fewest demerits, ties broken toward the
	// latest position. Their lines all fit, so the one with the fewest
	// demerits gives the paragraph the fewest.
	var bestForced *Breakpoint

	// The outer loop calculates dmin for each of the four fitness classes c.
	for active != nil {
		before := lb.preva
		var class int
		dmin := math.MaxInt
		dc := [4]int{math.MaxInt, math.MaxInt, math.MaxInt, math.MaxInt}
		ac := [4]*Breakpoint{}
		rc := [4]float64{}
		ec := [4]bag.ScaledPoint{}

		// The inner loop deactivates all unreachable breakpoints and calculates
		// demerits/dmin.
		for {
			nexta := active.next

			// For each active breakpoint check if the breakpoint is still
			// active (= reachable from the current position backward). If not,
			// remove them from the current list of active nodes.
			r, sumExpand, overfullNoShrink := lb.computeAdjustmentRatio(n, active)

			// Knuth-Plass 1981 §4: deactivate active a if the line a→b is
			// definitively overfull, i.e. either r < -1 (Z > 0 but shrink
			// would have to exceed 100%) or "L > l_j AND Z = 0" (no shrink
			// reservoir at all). The two cases are equivalent in semantics
			// — once a→b is too wide, no later b' > b can become feasible
			// from a, since the line only grows.
			if r < -1 || overfullNoShrink || forced {
				// If line is too wide or a forced break, we can remove the node
				// from the active list.
				if r < -1 || overfullNoShrink {
					if bestOverfull == nil || active.sumW > bestOverfull.sumW ||
						(active.sumW == bestOverfull.sumW && active.Demerits < bestOverfull.Demerits) {
						bestOverfull = active
					}
				} else if bestForced == nil || active.Demerits < bestForced.Demerits ||
					(active.Demerits == bestForced.Demerits && active.sumW > bestForced.sumW) {
					bestForced = active
				}
				lb.removeActiveNode(active)
			} else {
				lb.preva = active
			}

			// There might be active breakpoints (after cleanup), so all of them
			// are a candidate for a final breakpoint. For each fitness class,
			// we chose the best candidate (with the fewest total demerits)
			if lb.feasible(r) {
				// That looks like a good breakpoint.
				c, demerits := lb.calculateDemerits(active, r, n)

				// Update candidate if (and only if) the total demerits are less
				// than the previous total demerits for this fitness class, or
				// equal over fewer lines: the last class holds several lines,
				// and the fewer lines are what the final pick would take.
				//
				// Also update the minimum demerits for this position.
				if demerits < dc[c] || (demerits == dc[c] && ac[c] != nil && active.Line < ac[c].Line) {
					dc[c] = demerits
					ac[c] = active
					rc[c] = r
					ec[c] = sumExpand
					if demerits < dmin {
						dmin = demerits
					}
				}
			}
			class = lb.lineClass(active.Line)

			if active = nexta; active == nil {
				break
			}
			// The next active node can be in the next class, so we quit the
			// calculation of the best breakpoint. This works, because the list
			// of active nodes is ordered ascending by class (TeX: The Program
			// §835).
			if class < lb.lineClass(active.Line) {
				break
			}
		}
		if dmin < math.MaxInt {
			if class == lb.easyLine {
				// The last class runs to the end of the list. Its new
				// breakpoints go first in it, as a line's do below easyLine,
				// so that a tie goes to the latest break in either.
				first := lb.activeNodesA
				if before != nil {
					first = before.next
				}
				lb.preva = before
				lb.appendBreakpointHere(n, dmin, dc, ac, rc, ec, first)
			} else {
				lb.appendBreakpointHere(n, dmin, dc, ac, rc, ec, active)
			}
		}
		if dmin == math.MaxInt && lb.activeNodesA == nil {
			lb.emergency = true
			W, E, Y, Z := lb.computeSum(n)
			lb.markFirstTab(n)
			// Anchor the emergency line. A breakpoint a forced break
			// deactivated without its line being overfull comes first: its
			// line fits, it is only too loose to be feasible, as before a
			// forced Penalty with no fill stretch in a justified paragraph
			// (a line before a HardBreak is measured with fill stretch and
			// does not get here). Otherwise take the best
			// overfull breakpoint found this round (latest position, fewest
			// demerits), so an unbreakable run wider than HSize (a long URL,
			// or the mailmerge company block where dropped <br/> glued
			// several fields into one ~220pt token) does not drag every
			// preceding word onto its own line. With ragged alignment every
			// word break is feasible (r=0), so the plain LIFO inactiveNodesP
			// would be the deepest single-word chain.
			lastInactive := lb.inactiveNodesP
			if bestForced != nil {
				lastInactive = bestForced
			} else if bestOverfull != nil {
				lastInactive = bestOverfull
			}
			var pre Node
			if d, ok := n.(*Disc); ok {
				pre = d.Pre
			}
			// The line is not feasible, but a caller sees what it is: R is
			// its real adjustment ratio, -Inf for an overfull line with
			// nothing to shrink, and the fitness class follows from it, as
			// in TeX (TeX: The Program §852, §853).
			r, _, overfullNoShrink := lb.computeAdjustmentRatio(n, lastInactive)
			if overfullNoShrink {
				r = math.Inf(-1)
			}

			bp := &Breakpoint{
				id:       int(breakpointNextID.Add(1)),
				Position: n,
				Pre:      pre,
				Line:     lastInactive.Line + 1,
				from:     lastInactive,
				next:     active,
				Fitness:  calculateFitnessClass(r),
				Width:    lb.sumW - lastInactive.sumW,
				lineSums: lineSums{
					sumW: W, sumExpand: E, sumY: Y, sumZ: Z,
					stretchFil: lb.stretchFil, stretchFill: lb.stretchFill, stretchFilll: lb.stretchFilll,
				},
				calculatedExpand: lb.sumExpand - lastInactive.sumExpand,
				R:                r,
				Demerits:         lastInactive.Demerits + 1000,
				Emergency:        true,
			}
			lb.appendNewBreakpoint(bp)
		}
	}
}

func (lb *linebreaker) appendBreakpointHere(n Node, dmin int, dc [4]int, ac [4]*Breakpoint, rc [4]float64, ec [4]bag.ScaledPoint, active *Breakpoint) {
	W, E, Y, Z := lb.computeSum(n)
	lb.markFirstTab(n)

	width := lb.sumW
	var pre Node
	switch v := n.(type) {
	case *Penalty:
		width += v.Width
	case *Disc:
		width += 5 * bag.Factor
		pre = v.Pre
	}

	for c := range 4 {
		if dc[c] <= dmin+lb.settings.DemeritsFitness {
			bp := &Breakpoint{
				id:       int(breakpointNextID.Add(1)),
				Position: n,
				Pre:      pre,
				Line:     ac[c].Line + 1,
				from:     ac[c],
				next:     active,
				Fitness:  c,
				Width:    width - ac[c].sumW,
				lineSums: lineSums{
					sumW: W, sumExpand: E, sumY: Y, sumZ: Z,
					stretchFil: lb.stretchFil, stretchFill: lb.stretchFill, stretchFilll: lb.stretchFilll,
				},
				calculatedExpand: ec[c],
				R:                rc[c],
				Demerits:         dc[c],
			}
			lb.appendNewBreakpoint(bp)
		}
	}
}

func (lb *linebreaker) appendNewBreakpoint(bp *Breakpoint) {
	if lb.preva == nil {
		lb.activeNodesA = bp
	} else {
		lb.preva.next = bp
	}
	lb.preva = bp
}

// breakPass finds the breakpoints of the paragraph at n, with the
// EmergencyStretch if emergencyStretch is set. It returns the line breaker
// with its active and inactive breakpoints, the paragraph's root breakpoint
// and its last node.
func breakPass(n Node, settings *LinebreakSettings, emergencyStretch bool) (lb *linebreaker, root *Breakpoint, endNode Node) {
	var prevItemBox bool
	lb = newLinebreaker(settings)
	if emergencyStretch {
		lb.emergencyStretch = settings.EmergencyStretch
	}
	if lb.ts = NewTabStops(settings); lb.ts != nil {
		lb.firstTab = map[Node]int{}
		lb.runs = lb.measureTabRuns(n)
	}
	root = &Breakpoint{id: int(breakpointNextID.Add(1)), Fitness: 1, Position: n}
	lb.activeNodesA = root

	for e := n; e != nil; e = e.Next() {
		// breakable after
		switch t := e.(type) {
		case *Glue:
			if lb.keep && lb.isTab(t) {
				lb.keep = false
			}
			if prevItemBox && !lb.keep {
				// b legal breakpoint
				lb.breakHere(t)
			}
			wBefore := lb.sumW

			lb.sumW += t.Width
			lb.sumZ += t.Shrink

			switch t.StretchOrder {
			case StretchFil:
				lb.stretchFil += t.Stretch
			case StretchFill:
				lb.stretchFill += t.Stretch
			case StretchFilll:
				lb.stretchFilll += t.Stretch
			default:
				lb.sumY += t.Stretch
			}
			if lb.isTab(t) {
				run := lb.runs[t]
				lb.tabs = append(lb.tabs, tabMark{wBefore: wBefore, after: lb.lineSums, run: run})
				lb.keep = run.keep
			}
			prevItemBox = false
		case *Penalty:
			prevItemBox = false
			if lb.keep && isForcedBreak(t) {
				lb.keep = false
			}
			if t.Penalty < 10000 && !lb.keep {
				lb.breakHere(t)
			}
		case *HardBreak:
			prevItemBox = false
			lb.keep = false
			lb.breakHere(t)
		case *Disc:
			// NOTE: Do NOT reset prevItemBox here. A Disc is not a "box" in TeX terms.
			// If we reset it, a Glue following a Disc won't be considered as a breakpoint,
			// causing breaks at Disc (with hyphen) instead of at Glue (space).
			if pi, _ := lb.breakPenalty(t); pi < 10000 && !lb.keep {
				lb.breakHere(t)
			}
		case *Glyph:
			prevItemBox = true
			lb.sumW += t.Width
			if lb.settings.FontExpansion != 0 {
				extend := bag.MultiplyFloat(t.Width, settings.FontExpansion)
				lb.sumExpand += extend
			}
		case *StartStop, *Lang:
			// A marker takes no room, so a glue after it is breakable only if
			// what came before the marker was a box. Otherwise a paragraph of
			// only white space breaks at its own markers.
		default:
			prevItemBox = true
			wd, _, _ := e.Sizes(Horizontal)
			lb.sumW += wd
		}
		endNode = e
	}
	return lb, root, endNode
}

// Linebreak breaks the node list starting at n into lines. Returns a VList of
// HLists and information about each line.
func Linebreak(n Node, settings *LinebreakSettings) (*VList, []*Breakpoint) {
	if n == nil {
		return nil, nil
	}
	// TeX uses \emergencystretch in a last pass only, when the pass with
	// \tolerance ends in an emergency line (TeX: The Program §873). Under a
	// Breaker there are no passes, every line is measured with it.
	lb, root, endNode := breakPass(n, settings, settings.Breaker != nil)
	if lb.emergency && settings.EmergencyStretch > 0 && settings.Breaker == nil {
		lb, root, endNode = breakPass(n, settings, true)
	}
	// The order of the breakpoints is from last breakpoint to first breakpoint.
	var bps []*Breakpoint

	// There might be several nodes in here which end at the last glue with
	// different numbers of lines. Let's pick the one with the fewest total
	// demerits, as we do not specify a looseness parameter yet.
	demerits := math.MaxInt
	lastNode := lb.activeNodesA
	if lastNode == nil {
		lastNode = lb.inactiveNodesP
	}

	for e := lb.activeNodesA; e != nil; e = e.next {
		if e.Demerits < demerits {
			lastNode = e
			demerits = e.Demerits
		}
	}
	if settings.Breaker != nil {
		lastNode = lb.chooseBreaks(root)
	}

	var curPre Node
	// Now lastNode has the fewest total demerits.
	var vert Node
	bps = append(bps, lastNode)
	for e := lastNode; e != nil; e = e.from {
		if settings.HangingPunctuationEnd {
			// The glyph loses its advance so the line end ignores it. In a
			// left to right line the ink runs on from the origin past the
			// line end. A right to left line is mirrored after the break,
			// the glyph ends up at the left edge, and XOffset pulls the ink
			// out to the left by the advance. The PDF backend takes the
			// difference between Glyph.Width and the font advance back in
			// the TJ array, so the zero width does not open a gap before
			// the next glyph.
			hang := func(glyf *Glyph) {
				if settings.TextDirection == TextDirRTL {
					glyf.XOffset -= glyf.Width
				}
				glyf.Width = 0
			}
			if d, ok := e.Position.(*Disc); ok {
				if glyf, ok := Tail(d.Pre).(*Glyph); ok {
					// The kern of the glyph before to the hyphen does
					// not hang, the glyph before ends the line.
					for k := glyf.Prev(); k != nil; k = k.Prev() {
						kern, ok := k.(*Kern)
						if !ok {
							break
						}
						kern.Kern = 0
					}
					hang(glyf)
				}
			}
			if glyf, ok := e.Position.Prev().(*Glyph); ok {
				if len(glyf.Components) == 1 && unicode.IsPunct(rune(glyf.Components[0])) {
					hang(glyf)
				}
			}
		}
		startPos := e.Position
		var post Node
		// startPos.Prev() is nil at paragraph start
		if startPos.Prev() != nil {
			startPos = startPos.Next()
			// A Disc that replaces nodes starts the next line with its
			// Post in their place.
			if d, ok := e.Position.(*Disc); ok && d.ReplaceCount > 0 {
				for range d.ReplaceCount {
					if startPos != nil && startPos != endNode {
						startPos = startPos.Next()
					}
				}
				post = CopyList(d.Post)
			}
			// What the first pass discarded with the break does not start
			// the next line: the space after a Disc or a penalty, for
			// example. A tab stays.
			for post == nil && startPos != nil && startPos != endNode && lb.discardedWith(startPos, e.Position) {
				startPos = startPos.Next()
			}
		}
		if curPre != nil {
			insertListAfter(endNode.Prev(), curPre)
		}
		if post != nil && startPos != nil {
			tail := Tail(post)
			tail.SetNext(startPos)
			startPos.SetPrev(tail)
			startPos = post
		}
		// Set curPre for the next line, but NOT if we broke at a Disc
		// that's followed by a Glue (space) - in that case we're breaking
		// between words, not within a word, so no hyphen should appear.
		// It is a copy: the Disc keeps its Pre for another run of the
		// line breaker over the same list.
		curPre = CopyList(e.Pre)
		if e.Position.Type() == TypeDisc {
			if _, isGlue := e.Position.Next().(*Glue); isGlue {
				curPre = nil // Don't insert hyphen when breaking at word boundary
			}
		}
		if startPos != nil {
			var tabbed, aligned bool
			if lb.ts != nil {
				tabbed, aligned = lb.setTabs(startPos, endNode, e.Line)
			}
			// if PDF/UA is written, the line end should have a space at the end.
			lineEnd := settings.LineEndGlue.Copy().(*Glue)
			// Forced-break suppression of justification: a line that
			// ends in a HardBreak should not be justified, even when
			// the surrounding paragraph is. In Justify mode
			// LineEndGlue / LineStartGlue are zero-stretch placeholders
			// (StretchOrder = StretchNormal), so the only stretch
			// source for the line is the inline Word-Glues — those
			// would get spread out to span HSize. Substitute a fill-
			// stretch LineEndGlue for this one line; its higher
			// StretchOrder dominates the per-line glue accounting and
			// the Word-Glues stay at their natural width.
			//
			// Left/Right/Center already configure a fill-stretch
			// LineEndGlue or LineStartGlue at the paragraph level, so
			// no override is needed there — the existing per-line glue
			// carries the effect for free.
			//
			// Note: the line being built here ends at endNode (the
			// next break trigger that follows e in source order). When
			// endNode is the HardBreak, this is the line we want to
			// fix. e.Position itself marks the START of this line and
			// is therefore the wrong node to test.
			//
			// The slack goes to the line end, which in a right to left line
			// is the left edge: the leftskip takes the fill there.
			leftskip := settings.LineStartGlue.Copy().(*Glue)
			if settings.setsLastLine(startPos, endNode) {
				leftskip = settings.LastLineStartGlue.Copy().(*Glue)
				lineEnd = settings.LastLineEndGlue.Copy().(*Glue)
				if g, ok := endNode.Prev().(*Glue); ok && g.Attributes["origin"] == "lineend" {
					g.Stretch = 0
				}
			} else if _, endsAtHB := endNode.(*HardBreak); endsAtHB {
				if settings.LineEndGlue.StretchOrder < StretchFil &&
					settings.LineStartGlue.StretchOrder < StretchFil {
					fill := NewGlue()
					fill.Stretch = bag.Factor
					fill.StretchOrder = StretchFill
					if settings.TextDirection == TextDirRTL {
						fill.Subtype = GlueLineStart
						leftskip = fill
					} else {
						fill.Subtype = GlueLineEnd
						lineEnd = fill
					}
				}
			}
			if tabbed {
				lb.setFromStart(leftskip, lineEnd, aligned)
			}
			lineEnd.Attributes = H{"origin": "lineend"}
			// The right-hand inset is width added to the line-end glue rather
			// than a narrower hbox: the line still spans the full HSize, so
			// alignment resolves inside the measure that is left, exactly as it
			// does for the left inset.
			lineEnd.Width += lb.getIndentRight(e.Line)
			InsertAfter(startPos, endNode.Prev(), lineEnd)

			// indentation
			leftskip.Attributes = H{"origin": "leftskip"}
			leftskip.Width += lb.getIndent(e.Line)
			startPos = InsertBefore(startPos, startPos, leftskip)
			hl := HpackToWithEnd(startPos, endNode.Prev(), lb.settings.HSize, FontExpansion(lb.settings.FontExpansion), SqueezeOverfullBoxes(settings.SqueezeOverfullBoxes))
			if hl.Attributes == nil {
				hl.Attributes = H{"origin": "line"}
			} else {
				hl.Attributes["origin"] = "line"
			}
			hl.TextDir = settings.TextDirection
			if settings.LineModel != nil {
				hl.Height, hl.Depth = settings.LineModel.LineBox(hl, settings)
			} else if settings.HalfLeading {
				// CSS half-leading: grow the line box symmetrically to
				// LineHeight instead of emitting lineskip glue below. The
				// output positions each line by its Height, so the baseline
				// moves down automatically; baseline-to-baseline distances
				// and the total paragraph height are unchanged. Lines taller
				// than LineHeight keep their natural size (no negative
				// leading).
				if extra := settings.LineHeight - hl.Height - hl.Depth; extra > 0 {
					half := extra / 2
					hl.Height += half
					hl.Depth += extra - half
				}
			}
			recordTrim(hl, settings)
			vert = InsertBefore(vert, vert, hl)
			// insert vertical glue if necessary, above every line but the
			// first, which starts at the breakpoint with no from
			if e.from != nil {
				if settings.LineModel != nil {
					if lineskip := settings.LineModel.Leading(hl, settings); lineskip != nil {
						vert = InsertBefore(vert, vert, lineskipOrigin(lineskip, "lineskip"))
					}
				} else if !settings.HalfLeading {
					lineskip := NewGlue()
					lineskip.Attributes = H{"origin": "lineskip"}
					if totalHeightHL := hl.Height + hl.Depth; totalHeightHL < settings.LineHeight {
						lineskip.Width = settings.LineHeight - totalHeightHL
					}
					vert = InsertBefore(vert, vert, lineskip)
				}
				endNode = e.Position
				bps = append(bps, e)
			}
		}
	}
	// reverse the order
	for i, j := 0, len(bps)-1; i < j; i, j = i+1, j-1 {
		bps[i], bps[j] = bps[j], bps[i]
	}
	// In half-leading mode there is no trailing glue to omit: half the
	// leading sits in the last line's depth by construction, so
	// OmitLastLeading has no meaning there.
	if settings.LineModel != nil {
		if !settings.OmitLastLeading {
			hl := Tail(vert).(*HList)
			if lineskip := settings.LineModel.Leading(hl, settings); lineskip != nil {
				vert = InsertAfter(vert, hl, lineskipOrigin(lineskip, "last lineskip"))
			}
		}
	} else if !settings.OmitLastLeading && !settings.HalfLeading {
		lineskip := NewGlue()
		lineskip.Attributes = H{"origin": "last lineskip"}
		hl := Tail(vert).(*HList)

		if totalHeightHL := hl.Height + hl.Depth; totalHeightHL < settings.LineHeight {
			lineskip.Width = settings.LineHeight - totalHeightHL
		}
		vert = InsertAfter(vert, hl, lineskip)
	}
	vl := Vpack(vert)
	vl.Attributes = H{"origin": "Linebreak"}
	vl.TextDir = settings.TextDirection
	return vl, bps
}

// lineskipOrigin marks a model's leading glue as the built-in lineskip is
// marked, unless the model gave it attributes of its own.
func lineskipOrigin(g *Glue, origin string) *Glue {
	if g.Attributes == nil {
		g.Attributes = H{"origin": origin}
	}
	return g
}

// edgeStretchShrink returns the finite stretch and shrink of LineStartGlue
// and LineEndGlue together. Stretch of order fil or higher is not finite and
// handled as alignment filler in computeAdjustmentRatio.
func (ls *LinebreakSettings) edgeStretchShrink() (stretch, shrink bag.ScaledPoint) {
	add := func(g *Glue) {
		if g == nil {
			return
		}
		if g.StretchOrder == StretchNormal {
			stretch += g.Stretch
		}
		if g.ShrinkOrder == StretchNormal {
			shrink += g.Shrink
		}
	}
	add(ls.LineStartGlue)
	add(ls.LineEndGlue)
	return stretch, shrink
}

// setsLastLine reports whether the line from start to end takes
// LastLineStartGlue and LastLineEndGlue.
func (ls *LinebreakSettings) setsLastLine(start, end Node) bool {
	if ls.LastLineStartGlue == nil || ls.LastLineEndGlue == nil || !isForcedBreak(end) {
		return false
	}
	if ls.LastLineStartGlue.StretchOrder >= StretchFil || ls.LastLineEndGlue.StretchOrder >= StretchFil {
		return true
	}
	for n := start; n != nil && n != end; n = n.Next() {
		if g, ok := n.(*Glue); ok && g.Stretch > 0 && g.StretchOrder == StretchNormal {
			return true
		}
	}
	return false
}

// AppendLineEndAfter adds a penalty 10000, glue 0pt plus 1fil, penalty -10000
// after n (the node lists starting with head). It returns the new head (if head
// is nil) and the penalty node (the tail of the list).
func AppendLineEndAfter(head, n Node) (Node, Node) {
	if head == nil {
		head = n
	}
	p := NewPenalty()
	p.Penalty = 10000
	head = InsertAfter(head, n, p)
	g := NewGlue()
	g.Attributes = H{"origin": "lineend"}
	g.Width = 0
	g.Stretch = 1 * bag.Factor
	g.StretchOrder = 1
	head = InsertAfter(head, p, g)

	p = NewPenalty()
	p.Penalty = -10000
	head = InsertAfter(head, g, p)
	return head, p
}

// LineTrimStart and LineTrimEnd are the attribute keys of a line's trim
// (CSS Inline 3 text-box-trim with text-box-edge: text), each a
// bag.ScaledPoint: how far its height reaches above the text-over edge of the
// paragraph's font, and how far its depth reaches below the text-under edge.
// Linebreak sets them on a line when LinebreakSettings.Font is set and the
// amount is not zero. A LineModel's LineBox may record them itself, which
// Linebreak keeps.
//
// A trim can be negative: the line box then ends inside the text edge. Under
// HalfLeading, which spreads the leading over the em box, a trim is the
// half-leading minus the part of the content area outside the em box, and
// the content area is usually the taller: with Arial-like metrics at 10pt,
// the start trim is negative from a line height of about 11pt.
const (
	LineTrimStart = "trimStart"
	LineTrimEnd   = "trimEnd"
)

// recordTrim sets the trims of line hl, whose line box is set.
func recordTrim(hl *HList, settings *LinebreakSettings) {
	var over, under bag.ScaledPoint
	if f := settings.Font; f != nil {
		over, under = hl.Height-f.ContentAscent, hl.Depth-f.ContentDescent
	}
	setTrim(hl, LineTrimStart, over, settings.Font != nil)
	setTrim(hl, LineTrimEnd, under, settings.Font != nil)
}

// setTrim records amount as hl's key unless the line model recorded one,
// and leaves no key that is 0.
func setTrim(hl *HList, key string, amount bag.ScaledPoint, measured bool) {
	if t, ok := hl.Attributes[key].(bag.ScaledPoint); ok {
		if t == 0 {
			delete(hl.Attributes, key)
		}
		return
	}
	if measured && amount != 0 {
		hl.Attributes[key] = amount
	}
}
