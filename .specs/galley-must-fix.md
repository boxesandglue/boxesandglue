# galley: the "must fix" findings of the first audit

Status: approved by the owner on 2026-12-06 (the audit's findings 1 to 3, in that order). Part of the move from the upstream project (boxes and glue) to galley.

## 1. Own the code (MF-1)

- The module is `github.com/dihedron/galley`. No import path points to `github.com/boxesandglue/boxesandglue`.
- `baseline-pdf` (the PDF writer) lives in `pdf/` and `svgreader` in `svgreader/`, with their tests, test data and licence files. No import path points to `github.com/boxesandglue/baseline-pdf` or `github.com/boxesandglue/svgreader`.
- `github.com/boxesandglue/textshape` (shaping, 96k lines) and `gofpdi` (PDF import) stay pinned dependencies for now; see OI-1.
- `NOTICE.md` credits the upstream authors and lists every origin and licence. The upstream licence files stay.
- **AC-1** `go build ./... && go test -race ./...` pass; `grep -r boxesandglue/boxesandglue --include=*.go` and the same for `baseline-pdf` and `svgreader` find nothing.

## 2. SVG nesting must not crash the process (MF-2)

Threat: a document author supplies an SVG (image, or colour glyph in a font) with very deep nesting. Go's stack overflow is a fatal error that no `recover` can catch.

- Parsing and rendering MUST bound element depth (256), total element count (100,000) and input size (16 MiB). Beyond a bound, `Parse` returns an error naming the bound.
- Reference chains (`use`, gradients that refer to gradients, patterns, clip paths) MUST be bounded or cycle-checked.
- **AC-2** A document with 300,000 nested `<g>` returns an error. A document with 200 nested `<g>` still renders.
- **AC-3** A `<use>` that refers to itself, and a chain of 10,000 `<use>`, return an error or render, and do not hang or crash.
- **AC-4** A fuzz target for `Parse` and `RenderPDF` exists; its seeds run in `go test`.

## 3. Language tags (MF-3)

- `GetLanguage` and `IsHyphenationSupported` accept BCP 47 tags (`it-IT`, `en-US`, `pt-BR`, `de-AT`, `sr-Latn`) and the underscore form, in any case. They try the full tag, then drop trailing subtags until a pattern set matches.
- An unknown language still returns a language that never hyphenates, without an error (callers keep working), but the message is now logged at `Warn`, not `Debug`.
- **AC-5** `it-IT`, `it_IT`, `IT-it` give the Italian patterns; `en-US` gives `enus`, `en-GB` gives `engb`, bare `en` gives `en`; `de-AT` gives `de`; `xx` gives the no-op hyphenator and `IsHyphenationSupported("xx")` is false.

## 4. Open issues

- **OI-1** Copy `textshape` into the repository too? Decide after the audit's finding 6.
- **OI-2** Should an unknown language be an error in the redesigned API?
