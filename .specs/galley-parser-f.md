# galley: parser slice F, leftovers from the comparison

- **Document version:** `0.1.0`
- **Status:** Draft; extends `galley-parser-d.md` and `galley-inline-2.md`.

## 1. Scope

The differences with Asciidoctor.js that the comparison (`tools/compare`) still shows, in the order of how many files they touch. The HTML renderer and the resolver are later slices.

- **F-1 Level-0 headings and the title.** A `=` heading after the header is a level-0 section; outside a book it is reported (`section.level0`) and kept at level 0, as Asciidoctor does. In a book, a level-0 heading with the style `preface`, `colophon`, `dedication`, `appendix`, `glossary`, `bibliography`, `index`, `abstract` or `chapter` is a level-1 section. An anchor or attribute list before the document title belongs to the title.
- **F-2 List items.** An indented paragraph after a blank line belongs to the list item as a literal block (it used to end the list). Further description-list edge cases that the comparison lists are left for a later slice.
- **F-3 Stem blocks.** `[stem]`, `[latexmath]` and `[asciimath]` on a `++++` block, or on a paragraph, give a `BlockNode` named `stem` with the attribute `notation` (`latexmath` or `asciimath`; for `[stem]` the document attribute `stem` decides, `asciimath` by default); the lines are kept as written.
- **F-4 Smart quotes.** `"`text`"` and `'`text`'` give curved double and single quotes; the match follows the constrained rules of `inline`.
- **F-5 Inline `kbd:[]`, `btn:[]`, `menu:name[a > b]`.** Read when the `experimental` attribute is set, into the node `UI` (`Name`, `Items`); otherwise they stay text.
- **F-6 Not in this slice:** the two table shapes where an attribute line ends in a callout marker (`[cols=2*] <.>`).

## 2. Acceptance

PF-1 each item has a test written before the code; PF-2 the comparison reports a higher count of files with the same structure and text, and no file that agreed before disagrees; PF-3 coverage on touched code is 80% or more; PF-4 the fuzz targets still pass.
