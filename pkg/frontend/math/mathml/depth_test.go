package mathml

import (
	"strings"
	"testing"
)

// Deeply nested MathML must be refused, not recursed into: a Go stack
// overflow is fatal and no recover catches it.
func TestRenderRefusesDeepNesting(t *testing.T) {
	fnt := loadMathFont(t)
	for _, tag := range []string{"mrow", "msqrt", "mfrac"} {
		n := 2_000_000
		src := "<math>" + strings.Repeat("<"+tag+">", n) + "<mi>x</mi>" + strings.Repeat("</"+tag+">", n) + "</math>"
		if _, err := Render([]byte(src), fnt); err == nil {
			t.Errorf("%s nested %d deep: no error", tag, n)
		}
	}
}

func TestRenderAcceptsModerateNesting(t *testing.T) {
	fnt := loadMathFont(t)
	n := 100
	src := "<math>" + strings.Repeat("<mrow>", n) + "<mi>x</mi>" + strings.Repeat("</mrow>", n) + "</math>"
	if _, err := Render([]byte(src), fnt); err != nil {
		t.Errorf("%d nested mrow: %v", n, err)
	}
}
