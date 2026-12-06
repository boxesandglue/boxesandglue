# galley: parser slice C2, inline macros

- **Document version:** `0.1.0`
- **Status:** Draft; extends `galley-inline.md` (FR-6).

## 1. AST (inline nodes)

`Mark`, `Superscript`, `Subscript`, `Link`, `Xref`, `Anchor`, `Image`, `Footnote`, `IndexTerm`, `Passthrough`, `Stem`. `Strong`, `Emphasis`, `Monospace` and `Mark` carry `Roles`. `PlainText` gives the text a reader would see: the content of a link, else its target; nothing for a footnote, an anchor or a hidden index term.

## 2. Behaviour

- **M-1 Mark.** `#text#` (constrained as I-1) and `##text##` give `Mark`. A role list before a quote, `[.role1.role2]*text*` or `[role]#text#`, gives the node its roles; the list must follow a quote mark at once, or it stays text.
- **M-2 Superscript and subscript.** `^text^` and `~text~`: the content has no white space and is not empty.
- **M-3 Links.** A URL with the scheme `http`, `https`, `ftp`, `irc`, `file` or `mailto` is a link to itself; trailing `. , ; : ! ? ) ' "` are not part of it; with `[text]` right after it, the text is parsed as inline text. `link:target[text]` and `mailto:address[text]` are the explicit forms; `^` at the end of the text sets `window=_blank`. An email address in text is a `mailto:` link. A URL must start the text or follow a character that is not a letter, digit or `_`.
- **M-4 Xref.** `<<id>>`, `<<id,text>>`, `xref:target[text]`. The target is kept as written (`id`, `file.adoc#id`).
- **M-5 Anchor.** `[[id]]`, `[[id,reftext]]` and `anchor:id[reftext]`.
- **M-6 Image.** `image:target[alt,width,height,key=value]`; the colon is single (`image::` is the block macro).
- **M-7 Footnote.** `footnote:[text]`, `footnote:id[text]`, `footnoteref:id[text]` and `footnote:id[]` (a reference); the text is parsed as inline text.
- **M-8 Index terms.** `((term))` is visible, `(((a,b,c)))` is hidden and gives the terms of the path; `indexterm:[a,b,c]` is hidden and `indexterm2:[term]` visible.
- **M-9 Passthroughs.** `+++text+++` and `$$text$$` give raw text; `pass:subs[text]` gives raw text with the given subs kept as an attribute. `stem:[x]`, `latexmath:[x]` and `asciimath:[x]` give `Stem`. None of them is read as markup, reference or replacement.
- **M-10 Replacements.** ` -- ` between spaces becomes a thin space, an em dash and a thin space; `--` between two letters or digits an em dash and a zero-width space.
- **M-11 Built-in attributes.** `{empty}`, `{sp}`, `{nbsp}`, `{zwsp}`, `{wj}`, `{apos}`, `{quot}`, `{lsquo}`, `{rsquo}`, `{ldquo}`, `{rdquo}`, `{deg}`, `{plus}`, `{brvbar}`, `{vbar}`, `{amp}`, `{lt}`, `{gt}`, `{startsb}`, `{endsb}`, `{caret}`, `{asterisk}`, `{tilde}`, `{backslash}`, `{two-colons}`, `{two-semicolons}`, `{cpp}`, `{pp}` are defined unless the document sets them.
- **M-12 Escapes.** A backslash before a macro name and its colon, a URL scheme, `<<`, `[[`, `((`, `^`, `~` or `#` is dropped and the construct is literal.
- **M-13 Bounds.** Macro bodies end at the first `]` that no backslash escapes; every search is charged to the work limit (I-10); nested macros share the nesting limit (I-3).

## 3. Not in this slice

`kbd:`, `btn:`, `menu:` (they need the `experimental` attribute), counters, `pass` macros with substitution of the text, auto-numbering of footnotes (the renderer numbers them), and the resolution of xrefs (the resolver slice).

## 4. Acceptance

PC2-1 each of M-1 to M-13 has a test; PC2-2 the fuzz target covers the macros and the tree keeps its JSON round trip; PC2-3 1 MiB of unmatched macro openers parses in under a second; PC2-4 coverage 80% or more; PC2-5 the comparison with Asciidoctor.js reports a higher text agreement.
