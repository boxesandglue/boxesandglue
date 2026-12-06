# galley

`galley` is a Go library that typesets documents and writes PDF, in the spirit of TeX's algorithms: boxes, glue and Knuth-Plass line breaking. It has no C dependencies.

> **Early release.** Until 1.0.0, `galley` makes no compatibility promise: the API is being redesigned (see [.specs/galley-public-api.md](.specs/galley-public-api.md)) and may change between releases.

## Why galley?

TeX sets the best text there is, but it is a program with its own language. Most PDF libraries for Go draw text where you tell them. `galley` sets it: it breaks paragraphs into lines, hyphenates, shapes text with OpenType features, lays out tables, maths and SVG, and breaks the flow into pages. It then writes a tagged PDF that conforms to PDF/A and PDF/UA.

TeX packs each unit (glyph, image, heading, ...) in a rectangular box, which can be packed into other boxes. A variable length called "glue" sits between the boxes. That is the model of the library.

## What it does

- **Line breaking** with the TeX algorithm; hyphenation from pattern files (46 languages in `patterns/`).
- **Text shaping** with OpenType features, a Go port of HarfBuzz; bidirectional text; Arabic, Hebrew, Indic and Thai scripts.
- **Tables, images, SVG and maths** (MathML and TeX-like math with OpenType math fonts).
- **Pages**: the `flow` package breaks blocks into pages, with keeps, widows and orphans, and repeated table headers, and ships them with running heads and feet.
- **PDF**: PDF/A, PDF/UA, tagged PDF, colour profiles, embedded files, import of existing PDF pages.
- **Safe on untrusted input**: limits on image size, SVG and MathML depth; the parsers are fuzzed.

## Install

```bash
go get github.com/dihedron/galley
```

Go 1.27 or later.

## Packages

| Package | |
| :-- | :-- |
| `pkg/asciidoc` | The AsciiDoc syntax tree (`ast`) and, to come, the parser. |
| `pkg/render` | The renderer interface, host and registry; `text` today, `html5`, `pdf` and `man` to come. |
| `pkg/typeset` | The box-and-glue typesetting engine: `frontend` (paragraphs, tables, fonts, languages), `flow` (the page builder), `document`, `node`, `font`, `bag`, `color`. |
| `pkg/text` | Text processing: `textshape` (shaping, font tables, subsetting), `bidi`, `hyphenation`, `lang`. |
| `pkg/pdf`, `pkg/svgreader` | The PDF writer and the SVG reader; each usable on its own. |
| `internal/` | PDF import and reading, and other private parts. |

The repository will also hold a publishing command, `galley`, and the HTML and PDF renderers behind one interface; see [.specs/galley-restructure.md](.specs/galley-restructure.md).

The [Go reference](https://pkg.go.dev/github.com/dihedron/galley) lists every type and function.

## Sample code

For a starter here is a simple `main.go` to play with. The result is

<img src="readme-sample.png" alt="typeset text from the frog king" width="200"/>



```go
package main

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/frontend"
)

var (
	str = `In olden times when wishing still helped one, there lived a king whose daughters
	were all beautiful; and the youngest was so beautiful that the sun itself, which
	has seen so much, was astonished whenever it shone in her face.
	Close by the king's castle lay a great dark forest, and under an old lime-tree in the forest
	was a well, and when the day was very warm, the king's child went out into the
	forest and sat down by the side of the cool fountain; and when she was bored she
	took a golden ball, and threw it up on high and caught it; and this ball was her
	favorite plaything.`
)

func typesetSample() error {
	f, err := frontend.New("sample.pdf")
	if err != nil {
		return err
	}

	f.Doc.Title = "The frog king"

	if f.Doc.DefaultLanguage, err = frontend.GetLanguage("en"); err != nil {
		return err
	}

	// Load a font, define a font family, and add this font to the family.
	ff := f.NewFontFamily("text")
	ff.AddMember(
		&frontend.FontSource{Location: "testdata/fonts/CrimsonPro-Regular.ttf"},
		frontend.FontWeight400,
		frontend.FontStyleNormal,
	)

	// Create a recursive data structure for typesetting initialized with the
	// text from the top (but with space normalized).
	para := frontend.NewText()
	para.Items = []any{strings.Join(strings.Fields(str), " ")}

	// Format the text into a paragraph. Some of these settings (font family and
	// font size) can be part of the typesetting element.
	vlist, _, err := f.FormatParagraph(para, bag.MustSP("150pt"),
		frontend.Leading(bag.MustSP("14pt")),
		frontend.FontSize(bag.MustSP("12pt")),
		frontend.Family(ff),
	)
	if err != nil {
		return err
	}

	// Output the text and finish the page and the PDF file.
	p := f.Doc.NewPage()
	p.OutputAt(bag.MustSP("1cm"), bag.MustSP("26cm"), vlist)
	p.Shipout()
	if err = f.Doc.Finish(); err != nil {
		return err
	}
	return nil
}

func main() {
	starttime := time.Now()
	err := typesetSample()
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("finished in ", time.Now().Sub(starttime))
}
```


To get a PDF/UA (universal accessibility) document, insert the following lines before `.OutputAt...` and add `"github.com/dihedron/galley/pkg/typeset/document"` to the import section.

```go
	f.Doc.RootStructureElement = &document.StructureElement{
		Role: "Document",
	}

	para := &document.StructureElement{
		Role:       "P",
		ActualText: str,
	}
	f.Doc.RootStructureElement.AddChild(para)

	vlist.Attributes = node.H{
		"tag": para,
	}
```

## The command

```bash
galley version -v                  # about this build
galley document convert doc.adoc   # header, sections, paragraphs and inline quotes so far: writes doc.txt
galley document convert -o - -a draft doc.adoc   # to standard output, with an attribute
galley document parse doc.adoc     # the syntax tree as JSON
galley renderer list               # the output formats
galley renderer show pdf
galley theme dump -b pdf -o my.yaml   # the default theme: copy it and edit it
galley theme check -b pdf my.yaml     # compile your theme
```

The look of an output format is set by a theme file that you supply: `theme dump` writes the default one, the facsimile to start from, and `theme check` compiles yours and reports its errors with line and column. Only the `text` format is built in so far; HTML and PDF come with the parser ([.specs/galley_specification.md](.specs/galley_specification.md)).

## Build

```bash
make          # lint, then build
make test     # tests with the race detector
make check    # lint and test: run before every commit
make cover    # coverage.txt
make fuzz     # every fuzz target
make help     # list the targets
```

## License

`galley`'s own work is under the [BSD 3-Clause License](LICENSE). It is a derivative of the work of others, first of all [boxes and glue](https://github.com/boxesandglue/boxesandglue) by Patrick Gundlach (speedata), from which it was forked. Their licences are reproduced in [licenses/](licenses), one file per contribution, and apply wherever they are applicable. [NOTICE.md](NOTICE.md) says where each part comes from.

The hyphenation patterns are not part of the library: they are files in [patterns/](patterns), each language with its own `LICENSE-<tag>.md`, and a program names the directory. Some sets are GPL, LGPL or MPL, and one states no licence.

