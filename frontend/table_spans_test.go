package frontend

import (
	"fmt"
	"io"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
)

// tableWithSpans builds a table with a row for each entry of rows, its cells given
// as {colspan, rowspan}.
func tableWithSpans(t *testing.T, model BorderModel, header, footer int, rows [][][2]int) *Table {
	t.Helper()
	fe, err := NewForWriter(io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	tbl := &Table{BorderModel: model, HeaderRows: header, FooterRows: footer, MaxWidth: bag.MustSP("400pt")}
	for _, r := range rows {
		row := &TableRow{}
		for _, c := range r {
			row.Cells = append(row.Cells, &TableCell{
				ExtraColspan: c[0] - 1, ExtraRowspan: c[1] - 1,
				BorderLeftWidth: bag.Factor, BorderRightWidth: bag.Factor,
				BorderTopWidth: bag.Factor, BorderBottomWidth: bag.Factor,
				Contents: []any{fixedBox(bag.MustSP("20pt"), bag.MustSP("10pt"))},
			})
		}
		tbl.Rows = append(tbl.Rows, row)
	}
	if _, err := fe.BuildTable(tbl); err != nil {
		t.Fatal(err)
	}
	return tbl
}

// A rowspan takes columns in the rows below it and ends with its row group,
// and a colspan ends where a cell from above is in the way. These tables used
// to crash BuildTable.
func TestSpans(t *testing.T) {
	one := [2]int{1, 1}
	for _, c := range []struct {
		name           string
		header, footer int
		rows           [][][2]int
		columns        int
		// want has column, columns and rows of every cell.
		want [][3]int
	}{
		{"cells beside a lone rowspan", 0, 0, [][][2]int{{one}, {{1, 3}}, {one}, {one}}, 2,
			[][3]int{{0, 1, 1}, {0, 1, 3}, {1, 1, 1}, {1, 1, 1}}},
		{"wider row below a rowspan", 0, 0, [][][2]int{{{1, 2}, one}, {one, one}}, 3,
			[][3]int{{0, 1, 2}, {1, 1, 1}, {1, 1, 1}, {2, 1, 1}}},
		{"rowspan past the end", 0, 0, [][][2]int{{{1, 5}, one}, {one}}, 2,
			[][3]int{{0, 1, 2}, {1, 1, 1}, {1, 1, 1}}},
		{"rowspan past the header", 1, 0, [][][2]int{{{1, 3}, one}, {one, one}, {one, one}}, 2,
			[][3]int{{0, 1, 1}, {1, 1, 1}, {0, 1, 1}, {1, 1, 1}, {0, 1, 1}, {1, 1, 1}}},
		{"rowspan into the footer", 0, 1, [][][2]int{{one, one}, {{1, 2}, one}, {one, one}}, 2,
			[][3]int{{0, 1, 1}, {1, 1, 1}, {0, 1, 1}, {1, 1, 1}, {0, 1, 1}, {1, 1, 1}}},
		{"colspan beside a rowspan", 0, 0, [][][2]int{{{1, 2}, one, one}, {{3, 1}}}, 4,
			[][3]int{{0, 1, 2}, {1, 1, 1}, {2, 1, 1}, {1, 3, 1}}},
		{"colspan against a rowspan", 0, 0, [][][2]int{{one, {1, 2}, one}, {{3, 1}}}, 3,
			[][3]int{{0, 1, 1}, {1, 1, 2}, {2, 1, 1}, {0, 1, 1}}},
		{"rest of the row beside a rowspan", 0, 0, [][][2]int{{{1, 2}, one, one}, {{9999, 1}}}, 3,
			[][3]int{{0, 1, 2}, {1, 1, 1}, {2, 1, 1}, {1, 2, 1}}},
		{"row without cells", 0, 0, [][][2]int{{{1, 2}, {1, 2}}, {}, {one, one}}, 2,
			[][3]int{{0, 1, 2}, {1, 1, 2}, {0, 1, 1}, {1, 1, 1}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			tbl := tableWithSpans(t, BorderModelCollapse, c.header, c.footer, c.rows)
			if tbl.nCol != c.columns {
				t.Errorf("%d columns, want %d", tbl.nCol, c.columns)
			}
			var got [][3]int
			for _, row := range tbl.Rows {
				for _, cell := range row.Cells {
					got = append(got, [3]int{cell.colStart, cell.ExtraColspan + 1, cell.ExtraRowspan + 1})
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("cells as {column, columns, rows}:\n got %v\nwant %v", got, c.want)
			}
		})
	}
}

// Whatever the spans, every cell has a place of its own in the table.
func TestRandomSpans(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		rows := make([][][2]int, 1+rnd.IntN(5))
		for y := range rows {
			for range rnd.IntN(5) {
				c := [2]int{1, 1}
				if rnd.IntN(3) == 0 {
					c[0] = rnd.IntN(5)
				}
				if rnd.IntN(3) == 0 {
					c[1] = rnd.IntN(7)
				}
				if rnd.IntN(20) == 0 {
					c[0] = 9999
				}
				rows[y] = append(rows[y], c)
			}
		}
		header := rnd.IntN(len(rows) + 1)
		footer := rnd.IntN(len(rows) - header + 1)
		model := BorderModelCollapse
		if rnd.IntN(2) == 0 {
			model = BorderModelSeparate
		}
		name := fmt.Sprintf("%v, %d header and %d footer rows", rows, header, footer)
		func() {
			defer func() {
				if r := recover(); r != nil {
					t.Fatalf("%s: %v", name, r)
				}
			}()
			tbl := tableWithSpans(t, model, header, footer, rows)
			fields := map[*TableCell]int{}
			for _, col := range tbl.cellMatrix {
				for _, p := range col {
					fields[p.cell]++
				}
			}
			for _, row := range tbl.Rows {
				for _, cell := range row.Cells {
					if want := (cell.ExtraColspan + 1) * (cell.ExtraRowspan + 1); fields[cell] != want {
						t.Fatalf("%s: a cell has %d fields, want %d", name, fields[cell], want)
					}
				}
			}
		}()
	}
}
