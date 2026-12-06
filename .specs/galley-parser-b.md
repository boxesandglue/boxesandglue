# galley: parser slice B, paragraphs and sections

- **Document version:** `0.1.0`
- **Status:** Draft; refines FR-5 and §7 of `galley_specification.md`. Packages `pkg/asciidoc/parser`, `internal/command/document`.

## 1. Scope

Header, attribute entries, sections, paragraphs, comments, block titles, block anchors and a basic attribute list. Inline text stays plain (`ast.Text`); the inline parser is slice C. Lists, delimited blocks, tables, literal (indented) paragraphs, `#` section titles and `{attr}` references are later slices; a line of those kinds is read as paragraph text for now.

## 2. API

`parser.Parse(ctx, name string, src []byte, o Options) (*ast.Document, []Diagnostic)`. It always returns a document (maybe partial) and never panics. `Options` carries the preprocessor's `Root`, `Mode`, limits, the initial `Attributes map[string]string` (from `-a`; a name ending in `!` unsets), and `Doctype`. The parser holds the attribute state and gives it to the preprocessor, so a conditional sees the entries before it.

## 3. Behaviour

- **B-1 Header.** Leading blank and comment lines are skipped. A first `= Title` line is the document title. The up to two lines after it that are not entries or blank are the author line and the revision line, kept as the attributes `author` and `revision`. Entries follow until a blank line. `Document.Attributes` is the state at the end of the header.
- **B-2 Entries.** `:name: value`, `:name!:` and `:!name:` set and unset; names are lowercased; the value is trimmed. An entry in the body takes effect for the lines after it. A line that ends in ` \` continues the value on the next line.
- **B-3 Sections.** `== Title` is level 1 up to `======` for level 5; `=` in the body is level 0 and is reported unless `doctype` is `book`. The `leveloffset` attribute is added to the level; a result below 0 or above 5 is reported and clamped. A section holds the blocks up to the next title of its level or lower. A title that skips a level is reported and nested.
- **B-4 IDs.** A section with no `[[id]]` or `[#id]` gets `_` plus its title in lowercase, runs of non-letters and digits turned into `_`, and `_2`, `_3` for a repeat.
- **B-5 Paragraphs.** Consecutive non-blank lines up to a blank line; lines are joined with `\n`; a `//` line inside is dropped. `////` blocks and single `//` lines between blocks are dropped.
- **B-6 Block title and attributes.** `.Title` before a block sets its title. `[[id,reftext]]` sets the ID. `[style#id.role%option,key=value]` sets style, ID, roles, options and attributes; values may be quoted. A metadata line followed by the end of the document is reported.
- **B-7 Spans.** Every node has file, line and column; a paragraph spans its first to its last line.

## 4. Command

- `galley document convert [-b FORMAT] [-o OUT | -D DIR] [-a name[=value]] [-S MODE] [--theme FILE] FILE...`: the default format is `text` until `html5` exists. `-` reads standard input; `-o -` writes standard output. `-o` takes one input. With neither `-o` nor `-D` the output goes beside the input, named after it with the extension of the format; standard input goes to standard output. The conversion commits all or nothing per file (INV-7). Diagnostics go to standard error and do not change the exit code, which is 1 only when a document cannot be read or rendered (FR-31); `document check` will add `--failure-level`.
- `galley document parse [--format ast] FILE`: the tree as indented JSON on standard output.
- Safe mode `-S` is `unsafe`, `safe`, `server` or `secure` (default `safe`: includes stay under the base directory; INV-3). The base directory for includes is the directory of the input file; with standard input it is none.

## 5. Limits and threats

The preprocessor limits apply (T-01, T-03). The parser adds: at most 6 section levels, at most 1,000,000 blocks, an attribute value of at most 64 KiB, a line of at most 1 MiB, and a check of `ctx` between blocks.

## 6. Acceptance

- **PB-1** Each of B-1 to B-7 has a test.
- **PB-2** `document convert` of a sample file gives the expected text, to a file, to a directory, and to standard output.
- **PB-3** A fuzz target for `Parse` runs with no panic and bounded output.
- **PB-4** The package coverage is 80% or more.
