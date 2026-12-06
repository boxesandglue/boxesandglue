# Math engine test fonts

The font-gated integration tests in this package need an OpenType math font
present at `testdata/latinmodern-math.otf`. The default choice is
**Latin Modern Math** by Bogusław Jackowski, Janusz M. Nowacki & Piotr Strzelczyk
— it is the de-facto reference OT-MATH font and ships with most TeX
distributions.

The font (733,736 bytes, `latinmodern-math.otf` of the CTAN package `lm-math`)
is checked into the repository, with the GUST Font License
(`GUST-FONT-LICENSE.txt`), which allows redistribution: the math tests then
run in CI too, where before they were skipped. It is test data only; it is
not part of the library.

SHA-256: `6075562b771f8b82f0c179e363389684f2dd09de30038269e2628e504bd7be0f`.

## What happens without the font

If the file is missing, the integration tests (`TestSimpleOrdOrd`,
`TestSubscriptShiftDown`, `TestFractionDisplayCascade`, …) call `t.Skip` and report

    math font not available at testdata/latinmodern-math.otf — see testdata/README.md

The pure-logic tests (`TestInterAtomSpace_*`, `TestRewriteBinToOrd_*`,
`TestClassOf_*`) do not need any font and always run.

## Adding a second math font

To exercise the engine against, e.g., STIX Two Math or XITS Math, drop the
`.otf` next to `latinmodern-math.otf` and add a test that calls a
modified `loadMathFont` helper with the appropriate file name. The engine
is font-agnostic — every metric comes from the MATH table — so any
spec-conformant font should produce green tests.
