# galley: the page builder, first slice

- **Status:** Draft, approved to start by the owner on 2026-12-06 (step 2 of `galley-public-api.md`). The package name `flow` is a placeholder (OI-1 there).
- **Scope of the slice:** breaking a sequence of already formatted blocks into pages, with keeps, orphans and widows, spacing and a running head and foot. Footnotes, floats and columns are the next slices (repeated table headers are in, FR-9).

## 1. Model

A **block** is a vertical list the caller has formatted (a paragraph from `frontend.FormatParagraph`, a table row, a figure, a heading), with rules for where it may break. A paragraph is a chain of line boxes (`HList`) with glue between them; a block with no line boxes (an image, a rule) cannot be split.

The builder takes blocks and an **area** (the size of the text area of a page) and returns **placements**: which part of which block goes on which page, at what height. It does not write a PDF; `Ship` does that from the placements. The two steps are apart so that a caller can lay out twice (a table of contents needs the page numbers of what follows it) and inspect the result.

## 2. Rules

- **FR-1** Blocks are placed in order, top down, `SpaceBefore` above and `SpaceAfter` below each. The space before a block at the top of a page, and the space after the last block of a page, are dropped.
- **FR-2** A block that does not fit in the room left is **split** between two line boxes when it has at least `Orphans + Widows` lines (defaults 2 and 2): the first part keeps at least `Orphans` lines on the page, the rest at least `Widows` lines on the next. When no split satisfies both, the block moves whole to the next page.
- **FR-3** `KeepTogether`: the block is never split; it moves whole to the next page when it does not fit.
- **FR-4** `KeepWithNext`: the block is never alone at the bottom of a page. The block and the first lines of the next one that the next block's own rules allow on the page (all of it if unsplittable) must fit together, or the block moves to the next page. A chain of blocks that keep with next is one unit when it fits on a page.
- **FR-5** A unit taller than a whole page is placed at the top of a page and marked `Overflow`; the builder never loops and never drops content.
- **FR-6** `Placement` carries the block index, the tag the caller gave the block (for a table of contents or an index), the page number from 1, the top of the part in the area, the part itself, and whether it continues the block from the page before (`Continued`) or goes on to the next (`Continues`).
- **FR-7** Deterministic: the same input gives the same placements.
- **FR-9** `Repeat`: blocks that share a `*Repeat` form a run (the rows of a table). When the run goes on at the top of a new page, a copy of the header goes first (`Placement.Repeated`), counted in the height used. The header is not repeated for blocks that follow the run, for another run, or when it leaves no room for the first lines of the block. A page with only the header is still the top of the page (a keep rule must not push the block away forever).
- **FR-10** `BreakBefore`: the block starts on a new page unless it is already at the top of one; a header that a run repeats goes on the new page as for any other break.
- **FR-8** `Ship` makes one page per page number, puts each placement at its place, and calls the `Template` for the running head and foot of each page (a function of the page number returning a vertical list or nil).

## 3. Acceptance

Tests in `pkg/typeset/flow/` with synthetic blocks (line boxes of fixed height), one per rule, plus one with real text from `frontend.FormatParagraph` and a PDF check by `pdfcpu`-style reading of the page count.

## 4. Open issues

| ID | Question |
| :--- | :--- |
| OI-1 | Penalties and `\raggedbottom`/vertical stretch: pages end where the content ends. TeX-style vertical glue stretching is not in the slice. |
| OI-2 | Two-pass layout API for the table of contents: the caller runs `Layout` twice with different front matter; a helper later. |
