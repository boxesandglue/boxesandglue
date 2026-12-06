# galley: parser slice E, tables

- **Document version:** `0.1.0`
- **Status:** Draft; refines FR-5 of `galley_specification.md` for `pkg/asciidoc/parser`.

## 1. AST

`ast.Table{Format, Columns, Header, Body, Footer}` with `Column{Width, Align, VAlign, Style}`, `Row{Cells}` and `Cell{ColSpan, RowSpan, Align, VAlign, Style, Blocks}`, JSON type `table`.

## 2. Behaviour

- **E-1 Delimiters.** `|===` (PSV), `,===` (CSV), `:===` (DSV) and `!===` (PSV, for a table inside an `a` cell); at least 3 `=`; the table ends at the same line. An unclosed table runs to the end and is reported. The `format` attribute (`psv`, `csv`, `dsv`) and `separator` override the defaults.
- **E-2 Columns.** The `cols` attribute lists columns by comma or semicolon: `N*` repeats, a width (`2`, `~` auto), alignment `<` `^` `>`, vertical `.<` `.^` `.>`, a style letter `a e h l m s v d`. Without `cols` the count is that of the first line (PSV), or of the first record (CSV, DSV).
- **E-3 PSV cells.** A cell starts at a separator; text before the first separator is ignored (reported if not blank). Before a separator, white-space then a spec sets the cell: `N+` column span, `.N+` row span, `N.M+` both, `N*` duplicate, alignment, style. `\|` is a literal separator. Cell text is trimmed.
- **E-4 CSV and DSV.** CSV follows RFC 4180 (quotes, `""`, commas and line breaks inside quotes); DSV splits on `:`, `\:` is literal. Each record is a row; blank lines are skipped.
- **E-5 Rows.** Cells fill the columns left to right and wrap to a new row at the column count; a row span reserves its column in the rows below. A row with the wrong count at the end is reported and padded.
- **E-6 Header and footer.** The `header` option makes the first row the header, `footer` the last row the footer; without `header` and `noheader`, a first line followed by a blank line makes the first row the header (PSV).
- **E-7 Cell content.** A cell is blocks: paragraphs split on blank lines; `l` a literal block; `a` the cell text parsed as blocks (lists, blocks, nested tables).
- **E-8 Inline.** Cell text is read as inline text with spans in the source.

## 3. Limits (T-03)

At most 1,000 columns; a duplicate or span count above 1,000 is clamped and reported; at most 1,000,000 cells in the document; `a` cells and nested tables count against the block nesting limit (32).

## 4. Acceptance

- **PE-1** Each of E-1 to E-8 has a test; PE-2 the parser fuzz target covers tables; PE-3 the comparison with Asciidoctor.js (`tools/compare`) reports the same column and row counts for the tables of the corpus, apart from the documented differences; PE-4 coverage 80% or more.
