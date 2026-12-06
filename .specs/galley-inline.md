# galley: parser slice C, inline text

- **Document version:** `0.1.0`
- **Status:** Draft; refines FR-6 and FR-7 of `galley_specification.md`. Package `pkg/asciidoc/inline`.

## 1. Scope

Quotes (strong, emphasis, monospace), literal passthroughs, attribute references, a small set of replacements, escapes and the hard line break. Macros (links, xref, images, footnotes, index terms), mark, superscript, subscript, `pass:` macros and `+++` raw passthrough are later slices; their text stays literal for now. Special characters are never escaped in the tree (FR-7).

## 2. API

`inline.New(attrs Attributes, o Options) *Parser`; `(*Parser).Parse(text string, pos func(offset int) ast.Position) (ast.Inlines, []Diagnostic)`. `pos` maps a byte offset of `text` to the position in the source; nil means one line starting at column 1. The parser keeps a running total of attribute expansion across calls. Parse never panics.

The AST gets `LineBreak` (inline).

## 3. Behaviour

- **I-1 Constrained quotes.** `*strong*`, `_emphasis_`, `` `monospace` ``. The opening mark follows the start of the text or a character that is not a letter, digit, `_`, `&`, `;`, `:` or `}`; the character after it is not white space; the closing mark follows a non-space and is followed by a character that is not a letter, digit or `_`.
- **I-2 Unconstrained quotes.** `**strong**`, `__emphasis__`, ``` ``monospace`` ``` anywhere, with any non-empty content.
- **I-3 Nesting.** The content of a quote is parsed again, to a depth of 16; deeper marks are literal (T-03).
- **I-4 Unmatched marks** are literal text.
- **I-5 Passthrough.** `+text+` (constrained, as I-1) and `++text++` give literal text: no quotes, references or replacements inside. A run of three or more `+` is literal.
- **I-6 References.** `{name}` is replaced by the attribute value as plain text (quotes in the value are not read; replacements apply). An undefined reference stays as written. The total expansion is limited to 16 MiB (T-03); beyond it, references stay as written, with one diagnostic.
- **I-7 Replacements.** `(C)` `(R)` `(TM)` become © ® ™; `...` becomes …; `->` `=>` `<-` `<=` become → ⇒ ← ⇐; an apostrophe between two letters or digits becomes ’.
- **I-8 Escape.** A backslash before a quote mark run, `+` run, `{` or the start of a replacement is dropped and the run is literal; a backslash before anything else stays.
- **I-9 Hard break.** A line that ends in a space and `+` ends with a `LineBreak` node; the ` +` and the newline are dropped.
- **I-10 Work limit.** The scan counts the characters it examines; past 200 per input byte plus 100,000 it stops and the rest is literal text, with one diagnostic (T-03: no quadratic input).
- **I-11 Spans.** Every node has the span of its source, marks included; text made by a reference or replacement has the span of what it replaced.

The block parser uses it for paragraphs, section titles, the document title and block titles, with the attribute state at that point.

## 4. Acceptance

- **PC-1** Each of I-1 to I-11 has a test.
- **PC-2** A fuzz target checks no panic, a valid tree (JSON round trip) and that the text of the tree never exceeds the input plus the expansion limit.
- **PC-3** An input of 1 MiB of `*` and `_` marks with no closer parses in under a second.
- **PC-4** Coverage of the package is 80% or more.
