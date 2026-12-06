# Notice

galley began from [boxes and glue](https://github.com/boxesandglue/boxesandglue), a PDF typesetting library in the spirit of TeX's algorithms, written by Patrick Gundlach (speedata), with contributions from Daniel Loader and others. Its line breaking, node model, tables, tagged PDF, PDF/A and PDF/UA support, and much more, are their work, and galley would not exist without it. Thank you.

galley is developed independently of it: it takes no upstream pull requests and keeps no API compatibility. The code that came from boxes and glue is being replaced or rewritten one file at a time; until a file is rewritten, its notices stay, and the upstream history is kept in the git log.

## Origins and licences

The `LICENSE` file says how galley's own work and these contributions are licensed. A copy of each contribution's licence is in `licenses/`; the files beside the code stay as they are.

| Part | Origin | Licence | Where |
| :--- | :--- | :--- | :--- |
| Typesetting library | [boxesandglue/boxesandglue](https://github.com/boxesandglue/boxesandglue), Copyright 2022 Patrick Gundlach, speedata | BSD 3-Clause | `licenses/boxesandglue-BSD-3-Clause.md` |
| PDF writer | [boxesandglue/baseline-pdf](https://github.com/boxesandglue/baseline-pdf) v1.1.37, same author; its PNG decoder is adapted from [gopdf](https://github.com/signintech/gopdf) (MIT) | Modified BSD | `pkg/pdf/License.md`, `pkg/pdf/pngdec.go` |
| SVG reader | [boxesandglue/svgreader](https://github.com/boxesandglue/svgreader) v0.0.10, same author | Modified BSD | `pkg/svgreader/License.md` |
| Bidirectional text | Adapted from the Go project's `golang.org/x/text/unicode/bidi`, Copyright 2009 The Go Authors | BSD-3-Clause | `pkg/text/bidi/LICENSE` |
| Hyphenation engine | Copied from [speedata/hyphenation](https://github.com/speedata/hyphenation) v1.0.5 (Patrick Gundlach), then changed to match single-letter patterns | CC0 | `pkg/text/hyphenation/LICENCE.md` |
| Text shaping | [boxesandglue/textshape](https://github.com/boxesandglue/textshape) v0.0.23, Copyright 2026 Patrick Gundlach; a Go port of [HarfBuzz](https://github.com/harfbuzz/harfbuzz) (see `pkg/text/textshape/README.md`). The command line programs were left out | MIT | `pkg/text/textshape/LICENSE` |
| PDF import | [boxesandglue/gofpdi](https://github.com/boxesandglue/gofpdi) v1.0.26, Copyright 2019-2020 David Barnes | MIT | `internal/gofpdi/LICENSE` |
| PDF reader | [speedata/pdfdisassembler](https://github.com/speedata/pdfdisassembler) v0.0.9, Copyright 2026 Patrick Gundlach. The command line programs and examples were left out | MIT | `internal/pdfdisassembler/LICENSE` |
| Latin Modern Math (test data only) | [lm-math](https://ctan.org/pkg/lm-math), by B. Jackowski, J. M. Nowacki, P. Strzelczyk (GUST e-foundry) | GUST Font License | `pkg/typeset/frontend/math/testdata/GUST-FONT-LICENSE.txt` |
| Fonts of the PDF renderer | [Noto Serif, Noto Sans and Noto Sans Mono](https://github.com/notofonts), Copyright 2022 The Noto Project Authors; 10 files, unchanged, embedded in the program | SIL Open Font License 1.1 | `licenses/Noto-OFL-1.1.txt`, `pkg/render/pdf/fonts/OFL.txt` |
| Hyphenation patterns | TeX [hyph-utf8](https://github.com/hyphenation/tex-hyphen) collection, 46 sets, unchanged; authors and licences differ by language. They are data files, not built into the library | per language | `patterns/LICENSE-<tag>.md`, `patterns/README.md` |

## Dependencies kept outside the repository

General-purpose libraries that other projects use as they are: `github.com/andybalholm/brotli` (MIT) and `github.com/clipperhouse/uax29` (MIT), and, for the command line, `github.com/jessevdk/go-flags` (BSD-3-Clause) and `golang.org/x/sys` (BSD-3-Clause). The Go module cache holds each licence file.
