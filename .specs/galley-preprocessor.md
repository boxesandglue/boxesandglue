# galley: the preprocessor (slice A)

- **Document version:** `0.1.0`
- **Status:** Draft; refines FR-3 of `galley_specification.md`. Package `internal/preprocessor`.

## 1. Contract

`New(name string, src []byte, opts Options) *Reader`. `Reader.Next()` returns the next `Line{Text, File, No}` after directives, or `false` at the end. It is pull-based: the parser asks for a line when it needs one, so an attribute entry consumed earlier already affects an `ifdef` further on (FR-3). `Reader.Diagnostics()` returns the problems found (`Diagnostic{File, Line, Code, Message}`); the reader never panics and never returns an error from `Next`.

`Options`: `Attrs` (`Get(name) (string, bool)`, the parser's attribute state), `Root *os.Root` (the only way files are opened, INV-3), `Mode` (`Unsafe`, `Safe`, `Server`, `Secure`), `SkipFrontMatter`, and limits (zero value means the default).

## 2. Behaviour

- **P-1 Normalisation.** A leading BOM is dropped; `\r\n`, `\n` and a lone `\r` end a line; trailing white space is removed from each line.
- **P-2 Front matter.** With `SkipFrontMatter`, a first line `---` up to the next `---` is dropped (an unterminated one is kept and reported).
- **P-3 Conditionals.** `ifdef::a,b[]` (any), `ifdef::a+b[]` (all), `ifndef`, the single-line form `ifdef::a[text]`, `ifeval::[lhs op rhs]` with `== != < > <= >=`, and `endif::[]` or `endif::a[]`. Operands are `{attr}` references, quoted strings, numbers, `true`/`false`. Lines in a false branch are not returned and their directives are not evaluated, except the nesting count. A stray `endif`, an `endif` naming another attribute, and an unterminated conditional are diagnostics.
- **P-4 Escape.** A directive with a leading backslash is returned as text without the backslash.
- **P-5 Include.** `include::target[attrs]` is replaced by the lines of the target, resolved against the directory of the including file, opened through `Root`. Attributes: `lines` (`1..3;5;7..-1`), `tag`/`tags` (names, `*`, `**`, `!name`), `leveloffset` (`+n`, `-n`, `n`), `indent`, `opts=optional`. With a `tags` selection the tag directive lines never appear. A missing or refused file is a diagnostic, and the line `Unresolved directive in FILE - include::...` is returned in its place, as Asciidoctor does (nothing, and no diagnostic, with `optional` for a missing file).
- **P-6 Leveloffset.** An include with `leveloffset` returns the line `:leveloffset: V` before its content and `:leveloffset: P` after it, where `P` is the value of the attribute when the include was met (`:leveloffset!:` if unset).
- **P-7 Safe modes.** `Secure`: an include becomes the line `link:target[]`. `Server` and `Safe`: the include is read only through `Root`. `Unsafe`: as `Safe`; the caller chooses a `Root` that is wide. A URI target is refused (INV-5). An absolute target is refused.
- **P-8 Origin.** Every line carries the file and line number it came from; for a synthetic line, those of the directive.

## 3. Limits and threats (T-01, T-03)

| Limit | Default | On excess |
| :--- | ---: | :--- |
| include depth | 64 | the include is refused |
| includes in all | 1024 | refused |
| the same file open twice (cycle) | never | refused |
| bytes of one included file | 8 MiB | refused |
| bytes of all included files | 64 MiB | refused |
| lines returned | 4,000,000 | the reader stops |
| conditional nesting | 128 | the reader stops |

Files are opened only with `Root.Open`: a `..` or a symbolic link that leaves the root fails. No other API opens files.

## 4. Acceptance

- **PP-1** Each behaviour P-1 to P-8 has a test with the expected lines.
- **PP-2** An include cycle, a chain deeper than the limit and a billion-line include terminate with a diagnostic (INV-2).
- **PP-3** `../` and a symbolic link out of the root are refused (INV-3).
- **PP-4** A fuzz target feeds arbitrary source and directives, with no panic and with the limits holding.
- **PP-5** Coverage of the package is 80% or more.
