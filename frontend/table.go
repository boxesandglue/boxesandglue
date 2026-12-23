package frontend

import (
	"fmt"
	"slices"
	"strings"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/color"
	"github.com/boxesandglue/boxesandglue/backend/document"
	"github.com/boxesandglue/boxesandglue/backend/node"
	"github.com/boxesandglue/boxesandglue/frontend/pdfdraw"
)

// Table represents tabular material to be typeset.
type Table struct {
	FontFamily *FontFamily
	doc        *Document
	Rows       TableRows
	ColSpec    []ColSpec
	// BorderModel is how the borders of neighbouring cells meet. The zero
	// value is BorderModelCollapse: the border between two cells is drawn
	// once, as wide as the wider of the two, and the table's own border
	// (BorderTopWidth and friends) is merged into the cells on the edge.
	// BorderModelSeparate draws every border of every cell and keeps the
	// cells apart by BorderSpacingHorizontal and BorderSpacingVertical,
	// also between the outer cells and the edge of the table; the table's
	// own border is then not drawn here but left to the caller, who knows
	// the table's padding and background.
	BorderModel             BorderModel
	BorderSpacingHorizontal bag.ScaledPoint
	BorderSpacingVertical   bag.ScaledPoint
	BorderTopWidth          bag.ScaledPoint
	BorderRightWidth        bag.ScaledPoint
	BorderBottomWidth       bag.ScaledPoint
	BorderLeftWidth         bag.ScaledPoint
	BorderTopColor          *color.Color
	BorderRightColor        *color.Color
	BorderBottomColor       *color.Color
	BorderLeftColor         *color.Color
	// BorderTopStyle and friends are the styles of the table's own
	// border, see TableCell.BorderTopStyle.
	BorderTopStyle    BorderStyle
	BorderRightStyle  BorderStyle
	BorderBottomStyle BorderStyle
	BorderLeftStyle   BorderStyle
	columnWidths      []bag.ScaledPoint
	rowHeights        []bag.ScaledPoint
	cellMatrix        matrix
	MaxWidth          bag.ScaledPoint
	FontSize          bag.ScaledPoint
	Leading           bag.ScaledPoint
	nCol              int
	nRow              int
	Stretch           bool
	HeaderRows        int // number of initial rows that are header rows (from <thead>)
	FooterRows        int // number of trailing rows that are footer rows (from <tfoot>)
}

// BorderModel is the value of SettingBorderCollapse and Table.BorderModel:
// the collapsing or the separated borders model of CSS 2.1 §17.6.
type BorderModel int

const (
	// BorderModelCollapse draws the border between two cells once.
	BorderModelCollapse BorderModel = iota
	// BorderModelSeparate draws every border of every cell and keeps the
	// cells apart by the border spacing.
	BorderModelSeparate
)

func (bm BorderModel) String() string {
	if bm == BorderModelSeparate {
		return "separate"
	}
	return "collapse"
}

// TableRow represents a row in a table.
type TableRow struct {
	// ID is the source element's id, copied onto the hlist the row builds.
	ID               string
	table            *Table
	Cells            []*TableCell
	CalculatedHeight bag.ScaledPoint
	// MinHeight is the declared height of the row (CSS `height` on a
	// <tr>). CSS 2.1 §17.5.3 treats it as a lower bound: the row grows
	// to fit its cells but never shrinks below it.
	MinHeight bag.ScaledPoint
	// FixedHeight, when not zero, is the height of the row whatever its
	// cells hold (Word's "exact" row height), and MinHeight on the row and
	// its cells is ignored. Content that does not fit draws past the row in
	// the direction its VAlign leaves open, while background and borders
	// keep the row height. Rows are drawn in order, so content that runs
	// into the next row is painted over by that row's background. A row
	// with a fixed height never breaks inside, and a rowspan's missing
	// height goes to the rows of the span that are not fixed.
	FixedHeight bag.ScaledPoint
	VAlign      VerticalAlignment
	// BreakInside lets the row break across pages or frames: BuildTable
	// gives its hlist a RowSplitter in Attributes["_split"]. A row a rowspan
	// reaches into or out of stays whole. When a nested table in the row
	// breaks, its header rows are not repeated in the rest.
	BreakInside bool
	row         int
}

// TableCell represents a table cell
type TableCell struct {
	BackgroundColor *color.Color
	// BackgroundBelow holds colors painted below BackgroundColor, the lowest
	// first. They show through a transparent BackgroundColor, the way a cell
	// sits on top of its row.
	BackgroundBelow   []*color.Color
	BorderTopColor    *color.Color
	BorderBottomColor *color.Color
	BorderLeftColor   *color.Color
	BorderRightColor  *color.Color
	// BorderTopStyle and friends draw a border dashed or dotted. The width
	// alone decides whether a cell has a border: the zero value, like
	// BorderStyleSolid, draws a solid one.
	BorderTopStyle    BorderStyle
	BorderBottomStyle BorderStyle
	BorderLeftStyle   BorderStyle
	BorderRightStyle  BorderStyle
	row               *TableRow
	vlist             *node.VList
	Contents          []any
	nextCell          []*TableCell
	nextRow           []*TableCell
	BorderTopWidth    bag.ScaledPoint
	BorderBottomWidth bag.ScaledPoint
	BorderLeftWidth   bag.ScaledPoint
	BorderRightWidth  bag.ScaledPoint
	CalculatedWidth   bag.ScaledPoint
	CalculatedHeight  bag.ScaledPoint
	// SpecifiedWidth is the cell's declared width (CSS `width` on a
	// <td>/<th>, percentages already resolved against the table width).
	// Zero means "not specified". CSS 2.1 §17.5.2.2 folds it into the
	// automatic layout as a lower bound for the column, so a cell can
	// widen its column beyond the content but never clips content that
	// needs more room. Cells spanning several columns are ignored.
	SpecifiedWidth bag.ScaledPoint
	// MinHeight is the cell's declared height (CSS `height` on a
	// <td>/<th>), measured on the outside of the cell including padding
	// and borders. Like the row's MinHeight it is a lower bound only
	// (CSS 2.1 §17.5.3), zero means "not specified".
	MinHeight                   bag.ScaledPoint
	HAlign                      HorizontalAlignment
	VAlign                      VerticalAlignment
	ExtraColspan                int
	ExtraRowspan                int
	PaddingTop                  bag.ScaledPoint
	PaddingBottom               bag.ScaledPoint
	PaddingLeft                 bag.ScaledPoint
	PaddingRight                bag.ScaledPoint
	calculatedBorderLeftWidth   bag.ScaledPoint
	calculatedBorderRightWidth  bag.ScaledPoint
	calculatedBorderTopWidth    bag.ScaledPoint
	calculatedBorderBottomWidth bag.ScaledPoint
	// leftSeamReach is how far the line this cell draws on its left reaches
	// into the cell before it, which leaves that half to it: a seam drawn
	// in two halves shows a hairline where they meet once antialiased.
	leftSeamReach bag.ScaledPoint
	// The formatted contents of the last build() call and the width they
	// were formatted for. BuildTable builds every cell twice with the same
	// width, once to find the row height and once to pack the row, and the
	// second pass reuses the contents instead of shaping and breaking the
	// paragraphs again. Reset at the start of BuildTable.
	contentCache      *node.VList
	contentCacheWidth bag.ScaledPoint
	// prepared holds the shaped paragraphs of Contents, one entry per
	// item and nil for items that are not plain text. minWidth shapes
	// them, minWidth and maxWidth measure them and build consumes them
	// for the line break, so every paragraph is shaped once per
	// BuildTable.
	prepared []*paragraphPrep
	rowStart int  // top left corner
	colStart int  // top left corner
	IsHeader bool // true for <th> cells
	// ID is the source element's id, copied onto the vlist the cell builds.
	ID string
}

// ColSpec represents common traits for a column such as width.
type ColSpec struct {
	ColumnWidth *node.Glue
}

type cellptr struct {
	cell    *TableCell
	colspan int
	rowspan int
}

type span struct {
	start   int
	end     int
	size    bag.ScaledPoint // colspan cell's max width
	minSize bag.ScaledPoint // colspan cell's min width
}

func (cell *TableCell) String() string {
	return fmt.Sprintf("x: %d y:%d", cell.colStart, cell.rowStart)
}

// tableOpts returns the typesetting options the table imposes on the
// paragraphs of its cells while measuring them.
func (cell *TableCell) tableOpts() []TypesettingOption {
	tbl := cell.row.table
	return []TypesettingOption{Family(tbl.FontFamily), Leading(tbl.Leading), FontSize(tbl.FontSize)}
}

// preparedText returns the shaped node list of the text at index i of
// Contents, shaping it on first use. The list is shaped for bag.MaxSP;
// the width only matters for the line break, which build runs later.
func (cell *TableCell) preparedText(i int, t *Text) (*paragraphPrep, error) {
	if cell.prepared == nil {
		cell.prepared = make([]*paragraphPrep, len(cell.Contents))
	}
	if prep := cell.prepared[i]; prep != nil {
		return prep, nil
	}
	prep, err := cell.row.table.doc.prepareParagraph(t, bag.MaxSP, cell.tableOpts()...)
	if err != nil {
		return nil, err
	}
	cell.prepared[i] = prep
	return prep, nil
}

// minWidth returns the min-content width of the cell: the widest unbreakable
// piece of its contents.
// TODO: also take into account the other possible elements.
func (cell *TableCell) minWidth() (bag.ScaledPoint, error) {
	minwd := bag.ScaledPoint(0)
	formatWidth := 1 * bag.Factor
	for i, cc := range cell.Contents {
		switch t := cc.(type) {
		case *Text:
			// Check if this is a box element
			if isBox, ok := t.Settings[SettingBox]; ok && isBox.(bool) {
				vl, err := cell.row.table.doc.formatBoxElement(t, formatWidth)
				if err != nil {
					return 0, err
				}
				if wd := minWidthWithoutStretch(vl); wd > minwd {
					minwd = wd
				}
			} else if prep, err := cell.preparedText(i, t); err != nil {
				return 0, err
			} else if !prep.done {
				if wd, _ := measureParagraph(prep); wd > minwd {
					minwd = wd
				}
			} else {
				// Paragraphs that resolve without line breaking (empty,
				// a nested table): make the smallest possible paragraph
				// and see how wide the longest lines are.
				vl, pi, err := cell.row.table.doc.FormatParagraph(t, formatWidth, cell.tableOpts()...)
				if err != nil {
					return 0, err
				}
				if pi == nil {
					return 0, nil
				}
				// pi.Widths is unreliable for hyphenation breaks: the
				// emergency-fallback path in the line breaker stores
				// Width = lb.sumW - lastInactive.sumW, which omits the
				// Disc.Pre (hyphen) glyph width even though it will be
				// inserted into the rendered line. Walk the produced
				// VList ourselves and sum the actual node widths so the
				// hyphen is counted — otherwise the column comes out
				// just narrow enough that the hyphen renders past the
				// cell border.
				if vl != nil {
					for line := vl.List; line != nil; line = line.Next() {
						hl, ok := line.(*node.HList)
						if !ok {
							continue
						}
						var lineW bag.ScaledPoint
						for hn := hl.List; hn != nil; hn = hn.Next() {
							switch hnt := hn.(type) {
							case *node.Glyph:
								lineW += hnt.Width
							case *node.Glue:
								lineW += hnt.Width
							case *node.Kern:
								lineW += hnt.Kern
							}
						}
						if lineW > minwd {
							minwd = lineW
						}
					}
				}
			}
		case FormatToVList:
			vl, err := t(formatWidth)
			if err != nil {
				return 0, err
			}
			if wd := minWidthWithoutStretch(vl); wd > minwd {
				minwd = wd
			}
		}
	}
	return minwd + cell.PaddingLeft + cell.PaddingRight + cell.BorderLeftWidth + cell.BorderRightWidth, nil
}

// maxWidth returns the max-content width of the cell: the longest line of
// its contents when nothing but forced breaks break a line.
func (cell *TableCell) maxWidth() (bag.ScaledPoint, error) {
	maxwd := bag.ScaledPoint(0)
	formatWidth := bag.MaxSP

	for i, cc := range cell.Contents {
		switch t := cc.(type) {
		case *Text:
			// Check if this is a box element
			if isBox, ok := t.Settings[SettingBox]; ok && isBox.(bool) {
				vl, err := cell.row.table.doc.formatBoxElement(t, formatWidth)
				if err != nil {
					return 0, err
				}
				if wd := maxWidthWithoutStretch(vl); wd > maxwd {
					maxwd = wd
				}
			} else if prep, err := cell.preparedText(i, t); err != nil {
				return 0, err
			} else if !prep.done {
				if _, wd := measureParagraph(prep); wd > maxwd {
					maxwd = wd
				}
			} else {
				// The paragraph was resolved for bag.MaxSP when it was
				// prepared, its line widths are the max-content width.
				info := prep.pi
				if info != nil {
					for _, wd := range info.Widths {
						if wd > maxwd {
							maxwd = wd
						}
					}
				}
			}
		case FormatToVList:
			vl, err := t(formatWidth)
			if err != nil {
				return 0, err
			}

			if wd := maxWidthWithoutStretch(vl); wd > maxwd {
				maxwd = wd
			}
		}
	}
	return maxwd + cell.BorderLeftWidth + cell.BorderRightWidth + cell.PaddingLeft + cell.PaddingRight, nil
}

// allVLists reports whether every item in the list is block-level, and so has to
// be stacked rather than packed horizontally.
func allVLists(head node.Node) bool {
	if head == nil {
		return false
	}
	for n := head; n != nil; n = n.Next() {
		if _, ok := n.(*node.VList); !ok {
			return false
		}
	}
	return true
}

// buildContents formats the cell contents for the given width and returns
// them as a single VList. The result is cached per width, see contentCache.
func (cell *TableCell) buildContents(paraWidth bag.ScaledPoint) (*node.VList, error) {
	if cell.contentCache != nil && cell.contentCacheWidth == paraWidth {
		vl := cell.contentCache
		// The first build linked the VList into a list that was discarded.
		vl.SetPrev(nil)
		vl.SetNext(nil)
		return vl, nil
	}
	fe := cell.row.table.doc
	// Apply cell's HAlign to paragraphs unless the Text already sets its own.
	var cellAlignOpt []TypesettingOption
	if cell.HAlign != HAlignDefault {
		cellAlignOpt = append(cellAlignOpt, HorizontalAlign(cell.HAlign))
	}

	var head node.Node
	var vl, formatted *node.VList
	var err error
	for i, cc := range cell.Contents {
		switch t := cc.(type) {
		case *Text:
			// Check if this is a box element that needs vertical formatting
			if isBox, ok := t.Settings[SettingBox]; ok && isBox.(bool) {
				// Box elements need vertical stacking, not horizontal formatting
				boxVL, err := fe.formatBoxElement(t, paraWidth)
				if err != nil {
					return nil, err
				}
				head = node.InsertAfter(head, node.Tail(head), boxVL)
			} else {
				opts := cellAlignOpt
				// Text-level SettingHAlign takes precedence over cell HAlign.
				if _, hasOwn := t.Settings[SettingHAlign]; hasOwn {
					opts = nil
				}
				// A paragraph shaped for the width calculation is broken
				// into lines here; the line breaker consumes it.
				var prep *paragraphPrep
				if cell.prepared != nil {
					prep, cell.prepared[i] = cell.prepared[i], nil
				}
				if prep != nil && !prep.done {
					formatted, _, err = fe.formatPrepared(t, prep, paraWidth, opts...)
				} else {
					formatted, _, err = fe.FormatParagraph(t, paraWidth, opts...)
				}
				if err != nil {
					return nil, err
				}
				head = node.InsertAfter(head, node.Tail(head), formatted)
			}
		case *node.HList:
			head = node.InsertAfter(head, node.Tail(head), node.CopyList(t))
		case FormatToVList:
			ftvResult, err := t(paraWidth)
			if err != nil {
				return nil, err
			}
			head = node.InsertAfter(head, node.Tail(head), ftvResult)
		default:
			return nil, fmt.Errorf("Table cell build(): unknown node type %T", t)
		}
	}
	// If head is already a single VList, use it directly; otherwise pack horizontally first
	if existingVL, ok := head.(*node.VList); ok && head.Next() == nil {
		vl = existingVL
	} else if allVLists(head) {
		// Several block-level items — one paragraph per line of a multi-line
		// value, say — have to STACK. HpackTo lays them out side by side, which
		// leaves the cell one line tall and pushes everything after the first
		// past the cell's width, where the next row overdraws it: the content
		// disappears with no warning and no overflow diagnostic.
		vl = node.Vpack(head)
		vl.Attributes = node.H{"origin": "vpack cell"}
	} else {
		hl := node.HpackTo(head, paraWidth)
		hl.Attributes = node.H{"origin": "hpack cell"}
		vl = node.Vpack(hl)
	}
	// A single VList is reused rather than wrapped, so it may already carry
	// attributes of its own (htmlbag's alt and tag on an image). Add the
	// label; do not replace the map.
	if vl.Attributes == nil {
		vl.Attributes = node.H{}
	}
	vl.Attributes["origin"] = "cell contents"
	cell.contentCache = vl
	cell.contentCacheWidth = paraWidth
	return vl, nil
}

// paintBorderLast marks border r of a cell to be painted after the
// backgrounds of the whole table, the way CSS paints a table (CSS 2.1
// Appendix E), as a layout artifact. Drawn cell by cell, the background of
// the next cell would cover part of a thin line in some viewers (Adobe
// Acrobat).
func paintBorderLast(r *node.Rule) {
	if r.Hide && r.Pre == "" {
		return
	}
	r.Attributes[document.PaintLast] = true
	r.Attributes["artifact"] = document.ArtifactLayout
}

func (cell *TableCell) build() (*node.VList, error) {
	paraWidth := cell.CalculatedWidth - cell.calculatedBorderLeftWidth - cell.calculatedBorderRightWidth - cell.PaddingLeft - cell.PaddingRight
	vl, err := cell.buildContents(paraWidth)
	if err != nil {
		return nil, err
	}
	var head node.Node = vl
	cellHeight := cell.CalculatedHeight
	if cellHeight == 0 {
		cellHeight = vl.Height + vl.Depth + cell.calculatedBorderTopWidth + cell.calculatedBorderBottomWidth + cell.PaddingBottom + cell.PaddingTop
	}

	glueHeight := cellHeight - cell.calculatedBorderTopWidth - cell.calculatedBorderBottomWidth - vl.Height - vl.Depth - cell.PaddingTop - cell.PaddingBottom
	valign := cell.VAlign
	if valign == VAlignDefault {
		valign = cell.row.VAlign
	}
	glueTopWidth := cell.PaddingTop
	glueBottomWidth := cell.PaddingBottom

	switch valign {
	case VAlignDefault, VAlignMiddle:
		glueTopWidth += glueHeight / 2
		glueBottomWidth += glueHeight / 2
	case VAlignTop:
		glueBottomWidth += glueHeight
	case VAlignBottom:
		glueTopWidth += glueHeight
	}

	if glueTopWidth != 0 {
		g := node.NewGlue()
		g.Width = glueTopWidth
		g.Attributes = node.H{"origin": "padding top / vertical alignment"}
		head = node.InsertBefore(head, vl, g)
	}

	if glueBottomWidth != 0 {
		g := node.NewGlue()
		g.Width = glueBottomWidth
		g.Attributes = node.H{"origin": "padding bottom / vertical alignment"}
		head = node.InsertAfter(head, vl, g)
	}

	vl = node.Vpack(head)
	// The content area is paraWidth wide whatever the content reports.
	// Narrower content would otherwise pull the right padding and border in
	// from the cell's edge.
	if vl.Width < paraWidth {
		vl.Width = paraWidth
	}
	vl.Attributes = node.H{"origin": "vertical cell part"}
	vl.Height = vl.Height + vl.Depth
	vl.Depth = 0
	head = nil
	if cell.calculatedBorderLeftWidth != 0 {
		if cell.BorderLeftColor == nil {
			cell.BorderLeftColor = cell.row.table.doc.GetColor("black")
		}
		r := node.NewRule()
		r.Height = cellHeight - cell.calculatedBorderTopWidth - cell.calculatedBorderBottomWidth
		r.Width = cell.calculatedBorderLeftWidth
		if cell.BorderLeftColor.Space == color.ColorNone {
			r.Hide = true
		} else {
			r.Pre = pdfdraw.New().Save().ColorNonstroking(*cell.BorderLeftColor).String()
			r.Post = pdfdraw.New().Restore().String()
		}
		r.Attributes = node.H{"origin": "left rule"}
		if cell.BorderLeftStyle.Stroked() && !r.Hide {
			// The line runs down the middle of the whole seam, which
			// reaches into the cell before.
			reach := cell.leftSeamReach
			x := (r.Width - reach) / 2
			r.Hide = true
			r.Pre = StrokeBorder(cell.BorderLeftStyle, *cell.BorderLeftColor, r.Width+reach, x, r.Height, x, -r.Depth)
			r.Post = ""
		} else if reach := cell.leftSeamReach; reach > 0 && !r.Hide {
			// The cell before draws its half underneath; this draws the
			// whole line on top of it, over the cell before's background.
			r.Hide = true
			r.Pre = pdfdraw.New().Save().ColorNonstroking(*cell.BorderLeftColor).Rect(-reach, -r.Depth, r.Width+reach, r.Height+r.Depth).Fill().Restore().String()
			r.Post = ""
		}
		paintBorderLast(r)
		head = r
	}

	if cell.PaddingLeft != 0 {
		g := node.NewGlue()
		g.Width = cell.PaddingLeft
		g.Attributes = node.H{"origin": "left glue"}
		head = node.InsertAfter(head, head, g)
	}
	head = node.InsertAfter(head, node.Tail(head), vl)
	if cell.PaddingRight != 0 {
		g := node.NewGlue()
		g.Width = cell.PaddingRight
		g.Attributes = node.H{"origin": "right glue"}
		head = node.InsertAfter(head, node.Tail(head), g)
	}

	if cell.calculatedBorderRightWidth != 0 {
		if cell.BorderRightColor == nil {
			cell.BorderRightColor = cell.row.table.doc.GetColor("black")
		}
		r := node.NewRule()
		r.Height = cellHeight - cell.calculatedBorderTopWidth - cell.calculatedBorderBottomWidth
		r.Width = cell.calculatedBorderRightWidth
		if cell.BorderRightColor.Space == color.ColorNone {
			r.Hide = true
		} else {
			r.Pre = pdfdraw.New().Save().ColorNonstroking(*cell.BorderRightColor).String()
			r.Post = pdfdraw.New().Restore().String()
		}
		r.Attributes = node.H{"origin": "right rule"}
		if cell.BorderRightStyle.Stroked() && !r.Hide {
			// A line of dashes or dots is drawn in one piece: by the cells
			// after the seam when they draw all of it, else here.
			covered := len(cell.nextCell) > 0
			for _, nc := range cell.nextCell {
				covered = covered && nc.leftSeamReach > 0
			}
			x := r.Width / 2
			r.Hide = true
			r.Pre, r.Post = "", ""
			if !covered {
				r.Pre = StrokeBorder(cell.BorderRightStyle, *cell.BorderRightColor, r.Width, x, r.Height, x, -r.Depth)
			}
		}
		paintBorderLast(r)
		head = node.InsertAfter(head, node.Tail(head), r)
	}
	hl := node.HpackTo(head, cell.CalculatedWidth)
	hl.Attributes = node.H{"origin": "hpack cell (2)"}
	head = hl

	if cell.calculatedBorderTopWidth != 0 {
		if cell.BorderTopColor == nil {
			cell.BorderTopColor = cell.row.table.doc.GetColor("black")
		}
		r := node.NewRule()
		r.Width = hl.Width
		r.Height = cell.calculatedBorderTopWidth
		if cell.BorderTopColor.Space == color.ColorNone {
			r.Hide = true
		} else {
			r.Pre = pdfdraw.New().Save().ColorNonstroking(*cell.BorderTopColor).String()
			r.Post = pdfdraw.New().Restore().String()
		}
		r.Attributes = node.H{"origin": "top rule"}
		if cell.BorderTopStyle.Stroked() && !r.Hide {
			y := r.Height / 2
			r.Hide = true
			r.Pre = StrokeBorder(cell.BorderTopStyle, *cell.BorderTopColor, r.Height, 0, y, r.Width, y)
			r.Post = ""
		}
		paintBorderLast(r)
		head = node.InsertBefore(head, head, r)
	}
	if cell.calculatedBorderBottomWidth != 0 {
		if cell.BorderBottomColor == nil {
			cell.BorderBottomColor = cell.row.table.doc.GetColor("black")
		}
		r := node.NewRule()
		r.Width = hl.Width
		r.Height = cell.calculatedBorderBottomWidth
		if cell.BorderBottomColor.Space == color.ColorNone {
			r.Hide = true
		} else {
			r.Pre = pdfdraw.New().Save().ColorNonstroking(*cell.BorderBottomColor).String()
			r.Post = pdfdraw.New().Restore().String()
		}
		r.Attributes = node.H{"origin": "bottom rule"}
		if cell.BorderBottomStyle.Stroked() && !r.Hide {
			y := r.Height / 2
			r.Hide = true
			r.Pre = StrokeBorder(cell.BorderBottomStyle, *cell.BorderBottomColor, r.Height, 0, y, r.Width, y)
			r.Post = ""
		}
		paintBorderLast(r)
		head = node.InsertAfter(head, node.Tail(head), r)
	}

	vl = node.Vpack(head)
	vl.Attributes = node.H{"origin": "td"}
	if cell.ID != "" {
		vl.Attributes["id"] = cell.ID
	}

	// Draw background color if set
	var background []string
	for _, col := range append(slices.Clip(cell.BackgroundBelow), cell.BackgroundColor) {
		// A rectangle without a color would be filled in black.
		if col != nil && col.Space != color.ColorNone {
			background = append(background, pdfdraw.New().Save().ColorNonstroking(*col).Rect(0, -vl.Height, vl.Width, vl.Height+vl.Depth).Fill().Restore().String())
		}
	}
	if len(background) > 0 {
		bgRule := node.NewRule()
		bgRule.Hide = true
		bgRule.Pre = strings.Join(background, " ")
		bgRule.Attributes = node.H{"origin": "cell background"}
		vl.List = node.InsertBefore(vl.List, vl.List, bgRule)
	}

	return vl, nil
}

func (row *TableRow) setHeight() ([]span, error) {
	maxht := bag.ScaledPoint(0)
	for _, cell := range row.Cells {
		cell.CalculatedWidth = 0
		for j := 0; j <= cell.ExtraColspan; j++ {
			cell.CalculatedWidth += row.table.columnWidths[cell.colStart+j]
		}
		// A cell spanning columns also covers the spacing between them.
		if row.table.BorderModel == BorderModelSeparate {
			cell.CalculatedWidth += row.table.BorderSpacingHorizontal * bag.ScaledPoint(cell.ExtraColspan)
		}
	}
	rowspans := []span{}
	for _, cell := range row.Cells {
		vl, err := cell.build()
		if err != nil {
			return nil, err
		}
		ht := vl.Height + vl.Depth
		if row.FixedHeight == 0 || cell.ExtraRowspan > 0 {
			ht = max(ht, cell.MinHeight)
		}
		if cell.ExtraRowspan == 0 {
			if ht > maxht {
				maxht = ht
			}
		} else {
			rowspans = append(rowspans, span{start: cell.rowStart, end: cell.rowStart + cell.ExtraRowspan, size: ht})
		}
	}
	if row.FixedHeight > 0 {
		row.table.rowHeights[row.row] = row.FixedHeight
	} else {
		row.table.rowHeights[row.row] = max(maxht, row.MinHeight)
	}
	return rowspans, nil
}

func (row *TableRow) calculateWidths() ([]bag.ScaledPoint, []bag.ScaledPoint, []span, error) {
	colspans := []span{}
	colwidthsMin := make([]bag.ScaledPoint, row.table.nCol)
	colwidthsMax := make([]bag.ScaledPoint, row.table.nCol)
	for _, c := range row.Cells {
		c.row = row
		minwd, err := c.minWidth()
		if err != nil {
			return nil, nil, nil, err
		}
		maxwd, err := c.maxWidth()
		if err != nil {
			return nil, nil, nil, err
		}
		if c.ExtraColspan == 0 {
			colwidthsMin[c.colStart] = minwd
			colwidthsMax[c.colStart] = maxwd
		} else {
			colspans = append(colspans, span{start: c.colStart, end: c.colStart + c.ExtraColspan, size: maxwd, minSize: minwd})
		}
	}
	return colwidthsMin, colwidthsMax, colspans, nil
}

func (row *TableRow) build() (*node.HList, error) {
	var head node.Node
	var tail node.Node
	// Separated model: spacing before the first cell and after every cell.
	var spacing bag.ScaledPoint
	if row.table.BorderModel == BorderModelSeparate {
		spacing = row.table.BorderSpacingHorizontal
	}
	addSpacing := func() {
		if spacing <= 0 {
			return
		}
		k := node.NewKern()
		k.Kern = spacing
		k.Attributes = node.H{"origin": "border spacing"}
		head = node.InsertAfter(head, tail, k)
		tail = k
	}
	addSpacing()
	for x := 0; x < row.table.nCol; x++ {
		cellptr := row.table.cellMatrix[x][row.row]
		if cellptr.cell == nil {
			continue
		}
		if cellptr.cell.rowStart == row.row {
			vl, err := cellptr.cell.build()
			if err != nil {
				return nil, err
			}
			head = node.InsertAfter(head, tail, vl)
			tail = vl
			addSpacing()
			x += cellptr.cell.ExtraColspan
		} else {
			// dummy cell because of rowspan
			g := node.NewGlue()
			g.Stretch = bag.Factor
			g.StretchOrder = 1
			g.Attributes = node.H{"origin": "rowspan skip"}
			hl := node.HpackTo(g, row.table.columnWidths[x])
			vl := node.Vpack(hl)
			vl.Attributes = node.H{"origin": "dummy cell"}
			head = node.InsertAfter(head, tail, vl)
			tail = vl
			addSpacing()
		}
	}
	hl := node.Hpack(head)
	hl.Attributes = node.H{"origin": "table row"}
	if row.ID != "" {
		hl.Attributes["id"] = row.ID
	}
	return hl, nil
}

// horizontalSpacingTotal is the width the border spacing takes in a row: one
// gap more than there are columns. Zero in the collapsing model.
func (tbl *Table) horizontalSpacingTotal() bag.ScaledPoint {
	if tbl.BorderModel != BorderModelSeparate || tbl.BorderSpacingHorizontal <= 0 {
		return 0
	}
	return tbl.BorderSpacingHorizontal * bag.ScaledPoint(tbl.nCol+1)
}

// MatrixString returns the debug string of the table matrix.
func (tbl *Table) MatrixString() string {
	return tbl.cellMatrix.String()
}

// TableRows is a collection of table rows.
type TableRows []*TableRow

func (tr *TableRows) calculateHeights() error {
	rowspans := []span{}
	var tbl *Table
	for i, row := range *tr {
		if i == 0 {
			tbl = row.table
		}
		rs, err := row.setHeight()
		if err != nil {
			return err
		}
		rowspans = append(rowspans, rs...)
	}
	for _, rs := range rowspans {
		sumHT := bag.ScaledPoint(0)
		free := 0
		for r := rs.start; r <= rs.end; r++ {
			sumHT += tbl.rowHeights[r]
			if tbl.Rows[r].FixedHeight == 0 {
				free++
			}
		}
		// With every row of the span fixed the cell overflows.
		if rs.size > sumHT && free > 0 {
			stretch := (rs.size - sumHT) / bag.ScaledPoint(free)
			for r := rs.start; r <= rs.end; r++ {
				if tbl.Rows[r].FixedHeight == 0 {
					tbl.rowHeights[r] = tbl.rowHeights[r] + stretch
				}
			}
		}
	}
	for _, row := range *tr {
		for _, cell := range row.Cells {
			cell.CalculatedHeight = 0
			for rs := 0; rs <= cell.ExtraRowspan; rs++ {
				cell.CalculatedHeight += row.table.rowHeights[cell.rowStart+rs]
			}
			// A cell spanning rows also covers the spacing between them.
			if tbl.BorderModel == BorderModelSeparate {
				cell.CalculatedHeight += tbl.BorderSpacingVertical * bag.ScaledPoint(cell.ExtraRowspan)
			}
		}
	}
	return nil
}

func (cp cellptr) String() string {
	return cp.cell.String()
}

type matrix [][]cellptr

func (m matrix) String() string {
	var b strings.Builder
	nRows := len(m[0])
	nCols := len(m)
	for y := range nRows {
		fmt.Fprintln(&b, strings.Repeat("---------------------+-", nCols))
		for x := range nCols {
			nextCells := fmt.Sprint(m[x][y].cell.nextCell)
			fmt.Fprintf(&b, "%5s [-> %9s] | ", m[x][y].cell, nextCells)
		}
		fmt.Fprintln(&b)
		for x := range nCols {
			nextRows := fmt.Sprint(m[x][y].cell.nextRow)
			fmt.Fprintf(&b, "%5s [-> %9s] | ", "", nextRows)
		}
		fmt.Fprintln(&b)
	}
	fmt.Fprintln(&b, strings.Repeat("---------------------+-", nCols))
	return b.String()
}

// A colspan of 1000 or more means "the rest of the row" (HTML clamps colspan at
// 1000, and a rule row spanning "all columns" is written with colspan="9999").
// Such a cell must not create thousands of empty columns, which the border
// spacing of the separated model would turn into thousands of gaps. It counts
// as one column, and gets what the other cells of its row leave.
const colspanRest = 999

// countColumns sets the number of columns: the columns the cells of a row take
// with their colspans and those that cells from the rows above take in it. It
// also ends every rowspan with its row group, as HTML does, the header rows,
// the footer rows and the rows between them.
func (tbl *Table) countColumns() {
	// busy is for how many rows, the current one included, a column is taken.
	var busy []int
	for y, row := range tbl.Rows {
		row.table = tbl
		row.row = y
		groupEnd := tbl.nRow - tbl.FooterRows
		if y < tbl.HeaderRows {
			groupEnd = tbl.HeaderRows
		} else if y >= groupEnd {
			groupEnd = tbl.nRow
		}
		x := 0
		for _, cell := range row.Cells {
			cell.ExtraRowspan = max(min(cell.ExtraRowspan, groupEnd-y-1), 0)
			cell.ExtraColspan = max(cell.ExtraColspan, 0)
			columns := cell.ExtraColspan + 1
			if cell.ExtraColspan >= colspanRest {
				columns = 1
			}
			for x < len(busy) && busy[x] > 0 {
				x++
			}
			for i := 0; i < columns; i++ {
				if x == len(busy) {
					busy = append(busy, 0)
				}
				if busy[x] > 0 {
					break
				}
				busy[x] = cell.ExtraRowspan + 1
				x++
			}
		}
		for i := range busy {
			busy[i] = max(busy[i]-1, 0)
		}
	}
	tbl.nCol = max(tbl.nCol, len(busy))
}

// analyzeTable builds some helper data structures for the table to calculate
// row span and col span and border widths (in case of border collapse).
func (tbl *Table) analyzeTable() {
	tbl.nRow = len(tbl.Rows)
	tbl.countColumns()

	// build n*m matrix where each entry points to the table cell which it displays.
	tbl.cellMatrix = make(matrix, tbl.nCol)

	for x := 0; x < tbl.nCol; x++ {
		tbl.cellMatrix[x] = make([]cellptr, tbl.nRow)
	}

	for y, row := range tbl.Rows {
		// free is the number of columns a colspan for the rest of the row
		// gets: those no other cell of the row and no cell from a row above
		// takes.
		free := tbl.nCol
		for x := 0; x < tbl.nCol; x++ {
			if tbl.cellMatrix[x][y].cell != nil {
				free--
			}
		}
		for _, cell := range row.Cells {
			if cell.ExtraColspan >= colspanRest {
				free--
			} else {
				free -= cell.ExtraColspan + 1
			}
		}
		x := 0
		for _, cell := range row.Cells {
			cell.row = row
			for x < tbl.nCol && tbl.cellMatrix[x][y].cell != nil {
				x++
			}
			// Only a colspan for the rest of the row that also spans rows
			// takes more columns in the rows below than were counted.
			if x == tbl.nCol {
				tbl.cellMatrix = append(tbl.cellMatrix, make([]cellptr, tbl.nRow))
				tbl.nCol++
			}
			if cell.ExtraColspan >= colspanRest {
				cell.ExtraColspan = max(free, 0)
				free = 0
			}
			// A colspan ends before a cell that reaches down from above.
			for i := 1; i <= cell.ExtraColspan; i++ {
				if x+i == tbl.nCol || tbl.cellMatrix[x+i][y].cell != nil {
					cell.ExtraColspan = i - 1
				}
			}
			cell.colStart = x
			cell.rowStart = y
			cell.calculatedBorderLeftWidth = cell.BorderLeftWidth
			cell.calculatedBorderRightWidth = cell.BorderRightWidth
			cell.calculatedBorderBottomWidth = cell.BorderBottomWidth
			cell.calculatedBorderTopWidth = cell.BorderTopWidth
			cell.leftSeamReach = 0
			for i := 0; i <= cell.ExtraColspan; i++ {
				for r := 0; r <= cell.ExtraRowspan; r++ {
					tbl.cellMatrix[x+i][y+r] = cellptr{cell: cell, colspan: cell.ExtraColspan - i, rowspan: cell.ExtraRowspan - r}
				}
			}
			x += cell.ExtraColspan + 1
		}
	}

	// Use this matrix to get the next pointers for table cells.

	// Get next table cells
	for row := 0; row < tbl.nRow; row++ {
		for col := 0; col < tbl.nCol; col++ {
			cellp := tbl.cellMatrix[col][row]
			if cellp.cell == nil {
				continue
			}
			for r := 0; r < cellp.rowspan+1; r++ {
				cellp = tbl.cellMatrix[col][row+r]
				col += cellp.colspan
				if col < tbl.nCol-1 {
					nc := tbl.cellMatrix[col+1][row+r].cell
					if nc != nil {
						// only append the next cell value if we have not appended it yet
						found := slices.Contains(cellp.cell.nextCell, nc)
						if !found {
							cellp.cell.nextCell = append(cellp.cell.nextCell, nc)
						}
					}
				}
			}
		}
	}

	// Get next table rows.
	for col := 0; col < tbl.nCol; col++ {
		for row := 0; row < tbl.nRow; row++ {
			cellp := tbl.cellMatrix[col][row]
			if cellp.cell == nil {
				continue
			}
			for c := 0; c < cellp.colspan+1; c++ {
				cellp = tbl.cellMatrix[col+c][row]
				row += cellp.rowspan
				if row < tbl.nRow-1 {
					nr := tbl.cellMatrix[col+c][row+1].cell
					if nr != nil {
						// only append the next cell value if we have not appended it yet
						found := slices.Contains(cellp.cell.nextRow, nr)
						if !found {
							cellp.cell.nextRow = append(cellp.cell.nextRow, nr)
						}
					}
				}
			}
		}
	}
	if tbl.BorderModel == BorderModelSeparate {
		// Every cell keeps all four borders as declared.
		return
	}
	// The table's own border merges into the cells on the edge: the wider
	// one wins and brings its colour.
	for _, row := range tbl.Rows {
		for _, cell := range row.Cells {
			if cell.colStart == 0 && tbl.BorderLeftWidth > cell.BorderLeftWidth {
				cell.BorderLeftWidth = tbl.BorderLeftWidth
				cell.calculatedBorderLeftWidth = tbl.BorderLeftWidth
				cell.BorderLeftColor = tbl.BorderLeftColor
				cell.BorderLeftStyle = tbl.BorderLeftStyle
			}
			if cell.colStart+cell.ExtraColspan == tbl.nCol-1 && tbl.BorderRightWidth > cell.BorderRightWidth {
				cell.BorderRightWidth = tbl.BorderRightWidth
				cell.calculatedBorderRightWidth = tbl.BorderRightWidth
				cell.BorderRightColor = tbl.BorderRightColor
				cell.BorderRightStyle = tbl.BorderRightStyle
			}
			if cell.rowStart == 0 && tbl.BorderTopWidth > cell.BorderTopWidth {
				cell.BorderTopWidth = tbl.BorderTopWidth
				cell.calculatedBorderTopWidth = tbl.BorderTopWidth
				cell.BorderTopColor = tbl.BorderTopColor
				cell.BorderTopStyle = tbl.BorderTopStyle
			}
			if cell.rowStart+cell.ExtraRowspan == tbl.nRow-1 && tbl.BorderBottomWidth > cell.BorderBottomWidth {
				cell.BorderBottomWidth = tbl.BorderBottomWidth
				cell.calculatedBorderBottomWidth = tbl.BorderBottomWidth
				cell.BorderBottomColor = tbl.BorderBottomColor
				cell.BorderBottomStyle = tbl.BorderBottomStyle
			}
		}
	}
	// Collapsing borders (CSS 2.1 §17.6.2.1, reduced to width): where two
	// cells meet, the wider border wins and brings its colour. Between
	// columns each cell draws half of it, so the line sits on the column
	// boundary; between rows the upper cell draws all of it and the lower
	// cell nothing, so a table split between pages keeps a full line at the
	// bottom of the page. The cell after a column boundary paints the whole
	// line in one piece over its own height (leftSeamReach).
	// A cell that spans rows can meet several cells on its left. It paints
	// its line in one piece only when all those seams agree in width and
	// color; otherwise it would paint one seam's color over the others.
	type seam struct {
		width bag.ScaledPoint
		color string
	}
	leftSeams := map[*TableCell]seam{}
	colorKey := func(c *color.Color) string {
		if c == nil {
			return ""
		}
		return c.PDFStringNonStroking()
	}
	for _, row := range tbl.Rows {
		for _, cell := range row.Cells {
			if len(cell.nextCell) > 0 {
				want := cell.BorderRightWidth
				col := cell.BorderRightColor
				sty := cell.BorderRightStyle
				for _, nc := range cell.nextCell {
					if nc.BorderLeftWidth > want {
						want = nc.BorderLeftWidth
						col = nc.BorderLeftColor
						sty = nc.BorderLeftStyle
					}
				}
				half := want / 2
				cell.calculatedBorderRightWidth = want - half
				cell.BorderRightColor = col
				cell.BorderRightStyle = sty
				for _, nc := range cell.nextCell {
					nc.calculatedBorderLeftWidth = half
					nc.BorderLeftColor = col
					nc.BorderLeftStyle = sty
					s := seam{want, colorKey(col)}
					if prev, seen := leftSeams[nc]; !seen {
						leftSeams[nc] = s
						nc.leftSeamReach = want - half
					} else if prev != s {
						nc.leftSeamReach = 0
					}
				}
			}
			if len(cell.nextRow) > 0 {
				want := cell.BorderBottomWidth
				col := cell.BorderBottomColor
				sty := cell.BorderBottomStyle
				for _, nr := range cell.nextRow {
					if nr.BorderTopWidth > want {
						want = nr.BorderTopWidth
						col = nr.BorderTopColor
						sty = nr.BorderTopStyle
					}
				}
				cell.calculatedBorderBottomWidth = want
				cell.BorderBottomColor = col
				cell.BorderBottomStyle = sty
				for _, nr := range cell.nextRow {
					nr.calculatedBorderTopWidth = 0
				}
			}
		}
	}
}

// BuildTable creates one or more vertical lists to be placed into the PDF.
func (fe *Document) BuildTable(tbl *Table) ([]*node.VList, error) {
	tbl.doc = fe
	var head, tail node.Node
	tbl.analyzeTable()
	// A previous BuildTable call on the same table must not share nodes
	// with this one.
	for _, r := range tbl.Rows {
		for _, c := range r.Cells {
			c.contentCache = nil
			c.prepared = nil
		}
	}
	tbl.columnWidths = make([]bag.ScaledPoint, tbl.nCol)
	tbl.rowHeights = make([]bag.ScaledPoint, tbl.nRow)
	colspans := []span{}
	// In the separated model the spacing sits between the columns and at
	// both edges, so the columns share what is left of the width. The
	// spacing comes back when the rows are packed, so MaxWidth is
	// restored on exit for a caller that reads it.
	if spacing := tbl.horizontalSpacingTotal(); spacing > 0 {
		tbl.MaxWidth -= spacing
		defer func() { tbl.MaxWidth += spacing }()
	}
	if tbl.ColSpec == nil {
		colmax := make([]bag.ScaledPoint, tbl.nCol)
		colmin := make([]bag.ScaledPoint, tbl.nCol)
		for _, r := range tbl.Rows {
			rowmin, rowmax, colspan, err := r.calculateWidths()
			if err != nil {
				return nil, err
			}
			colspans = append(colspans, colspan...)
			for i, max := range rowmax {
				if m := colmax[i]; max > m {
					colmax[i] = max
				}
			}
			for i, min := range rowmin {
				if m := colmin[i]; min > m {
					colmin[i] = min
				}
			}
		}

		// handle colspan
		for _, cs := range colspans {
			sumWd := bag.ScaledPoint(0)
			for i := cs.start; i <= cs.end; i++ {
				sumWd += colmax[i]
			}
			if cs.size > sumWd {
				stretch := (cs.size - sumWd) / bag.ScaledPoint(cs.end-cs.start+1)
				for r := cs.start; r <= cs.end; r++ {
					colmax[r] += stretch
				}
			}
			// Propagate the colspan cell's min width to the inner
			// columns the same way: a colspan cell may sit over
			// columns whose individual colmin is 0 (no non-colspan
			// cell ever touched them), and the table's shrink pass
			// later divides by colmin, which would blow up at 0.
			sumMin := bag.ScaledPoint(0)
			for i := cs.start; i <= cs.end; i++ {
				sumMin += colmin[i]
			}
			if cs.minSize > sumMin {
				stretch := (cs.minSize - sumMin) / bag.ScaledPoint(cs.end-cs.start+1)
				for r := cs.start; r <= cs.end; r++ {
					colmin[r] += stretch
				}
			}
		}

		// CSS 2.1 §17.5.2.2: a cell's specified width raises the
		// containing column's minimum and maximum content width. Applying
		// it to both means a column asked for 50% keeps that share even
		// when its content is narrow (colmax alone would let the shrink
		// pass below squeeze it back to the text, since colmin is the
		// shrink floor). Cells spanning several columns carry no
		// unambiguous per-column width and are skipped.
		colspec := make([]bag.ScaledPoint, tbl.nCol)
		sumSpec := bag.ScaledPoint(0)
		for _, r := range tbl.Rows {
			for _, cell := range r.Cells {
				if cell.ExtraColspan != 0 || cell.SpecifiedWidth <= 0 {
					continue
				}
				// colStart was resolved by analyzeTable and already
				// accounts for cells carried over by a rowspan above.
				col := cell.colStart
				if col < 0 || col >= tbl.nCol {
					continue
				}
				if cell.SpecifiedWidth > colspec[col] {
					sumSpec += cell.SpecifiedWidth - colspec[col]
					colspec[col] = cell.SpecifiedWidth
				}
			}
		}
		// Over-constrained tables (widths adding up to more than the table
		// width, e.g. two cells asking for 80% each) are scaled back to
		// fit. Without this the raised minimums become a floor the shrink
		// pass cannot undercut and the table runs off the page.
		if sumSpec > tbl.MaxWidth && sumSpec > 0 {
			r := tbl.MaxWidth.ToPT() / sumSpec.ToPT()
			for i := range colspec {
				colspec[i] = bag.ScaledPointFromFloat(colspec[i].ToPT() * r)
			}
		}
		for i, wd := range colspec {
			if wd > colmax[i] {
				colmax[i] = wd
			}
			if wd > colmin[i] {
				colmin[i] = wd
			}
		}

		sumCols := bag.ScaledPoint(0)
		for _, max := range colmax {
			sumCols += max
		}
		if !tbl.Stretch {
			if sumCols < tbl.MaxWidth {
				tbl.MaxWidth = sumCols
			}
		}
		// adjust the column widths
		if tbl.MaxWidth < sumCols {
			// shrink
			r := tbl.MaxWidth.ToPT() / sumCols.ToPT()
			shrinkTbl := make([]float64, tbl.nCol)

			sumShrinkFactor := 0.0
			excess := bag.ScaledPoint(0)

			for i, colwd := range colmax {
				tbl.columnWidths[i] = bag.ScaledPointFromFloat(colwd.ToPT() * r)
				if a := tbl.columnWidths[i] - colmin[i]; a < 0 {
					excess += a
					tbl.columnWidths[i] = colmin[i]
				} else if a > 0 {
					// Guard against colmin == 0 (would yield +Inf
					// and poison the proportional redistribution
					// below). Treat such a column as fully
					// shrinkable, weighted by its current width.
					if colmin[i] > 0 {
						shrinkTbl[i] = tbl.columnWidths[i].ToPT() / colmin[i].ToPT()
					} else {
						shrinkTbl[i] = tbl.columnWidths[i].ToPT()
					}
					sumShrinkFactor += shrinkTbl[i]
				}
			}
			for i := 0; i < tbl.nCol; i++ {
				if shrinkTbl[i] != 0 {
					tbl.columnWidths[i] += bag.ScaledPointFromFloat(shrinkTbl[i] / sumShrinkFactor * excess.ToPT())
				}
			}
		} else if tbl.MaxWidth == sumCols {
			// equal size
			copy(tbl.columnWidths, colmax)
		} else if tbl.MaxWidth > sumCols {
			// Stretch. The slack goes to the columns that did not declare
			// a width, so a column whose cell specified one keeps it. That
			// is CSS 2.1 §17.5.2.2 and it is what a layout built from
			// fixed-width cells expects. Scaling every column by the same
			// ratio instead widened a declared width along with the rest.
			// Only when no column is auto is the slack shared out by ratio.
			extra := tbl.MaxWidth - sumCols
			autoSum := bag.ScaledPoint(0)
			autoCount := 0
			for i := range colmax {
				if colspec[i] <= 0 {
					autoSum += colmax[i]
					autoCount++
				}
			}
			copy(tbl.columnWidths, colmax)
			switch {
			case autoSum > 0:
				for i := range colmax {
					if colspec[i] <= 0 {
						tbl.columnWidths[i] += bag.ScaledPointFromFloat(colmax[i].ToPT() / autoSum.ToPT() * extra.ToPT())
					}
				}
			case autoCount > 0:
				// Auto columns exist but are all empty; share equally.
				share := extra / bag.ScaledPoint(autoCount)
				for i := range colmax {
					if colspec[i] <= 0 {
						tbl.columnWidths[i] += share
					}
				}
			default:
				r := tbl.MaxWidth.ToPT() / sumCols.ToPT()
				for i, colwd := range colmax {
					tbl.columnWidths[i] = bag.ScaledPointFromFloat(colwd.ToPT() * r)
				}
			}
		}
	} else {
		for _, colspec := range tbl.ColSpec {
			head = node.InsertAfter(head, tail, colspec.ColumnWidth)
			tail = colspec.ColumnWidth
		}
		hl := node.HpackTo(head, tbl.MaxWidth)
		i := 0
		for e := hl.List; e != nil; e = e.Next() {
			if g, ok := e.(*node.Glue); ok {
				tbl.columnWidths[i] = g.Width
			}
			i++
		}
	}
	head = nil
	tail = nil
	// now that the column widths are known, the row heights can be calculated
	err := tbl.Rows.calculateHeights()
	if err != nil {
		return nil, err
	}

	// Build a single row HList with the correct height. In the separated
	// model the vertical spacing below a row is its depth, and the first
	// row also carries the spacing above the table.
	spacingV := bag.ScaledPoint(0)
	if tbl.BorderModel == BorderModelSeparate {
		spacingV = tbl.BorderSpacingVertical
	}
	// A row a rowspan joins to the next is marked, so a page breaker can keep
	// them together: the spanning cell is drawn whole with its first row.
	keepWithNext := make([]bool, len(tbl.Rows))
	for _, row := range tbl.Rows {
		for _, cell := range row.Cells {
			for r := cell.rowStart; r < cell.rowStart+cell.ExtraRowspan && r < len(keepWithNext); r++ {
				keepWithNext[r] = true
			}
		}
	}
	buildRow := func(i int) (*node.HList, error) {
		hl, err := tbl.Rows[i].build()
		if err != nil {
			return nil, err
		}
		hl.Height = tbl.rowHeights[i]
		hl.Depth = spacingV
		if i == 0 {
			hl.Height += spacingV
		}
		if keepWithNext[i] {
			hl.Attributes["_keepWithNext"] = true
		}
		if tbl.splitsInside(i) {
			hl.Attributes["_split"] = tbl.rowSplitter(i, spacingV)
		}
		return hl, nil
	}

	// Pack all rows into a single VList.
	for i := range tbl.Rows {
		hl, err := buildRow(i)
		if err != nil {
			return nil, err
		}
		head = node.InsertAfter(head, tail, hl)
		tail = hl
	}
	vl := node.Vpack(head)
	// The borders, marked by paintBorderLast, are painted when the table
	// is done, over all cell backgrounds.
	vl.Attributes = node.H{"origin": "table", document.PaintLastScope: true}

	// Store header information so the page breaker can repeat headers
	// when splitting the table across pages.
	if tbl.HeaderRows > 0 {
		headerHeight := spacingV
		for i := 0; i < tbl.HeaderRows; i++ {
			headerHeight += tbl.rowHeights[i] + spacingV
		}
		vl.Attributes["_headerCount"] = tbl.HeaderRows
		vl.Attributes["_headerHeight"] = headerHeight
		vl.Attributes["_buildHeaders"] = func() ([]*node.HList, error) {
			var headers []*node.HList
			for i := 0; i < tbl.HeaderRows; i++ {
				hl, err := buildRow(i)
				if err != nil {
					return nil, err
				}
				headers = append(headers, hl)
			}
			return headers, nil
		}
	}

	// Store footer information so the page breaker can repeat footers
	// at the bottom of every page the table spans (HTML <tfoot>
	// semantics, CSS Tables 3 §11.1).
	if tbl.FooterRows > 0 {
		footerHeight := bag.ScaledPoint(0)
		start := len(tbl.Rows) - tbl.FooterRows
		for i := start; i < len(tbl.Rows); i++ {
			footerHeight += tbl.rowHeights[i] + spacingV
		}
		vl.Attributes["_footerCount"] = tbl.FooterRows
		vl.Attributes["_footerHeight"] = footerHeight
		vl.Attributes["_buildFooters"] = func() ([]*node.HList, error) {
			var footers []*node.HList
			for i := start; i < len(tbl.Rows); i++ {
				hl, err := buildRow(i)
				if err != nil {
					return nil, err
				}
				footers = append(footers, hl)
			}
			return footers, nil
		}
	}

	return []*node.VList{vl}, nil
}

// formatBoxElement formats a box element (like ul, ol, div) as a vertical list.
// Box elements contain child elements that should be stacked vertically.
func (fe *Document) formatBoxElement(te *Text, hsize bag.ScaledPoint) (*node.VList, error) {
	var head node.Node
	for _, itm := range te.Items {
		switch t := itm.(type) {
		case *Text:
			// Recursively handle nested box elements or format as paragraph
			if isBox, hasBox := t.Settings[SettingBox]; hasBox && isBox.(bool) {
				childVL, err := fe.formatBoxElement(t, hsize)
				if err != nil {
					return nil, err
				}
				head = node.InsertAfter(head, node.Tail(head), childVL)
			} else {
				// Format as paragraph (this handles li content)
				formatted, _, err := fe.FormatParagraph(t, hsize)
				if err != nil {
					return nil, err
				}
				head = node.InsertAfter(head, node.Tail(head), formatted)
			}
		case string:
			// Format string content as a paragraph
			if strings.TrimSpace(t) != "" {
				textItem := &Text{
					Items:    []any{t},
					Settings: make(TypesettingSettings),
				}
				// Copy parent settings for font, etc.
				for k, v := range te.Settings {
					if k != SettingBox && k != SettingDebug && k != SettingElementID {
						textItem.Settings[k] = v
					}
				}
				formatted, _, err := fe.FormatParagraph(textItem, hsize)
				if err != nil {
					return nil, err
				}
				head = node.InsertAfter(head, node.Tail(head), formatted)
			}
		}
	}
	if head == nil {
		vl := node.NewVList()
		stampElementID(vl, te)
		return vl, nil
	}
	vl := node.Vpack(head)
	vl.Attributes = node.H{"origin": "box element"}
	stampElementID(vl, te)
	return vl, nil
}
