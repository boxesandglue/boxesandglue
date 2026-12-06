// Package galley is a typesetting library that writes PDF: TeX's box and glue
// model, the Knuth-Plass line breaking, hyphenation, OpenType shaping,
// bidirectional text, tables, SVG and math, and tagged PDF for PDF/UA and
// PDF/A. It is a fork of boxes and glue by Patrick Gundlach (see NOTICE.md).
//
// The root package has no code. The library is in pkg/: asciidoc (the syntax
// tree), render (the renderer interface and renderers), typeset (the
// box-and-glue engine: frontend, flow, document, node, font), text (shaping,
// bidi, hyphenation), pdf (the PDF writer) and svgreader. The private parts
// are in internal/.
package galley
