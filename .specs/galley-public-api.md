# galley: the public API (audit finding 9)

- **Document version:** `0.1.0`
- **Status:** Draft, for the owner's review. Nothing here is built. It follows the audit's finding 9 and the owner's rule that the API may be redesigned, with no compatibility with boxes and glue (`AGENTS.md`, rule 8).
- **Module:** `github.com/dihedron/galley` (BSD-3-Clause; see `NOTICE.md`)

## 1. Why

galley is meant for everyone, not for one tool. Its first user is a tool that turns AsciiDoc into PDF (the working name is open), which needs a page builder the library does not have. Today the library is the upstream's API with a new import path. This document says what the API should be, so that the code is moved to it in steps and each step is tested.

## 2. The API today

Measured on `main` (non-test lines, exported identifiers counted from `go doc`):

| Package | Role | Lines | Exported |
| :--- | :--- | ---: | ---: |
| `frontend` | paragraphs, tables, fonts, colours, languages; the entry point `frontend.New` | 18,595 | about 120 |
| `pkg/typeset/document` | the PDF document, pages, shipout, structure tree; one 4,000-line `document.go` | 9,211 | about 75 |
| `pkg/typeset/node` | the node lists (glyph, glue, hlist, vlist, rule, image, ...) | 8,463 | about 275 |
| `pdf` | the PDF writer, fonts, images | 6,813 | about 84 |
| `svgreader` | SVG parser | 5,094 | about 55 |
| `pkg/text/bidi` | bidirectional text | 4,616 | about 37 |
| `pkg/typeset/frontend/math`, `mathml` | maths layout | 5,381 | about 47 |
| `pkg/typeset/bag`, `color`, `font`, `lang`, `pkg/typeset/frontend/pdfdraw`, `hyphenation` | small | 1,900 | about 70 |

The caller makes a `frontend.Document`, loads fonts, formats a paragraph into a vertical list, and places it on a page (`Page.OutputAt`) by hand. Everything above a vertical list is the caller's work: page breaks, keeps, widows and orphans, footnotes, running heads, floats, the table of contents.

### 2.1 What is wrong with it

1. **No page builder.** The largest missing piece, and the reason a document tool cannot use the library yet.
2. **Two layers with no line between them.** `frontend.Document` has an exported `Doc` field, so a caller reaches into the backend; 275 exported identifiers in `node` are public API by accident.
3. **Mutable exported fields** (`Doc.Title`, `Doc.DefaultLanguage`, `Doc.Format`, ...) that must be set in the right order before the first page.
4. **Package-level state.** `bag.Logger` and `pdf.Logger` are globals; `frontend.AddPatternDir` is a global; two documents in one process share them.
5. **Limits are not the caller's to set.** `pdf.MaxImagePixels`, `svgreader.MaxDepth` and `mathml.MaxDepth` are constants; a service that renders untrusted input wants smaller ones, a print shop larger.
6. **Errors.** Mostly returned, but a few paths log and carry on (a missing glyph, an unknown language, a colour that does not parse), so the caller cannot tell a clean document from a degraded one.
7. **Names.** `backend`/`frontend` say nothing; `bag` is a unit type; `document.PDFDocument` stutters.

## 3. The target shape

Three levels, each importable on its own, and the rule that an upper level never needs a lower one for ordinary work.

```
galley/                  the document level: what most programs import
galley/box               the node lists (today pkg/typeset/node), for programs that build boxes by hand
galley/pdf               the PDF writer (today pdf and pkg/typeset/document's PDF parts)
galley/...               font, bidi, hyphenation, svg, math: each its own package, no cross imports above them
internal/...             everything else
```

### 3.1 The document level (`galley`)

A small set of types; the names are placeholders (OI-1):

- `Document` made by `galley.New(w io.Writer, opts ...Option)`: metadata, language, PDF conformance (`PDFA3b`, `PDFUA1`, `PDFUA2`), limits, logger, pattern directories. No exported fields; options only, checked when the document is made.
- `Fonts`: families, weights, styles, fallback, variations; loaded once, shared by documents.
- Content as values: `Paragraph`, `Table`, `Image`, `Rule`, `Heading`, `List`, `Footnote`, `Math`, `Code`. A content value says what it is; it does not say where it goes.
- `Flow`: the page builder. It takes content, a page template (size, margins, columns, running heads and feet, footnote area) and breaks the flow into pages: keeps, widows and orphans, floats, footnotes, repeated table headers, the table of contents loop (two passes). This is the new work, and the largest.
- `Page` and `Place` for the program that wants exact positions: what `OutputAt` is today.

### 3.2 Rules for every package

1. **No package-level mutable state.** The logger (`*slog.Logger`), pattern directories, limits and font caches belong to the `Document`.
2. **Errors, not logs, for degradation**, with a policy option: `Strict` (the first problem is an error), `Lenient` (the default; problems are collected and returned by `Finish` as `*Problems`, a list the caller can read). A missing glyph, an unknown language and a failed colour are problems.
3. **Limits are options** with safe defaults: image pixels, SVG and MathML depth and elements, input sizes, fonts per document, pages. Every parser of outside data takes them (the audit's findings 2 and 4).
4. **Output is deterministic**: same input, same bytes, but for the creation date, which the caller may fix.
5. **Safe for concurrent use**: documents are independent; shared caches (fonts, parsed patterns) are locked.
6. **No `panic` across the API**, and a `recover` at the boundary of each parser of outside data.
7. **`context.Context`** on the long operations (`Flow.Run`, font loading), so a service can cancel.
8. **Every public function has a test and an example**; the coverage target is 80% (`AGENTS.md`, rule 15).

### 3.3 What goes

- `frontend.Document.Doc` and every exported mutable field of `document.PDFDocument`.
- The hand-written XML node dumps' public entry points (kept as `internal` test helpers).
- `pkg/typeset/bag` as a public package: the scaled point becomes `box.Length` (or stays `bag.ScaledPoint` if the owner prefers; OI-2).
- The two logger globals and `AddPatternDir`.
- Whatever the audit's finding 6 finds unused.

## 4. Steps

Each step is a pull request that builds, passes the tests and leaves the library usable.

1. **Spec review** (this document), the names and the open issues.
2. **Page builder in the existing API**: `Flow` built on `frontend.FormatParagraph` and `Page.OutputAt`, with its own spec and tests (keeps, widows and orphans, footnotes, running heads, repeated table headers). It proves the model before anything is moved.
3. **Options and limits**: logger, limits, pattern directories move into a `Document` option set; globals removed.
4. **Problems policy**: the collected-problems return, `Strict` and `Lenient`.
5. **Move and rename**: packages to their new paths (mechanical, one commit each), `internal` for what is not public, a `doc.go` and an example per package.
6. **Close the exported fields**: the `Document` of step 3 becomes the only way in; `frontend.Document.Doc` goes.
7. **Tag `v0.1.0`**, with the API documented in the Manual (`AGENTS.md`, rule 12).

## 5. Acceptance

- **AC-1** A program of fewer than 60 lines makes a PDF of headings, paragraphs, a table that breaks across three pages with a repeated header, a footnote and a figure, with no import of `box` or `pdf`.
- **AC-2** Two documents made at once in one process with different loggers and limits do not affect one another (a test under `-race`).
- **AC-3** A document with a missing glyph returns a `Problems` list from `Finish` in `Lenient` mode and an error in `Strict` mode.
- **AC-4** A 300,000-element SVG, a 2-million-deep MathML and a 4 GB PNG header each return an error under the default limits, and a program may raise or lower each limit.
- **AC-5** `go doc` lists fewer than 150 exported identifiers in the document level and `box` together.
- **AC-6** The output of the PDF/A-3b and PDF/UA-1 examples validates with veraPDF in CI.

## 6. Open issues

| ID | Question | Proposal |
| :--- | :--- | :--- |
| OI-1 | Names of the types and packages (`Flow`? `Composer`? `Press`?) | the owner chooses; typesetting terms such as `galley`, `forme`, `chase` are free |
| OI-2 | Keep `bag.ScaledPoint` or rename to `box.Length` | rename: it is the type every caller meets first |
| OI-3 | One module or several (`galley`, `galley/svgreader`, `galley/textshape` as modules of their own) | one module until a second user asks; the packages are already independent |
| OI-4 | Should the page builder allow a user-supplied break algorithm? | no for v0.1: fixed Knuth-Plass for lines, a documented greedy-with-keeps for pages |
| OI-5 | PDF/A-2b and 4, PDF 2.0 output beyond UA-2 | after v0.1 |
| OI-6 | The first user (the AsciiDoc tool) drives the page builder's requirements: freeze them from its specification | yes, in step 2 |
