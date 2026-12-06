# asciidox: PDF library spike (OI-1)

Part of `asciidox_specification.md` (§6.3, OI-1). Status: draft. Spike done 2026-12-06; the owner chose to fork boxesandglue as `galley`.

## 1. Decision context

The PDF renderer will not be asciidox-specific. A general Go PDF typesetting library is forked from an existing project (licence permitting), then changed freely: no upstream pull requests, no API compatibility, its own public API, published for everyone to use. asciidox is its first user. The library lives in its own module and repository; its name is open.

## 2. Candidates

All cloned at depth 1 on 2026-12-06 and read; sizes are non-test Go lines.

| Candidate | Licence | Size | Since | Contributors | Role |
| :--- | :--- | :--- | :--- | :--- | :--- |
| `boxesandglue/boxesandglue` plus `baseline-pdf`, `textshape`, `svgreader`, `gofpdi`, `hyphenation` | BSD-3, MIT, CC0 | 26k hand-written plus 312k generated tables, 3k, 96k, 4k, 1k | 2021 | 385 of 432 commits by one author | Typesetting kernel (TeX algorithms) |
| `gpdf-dev/gpdf` | MIT | 23k | 2026 | 149 of about 224 commits by one author (74 by a bot) | Template-style generator |
| `seehuhn/go-pdf` | BSD-3 | 195k | 2020 | 1868 commits by one author | Low-level PDF toolkit |
| `pdfcpu/pdfcpu` | Apache-2.0 | 153k | | | Manipulation tool; not a base (see earlier analysis) |
| `signintech/gopdf`, `go-pdf/fpdf` | MIT | 130k, 15k | | | Imperative drawing; `fpdf` archived; not examined further |

None uses cgo. All licences permit forking if copyright notices and licence texts are kept; the BSD-3 clause forbids using the authors' names to endorse the fork.

## 3. Findings

### boxesandglue (strongest)

Present in code: TeX line breaking (Knuth-Plass), hyphenation patterns, a HarfBuzz port for shaping and OpenType features, bidi, font subsetting with `ToUnicode`, tables with colspan, rowspan, header and footer rows, and a row splitter for breaking inside a row, a math package (MathML), SVG import, colour profiles, hyperlinks, destinations, outlines (in `baseline-pdf`), tagged PDF, PDF/UA-1 and 2, PDF/A-3b, PDF/X. Its tests pass (`go test ./backend/... ./frontend/...`).

Missing: footnotes, and a page builder. The library builds vertical lists; breaking them into pages, keeps, widows and orphans, floats, running headers and the table-of-contents loop are the caller's job. The table builder returns one vertical list, and repeating the header row on later pages is the caller's work (the list carries attributes for it). Only PDF/A-3b is offered, not 2b or 4.

Risk: one author wrote 89 percent of the commits. After the fork the project owns every line, so the risk becomes the cost of learning about 26k hand-written lines in galley, 100k in satellite modules and a TeX-style node model.

### Hands-on test

A 7-page test program (`scratchpad`, not kept in the repository) used DejaVu fonts, justified and hyphenated paragraphs, a 70-row table with a repeated header and colspan rows across three pages, monospace code lines, an SVG and page numbers, plus our own page builder of about 60 lines.

- Typeset in 50 ms; output 44 KB; `pdfcpu validate` OK; `pdffonts` shows TrueType subsets with `ToUnicode`.
- Output looks right on inspection: justification, hyphenation (`ex-traordinarily`), table borders, repeated header.
- The first attempt overflowed the page because the table's heights are only known after `node.Vpack`; the lesson is that the node model needs study.
- `PDF/A-3b` output has an output intent and XMP; `PDF/UA-1` output has a structure tree root, `MarkInfo` and `Tagged: yes`. These test files did not tag their content, so they say nothing yet about conformance.
- **Not done:** veraPDF validation. The installer download was blocked in this session; it needs the owner's approval to run a downloaded jar. Outlines, hyperlinks, footnotes and colour were not exercised.

### gpdf

A declarative layout generator with PDF/A-1b and 2b, encryption and signatures. No hyphenation, footnotes, bookmarks, structure tree or bidi in the code (searched). Young (since 2026-03). Good for invoices, not a book engine.

### seehuhn/go-pdf

A broad low-level toolkit (fonts including CFF and Type 1, JPEG 2000, encryption, forms, annotations, reading and writing), with no document layout. A possible source for font and structure code, not a base.

## 4. Recommendation

1. Fork boxesandglue with its satellite modules into one repository, keeping all notices (`NOTICE` file listing BSD-3, MIT, CC0 origins).
2. Write the missing layer in the new library: a page builder (keeps, widows and orphans, floats, footnotes, running headers), a document model above the node lists, and a small public API that hides them.
3. Keep PDF/A, PDF/UA and PDF/X as they are; validate in CI with veraPDF.
4. gpdf and seehuhn are not forked; seehuhn stays a reference.

## 5. Estimate

My estimate, one person steering an AI agent: usable PDF renderer for asciidox about 6 to 10 weeks, plus 2 to 4 weeks to clean the fork into a documented public API. The range is wide because the node model and the page builder are untested ground.

## 6. Open points

- **OI-8** (closed) The library is `galley`, `github.com/dihedron/galley`, a fork of boxesandglue.
- **OI-9** (closed) veraPDF 1.30.4 is installed in the scratch area. The spike's PDF/A-3b and PDF/UA-1 files pass, but they carry no tagged content, so the UA pass is thin.
- **OI-10** (closed) The hyphenation engine and all 49 pattern sets are in galley; the pattern licences are still to be listed per language.
- **OI-11** Contact the upstream author as a courtesy, even without pull requests?
