package mathml

import "testing"

// FuzzRender: MathML comes from the document author. Any input must give an
// error or a list, never a panic, and must end.
func FuzzRender(f *testing.F) {
	fnt := loadMathFont(f)
	for _, s := range []string{
		`<math><mi>x</mi><mo>=</mo><mfrac><mn>1</mn><mn>2</mn></mfrac></math>`,
		`<math display="block"><msqrt><mrow><msup><mi>a</mi><mn>2</mn></msup><mo>+</mo><msub><mi>b</mi><mi>i</mi></msub></mrow></msqrt></math>`,
		`<math><munderover><mo>∑</mo><mrow><mi>i</mi><mo>=</mo><mn>0</mn></mrow><mi>n</mi></munderover></math>`,
		`<math><mtable><mtr><mtd><mn>1</mn></mtd><mtd><mn>2</mn></mtd></mtr></mtable></math>`,
		`<math><mfrac><mi>a</mi></mfrac></math>`,
		`<math><mo stretchy="true" minsize="1e9">(</mo></math>`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, src []byte) {
		_, _ = Render(src, fnt)
		_ = AltText(src)
	})
}
