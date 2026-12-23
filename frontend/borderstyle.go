package frontend

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/color"
	"github.com/boxesandglue/boxesandglue/frontend/pdfdraw"
)

// Stroked reports whether a border of style s is drawn as a stroke of dashes
// or dots, not as a filled area. The zero value BorderStyleNone and
// BorderStyleSolid are filled.
func (s BorderStyle) Stroked() bool {
	return s == BorderStyleDashed || s == BorderStyleDotted
}

// pdfNum formats a length in points for a PDF content stream.
func pdfNum(f float64) string {
	return strconv.FormatFloat(math.Round(f*1000)/1000, 'f', -1, 64)
}

// StrokeBorder returns the PDF instructions that draw a border of style along
// the line from (x1, y1) to (x2, y2), the middle of the border, wd wide in
// col. A dashed border has dashes three times as long as wide with gaps as
// long; a dotted one has round dots wd across, one wd apart. The pattern is
// stretched or squeezed a little so that the line starts and ends with a dash
// or a dot, as browsers draw it. For a style that is not stroked the result
// is empty. The instructions are wrapped in q and Q.
func StrokeBorder(style BorderStyle, col color.Color, wd, x1, y1, x2, y2 bag.ScaledPoint) string {
	if !style.Stroked() || wd <= 0 {
		return ""
	}
	w := wd.ToPT()
	dx, dy := (x2 - x1).ToPT(), (y2 - y1).ToPT()
	length := math.Hypot(dx, dy)
	if length <= 0 {
		return ""
	}
	ux, uy := dx/length, dy/length
	sx, sy := x1.ToPT(), y1.ToPT()
	ex, ey := x2.ToPT(), y2.ToPT()
	pd := pdfdraw.New().Save().ColorStroking(col).LineWidth(wd)
	var dash string
	switch style {
	case BorderStyleDashed:
		// n dashes and n-1 gaps of the ratio 1:1 fill the line.
		n := max(1, math.Round((length+3*w)/(6*w)))
		if n > 1 {
			d := length / (2*n - 1)
			dash = fmt.Sprintf("[%s %s] 0 d", pdfNum(d), pdfNum(d))
		}
		pd = pd.Literal("0 J")
	case BorderStyleDotted:
		// The centres of the dots run from half a width inside one end to
		// half a width inside the other, about two widths apart.
		inner := length - w
		sx, sy = sx+ux*w/2, sy+uy*w/2
		ex, ey = ex-ux*w/2, ey-uy*w/2
		if inner <= 0 {
			ex, ey = sx, sy
			inner = 0
		}
		gaps := max(1, math.Round(inner/(2*w)))
		// Rounded down, or the last dot can fall just past the end of
		// the line and is not drawn.
		dash = fmt.Sprintf("[0 %s] 0 d", pdfNum(math.Floor(inner/gaps*1000)/1000))
		if inner == 0 {
			dash = "[] 0 d"
		}
		pd = pd.Literal("1 J")
	}
	if dash != "" {
		pd = pd.Literal(dash)
	}
	var sb strings.Builder
	sb.WriteString(pd.String())
	fmt.Fprintf(&sb, " %s %s m %s %s l S Q", pdfNum(sx), pdfNum(sy), pdfNum(ex), pdfNum(ey))
	return sb.String()
}
