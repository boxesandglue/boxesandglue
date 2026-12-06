# galley: the resolver

- **Document version:** `0.1.0`
- **Status:** Draft; follows `galley-inline-2.md` (xrefs, anchors, footnotes were kept as written).

## 1. Purpose

One pass over a parsed document that links the parts that name one another, so that a renderer needs no lookup of its own. Package `pkg/asciidoc/resolve`, function `Document(doc) []Diagnostic`. It changes the tree in place and runs after `parser.Parse`; the `document` commands call it.

## 2. AST additions

`Xref` gets `Ref` (the id in this document) and `File` (the other document of an inter-document reference). `Footnote` gets `Number`.

## 3. Behaviour

- **R-1 Ids.** The ids of sections, of blocks with an id, and of inline anchors are collected in document order. A second use of an id is reported (`id.duplicate`); the first keeps it.
- **R-2 Internal xrefs.** `<<id>>` and `xref:id[]` (also `#id`) set `Ref` when the id exists. With no text of its own the xref gets the text of its target: the reftext of the anchor or block, else the plain title of the section or block, else `[id]`.
- **R-3 Natural xrefs.** When no id matches, a section whose plain title equals the target is the target (`<<Some Title>>`); the first such section wins.
- **R-4 Inter-document xrefs.** A target with a file part that ends in `.adoc`, `.asciidoc`, `.ad` or `.asc` (`file.adoc`, `file.adoc#id`, `dir/file.adoc#id`) sets `File` (and `Ref` to the fragment, not checked); with no text the text is the fragment, or the file name.
- **R-5 Unresolved.** An xref that matches nothing keeps its target, gets the text `[target]` and is reported (`xref.unresolved`).
- **R-6 Footnotes.** Footnotes are numbered from 1 in document order, those with text first-come. A footnote with an id and no text refers to the earlier footnote with that id and takes its number; if there is none it is reported (`footnote.unresolved`) and has number 0. A repeated id on a footnote with text is reported (`footnote.duplicate`).
- **R-7 Reach.** The pass visits the title, sections, block titles, paragraphs, list terms and items, table cells and the content of every inline that holds inlines. Nesting follows the tree and is bounded by the limits of the parser.

## 4. Acceptance

PR-1 each of R-1 to R-7 has a test; PR-2 coverage 80% or more; PR-3 the tree keeps its JSON round trip; PR-4 `galley document convert` and `parse` report the diagnostics on standard error.
