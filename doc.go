// Package galley is a typesetting library that writes PDF: TeX's box and glue
// model, the Knuth-Plass line breaking, hyphenation, OpenType shaping,
// bidirectional text, tables, SVG and math, and tagged PDF for PDF/UA and
// PDF/A. It is a fork of boxes and glue by Patrick Gundlach (see NOTICE.md).
//
// The root package has no code. The library is in its subpackages: backend
// (documents, pages, nodes), frontend (paragraphs, tables, fonts and
// languages), pdf (the PDF writer), svgreader, hyphenation and the copied
// textshape, gofpdi and pdfdisassembler.
package galley
