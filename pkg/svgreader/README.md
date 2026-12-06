[![Explore in Constellation](https://img.shields.io/badge/Explore%20in-Constellation-blue)](https://constellation.speedata.de/#svgreader)

# svgreader

A pure Go SVG-to-PDF renderer. Parses SVG documents and produces PDF content streams — no external tools (like Inkscape or librsvg) needed.

svgreader is used in [boxes and glue](https://github.com/dihedron/galley) for embedding SVG graphics in PDF documents.

## Features

- **Basic shapes**: `<rect>`, `<circle>`, `<ellipse>`, `<line>`, `<polyline>`, `<polygon>` (including rounded corners)
- **Paths**: All SVG path commands (M, L, H, V, C, S, Q, T, A, Z), with arc-to-cubic conversion
- **Groups**: `<g>` with style inheritance
- **Transforms**: `translate()`, `rotate()`, `scale()`, `matrix()`, `skewX()`, `skewY()`
- **Styling**: on the `<svg>` element and below, `fill`, `stroke`, `stroke-width`, `stroke-linecap`, `stroke-linejoin`, `fill-rule`, `opacity`, `fill-opacity`, `stroke-opacity`, `stop-opacity`; inline CSS via the `style` attribute and rules in `<style>` elements with element, `.class` and `#id` selectors (no combinators, attribute selectors or pseudo-classes)
- **Gradients**: `<linearGradient>` and `<radialGradient>` as a fill, in `objectBoundingBox` and `userSpaceOnUse` units, with `gradientTransform`; not yet on strokes and text, and without `spreadMethod` and `href`
- **Colors**: Hex (`#rgb`, `#rgba`, `#rrggbb`, `#rrggbbaa`), `rgb()`, `rgba()`, `hsl()` and `hsla()` functions, 148 named CSS colors, and the colors of the host document through `RenderOptions.ResolveColor`. A value that cannot be read counts as not given and writes a warning, as in a browser
- **currentColor**: in `fill` and `stroke` it is the `color` property, set in the drawing or by the host through `RenderOptions.CurrentColor` (the CSS color of an inline svg in HTML, so an icon takes the color of the text). As in CSS the keyword is inherited, not the color. Gradient stops do not follow it
- **Text**: `<text>` elements via a pluggable `TextRenderer` interface for external font shaping
- **Aspect ratio**: Automatic scaling from viewBox to output size, with aspect-ratio preservation
- **Units**: as in a browser a user unit is a CSS pixel, `PointsPerUserUnit` (0.75) points. Lengths take `px`, `pt`, `pc`, `in`, `cm`, `mm` and `Q`, on the `<svg>` element and inside the drawing, also `stroke-width`. A percentage inside the drawing refers to the viewBox

## Installation

```bash
go get github.com/dihedron/galley/pkg/svgreader
```

## Example

```go
package main

import (
    "fmt"
    "strings"

    "github.com/dihedron/galley/pkg/svgreader"
)

const mySVG = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 200 100">
  <rect x="10" y="10" width="180" height="80" rx="8"
        fill="#eef" stroke="#336" stroke-width="2"/>
  <circle cx="100" cy="50" r="30" fill="none" stroke="red"/>
</svg>`

func main() {
    doc, err := svgreader.Parse(strings.NewReader(mySVG))
    if err != nil {
        panic(err)
    }

    fmt.Printf("SVG size: %.0f x %.0f\n", doc.Width, doc.Height)

    stream := doc.RenderPDF(svgreader.RenderOptions{
        Width:  200,
        Height: 100,
    })
    fmt.Println(stream)
}
```

### Using with boxes and glue

When used inside [boxes and glue](https://github.com/dihedron/galley), SVG nodes integrate directly into the page layout:

```go
svgDoc, _ := svgreader.Parse(file)
svgNode := f.Doc.CreateSVGNodeFromDocument(svgDoc, bag.MustSP("80mm"), 0)
p.OutputAt(bag.MustSP("2cm"), bag.MustSP("26cm"), node.Vpack(svgNode))
```

For SVGs with `<text>` elements, pass an `SVGTextRenderer` to enable HarfBuzz-based font shaping:

```go
tr := frontend.NewSVGTextRenderer(f)
tr.DefaultFamily = myFontFamily
svgNode := f.Doc.CreateSVGNodeFromDocument(svgDoc, bag.MustSP("80mm"), 0, tr)
```

## Documentation

- [SVG graphics (Go API)](https://boxesandglue.dev/goapi/frontend/svg/) — Using svgreader from Go
- [SVG graphics (glu)](https://boxesandglue.dev/glu/frontend/#svgdocument) — Using svgreader from glu's Lua API

## Text rendering

SVG `<text>` elements require a `TextRenderer` implementation to produce PDF text operators. Without one, text elements are silently skipped.

```go
type TextRenderer interface {
    RenderText(text string, x, y, fontSize float64,
        fontFamily, fontWeight, fontStyle string,
        fill Color) string
}
```

The `RenderText` method receives position, font properties, and fill color. It returns PDF operators (e.g. `BT ... ET`) that are inserted into the content stream.

## Package structure

```
svg.go        SVG parser (Document, Element types, Parse)
pathdata.go   SVG path data parser (M, L, C, A, ... commands)
render.go     PDF content stream renderer
color.go      SVG color parser (hex, rgb(), hsl(), named colors)
transform.go  SVG transform parser and matrix math
```

## Ecosystem

svgreader is part of a broader ecosystem of PDF, typesetting and publishing technologies.

**[Explore the constellation →](https://constellation.speedata.de/#svgreader)**

## License

Modified BSD License — see [License.md](License.md)
