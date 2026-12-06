// Package galley is a typesetting library that writes PDF: TeX's box and glue
// model, the Knuth-Plass line breaking, hyphenation, OpenType shaping,
// bidirectional text, tables, SVG and math, and tagged PDF for PDF/UA and
// PDF/A. It is a fork of boxes and glue by Patrick Gundlach (see NOTICE.md).
//
// The root package has no code. The library is in pkg/: document, node, font,
// frontend (paragraphs, tables, fonts and languages), flow (the page builder),
// pdf (the PDF writer), svgreader, hyphenation, textshape and others. The
// private parts are in internal/.
package galley
