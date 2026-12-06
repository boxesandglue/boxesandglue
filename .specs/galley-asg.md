# galley: conformance with the AsciiDoc Language (ASG and TCK)

- **Document version:** `0.1.0`
- **Status:** Draft, for the owner's review.
- **Decision (owner):** the target is the AsciiDoc Language specification, as its Abstract Semantic Graph (ASG) schema and Technology Compatibility Kit (TCK) define it. Where the specification does not say, galley follows Asciidoctor, and each such place is marked as such.
- **Sources:** `asciidoc-lang/asg/schema.json` (draft-01, `https://schemas.asciidoc.org/asg/1-0-0/draft-01`) and the TCK repository `asciidoc-lang/asciidoc-tck` (about 10 tests today, 20 files).

## 1. What is built

1. **Package `pkg/asciidoc/asg`.** `Document(doc *ast.Document) *Node` and `Inlines(in ast.Inlines) []*Node` turn the galley tree into the ASG, with JSON that validates against the schema (`additionalProperties: false` is honoured).
2. **Format `asg`** for `galley document parse --format asg`.
3. **TCK adapter** `galley asg adapt`: reads the TCK envelope (`type` block or inline, `contents`, `path`, `options.attributes`) on standard input, writes the ASG on standard output, exit 0 on success, 1 on failure, 2 on usage.
4. **`tools/tck/run.sh`**: clones the TCK at a pinned commit into a scratch directory, builds galley and runs the TCK with `ASCIIDOC_TCK_ADAPTER`. It is not part of `go test` (it needs Node).
5. **The register `docs/conformance.md`**: one row for each place where galley's tree and the ASG differ or the specification is silent (section 4).

## 2. Mapping rules

- **A-1 Locations.** ASG locations are `[start, end]` with 1-based line and column and an inclusive end column; galley spans are end-exclusive, so the end column is one less. A location is given for every node that has a span. The `file` property is left out for the primary file and set for lines from includes.
- **A-2 Document.** `name: document, type: block`; `attributes` are the document attributes at the end of the header (values are strings; an unset attribute is left out); `header` exists when there is a document title, with `title` as inlines and `authors` for the author line; `blocks` is the body. The document `location` runs from the first to the last line.
- **A-3 Blocks.**
  - Sections: `section` with `level`, `title`, `blocks`; discrete headings: `heading`.
  - Paragraph: `paragraph`, `form: paragraph`, `inlines`.
  - Listing, literal, pass, stem and verse: leaf blocks with `inlines` of one `text` (or `raw` for pass), and `form` `delimited` (with `delimiter`), `indented` or `paragraph`.
  - Admonition, example, sidebar, open and quote: parent blocks with `form: delimited`, `delimiter`, `variant` for admonitions, and `blocks`.
  - Lists: `list` with `variant` `unordered`, `ordered` or `callout`, `marker` and `items` of `listItem` with `marker`, `principal` and `blocks`; `dlist` with `dlistItem` (`terms`, `principal`, `blocks`).
  - Break (`page`, `thematic`) and block macros (`audio`, `video`, `image`, `toc`) with `target`.
  - Common to blocks: `id`, `title`, `reftext`, and `metadata` (`attributes`, `options`, `roles`, `location`) only when not empty.
- **A-4 Inlines.** `text` strings; `span` with `variant` `strong`, `emphasis`, `code` or `mark` and `form` `constrained` or `unconstrained` (galley records it); `ref` with `variant` `link` or `xref` and `target`; `charref` for a character reference; `raw` for a passthrough.
- **A-5 Nothing is invented.** A galley node that the schema has no place for is not written as a made-up name. It is mapped to the closest permitted form and listed in the register (R-xx), or left out and listed.

## 3. Rules about marking

- **M-1** The register has a row for every difference: `ID`, area, what the ASG or specification says (with the link), what Asciidoctor does, what galley does, and a status.
- **M-2** Status is one of `asg` (follows the ASG), `asciidoctor` (the specification is silent or undetermined; Asciidoctor's behaviour is followed), `deviation` (galley differs on purpose, with the reason), `open` (not yet done).
- **M-3** A place in the code that follows Asciidoctor for lack of a specification carries the comment `// conformance: R-nn` with the id of its row. A test checks that every id in the code is in the register and the other way round.

## 4. Known differences to register at the start

- **R-01** Superscript, subscript, footnote, index term, image, kbd, btn, menu: no inline name in the schema; mapped to `span` or `text` and the loss recorded (`asciidoctor`: follow Asciidoctor's meaning).
- **R-02** Tables: no block in the schema; galley keeps its own `Table` and the ASG output omits it with a diagnostic (`open`).
- **R-03** The text substitutions (curved quotes, replacements): the specification lists them as inline text; the ASG has `charref`; follow Asciidoctor (`asciidoctor`).
- **R-04** Level-0 sections outside a book: kept at level 0 and reported (`asciidoctor`).
- **R-05** Natural xrefs by title and `file.adoc#id` references: the specification is silent (`asciidoctor`).

## 5. Acceptance

AG-1 every output of the adapter validates against `schema.json` (checked by the TCK's own validator); AG-2 all TCK tests pass (target: the TCK at the pinned commit, with the failing ones, if any, listed in the register as `open`); AG-3 each rule A-1 to A-5 has a Go test with expected JSON written by hand from the schema; AG-4 the register check (M-3) is a test; AG-5 coverage 80% or more on the new code; AG-6 the fuzz targets run the mapping and the JSON stays valid UTF-8.
