# galley: parser slice D, blocks and lists

- **Document version:** `0.1.0`
- **Status:** Draft; refines FR-5 of `galley_specification.md` for `pkg/asciidoc/parser`. Tables, callouts, the checklist input syntax of `[ ]` aside, footnotes and math are later slices.

## 1. AST

`ast.BlockNode{Name, Lines, Blocks}` (JSON type `block`), `ast.List` with `ListItem`, `ast.Break` and `ast.Macro`, each with `BlockMeta`.

## 2. Behaviour

- **D-1 Delimited blocks.** A delimiter is a line of one repeated character, at least 4 long (`--` exactly for open): `----` listing, `....` literal, `++++` pass (all verbatim: `Lines`), `====` example, `****` sidebar, `____` quote, `--` open (compound: `Blocks`). The block ends at the same line; an unclosed block runs to the end of the document and is reported. Compound blocks hold blocks, not sections. Nesting is limited to 32.
- **D-2 Styles.** The style of the attribute list decides the name: on a paragraph or a delimited block `source` and `listing` give listing; `literal`; `pass`; `quote` and `verse`; `sidebar`; `example`; `NOTE`, `TIP`, `IMPORTANT`, `WARNING`, `CAUTION` give an admonition (Style kept). A paragraph with a compound style becomes that block holding the paragraph. An open block takes the name of the compound style it carries (`quote`, `sidebar`, `example`, admonition).
- **D-3 Literal paragraph.** A paragraph whose first line starts with a space or a tab, and has no style, is a literal block; the common indent is removed.
- **D-4 Admonition paragraph.** `NOTE: text` (any of the five labels, then a space) is an admonition with the text as its paragraph.
- **D-5 Lists.** Unordered (`*` to `*****`, `-`), ordered (`.` to `.....`, `1.`), description (`term::`, `:::`, `::::`, `;;`). Items are the marker lines; the text continues over the following non-blank lines until a blank line, another marker, an attribute line or a delimiter. A marker not yet in use inside an item starts a nested list in it; a marker of an enclosing list returns to that list. After a blank line the list goes on only if the next line is a marker. A description item has its term(s) and an optional text; the text may be on the next line.
- **D-6 Continuation.** A line `+` attaches the next block to the current item; the block may be delimited, a paragraph or a list.
- **D-7 Breaks.** `'''` (three or more) is a thematic break, `<<<` a page break.
- **D-8 Block macros.** `image::target[attrs]`, `video::`, `audio::`, `toc::[]` make a `Macro`; the attribute list is read as in D-2 into the attributes, the first positional as `alt` for an image.

## 3. Limits (T-03)

Block nesting 32; list nesting is bounded by the 5 marker levels plus mixed kinds, at most 16; blocks in all remain limited by `MaxBlocks`; every loop consumes at least a line.

## 4. Acceptance

- **PD-1** Each of D-1 to D-8 has a test; PD-2 the fuzz target of the parser runs over the new constructs; PD-3 coverage 80% or more.
- **PD-4** `tools/compare` reports, over the Asciidoctor repository and docs sources, how many documents have the same block structure as Asciidoctor.js, and lists the differences.
