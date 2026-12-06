# Conformance register

galley follows the AsciiDoc Language specification: its Abstract Semantic Graph (ASG) schema and the Technology Compatibility Kit (TCK). Where the specification says nothing, galley follows Asciidoctor, and every such place is a row here. The places in the code carry the comment `conformance: R-nn`; a test checks that the code and this table name the same rows.

Status: `asg` follows the ASG; `asciidoctor` the specification is silent and Asciidoctor's behaviour is followed; `deviation` galley differs on purpose; `open` not done yet.

| ID | Area | Specification | Asciidoctor | galley | Status |
| :--- | :--- | :--- | :--- | :--- | :--- |
| R-01 | Inlines with no name in the ASG: superscript, subscript, footnote, anchor, image, index term, kbd, btn, menu | The inline names are `span` (strong, emphasis, code, mark), `ref` (link, xref) and the literals `text`, `charref`, `raw`. | Has all of them. | The tree keeps them; the ASG output writes the text of superscript, subscript, visible index terms and the user interface macros as `text`, and leaves out anchors, footnotes and images with a note (`asg.omitted`). | open |
| R-02 | Tables | The ASG has no table block yet. | Has tables. | The tree keeps them; the ASG output leaves them out with a note. | open |
| R-03 | Curved quotes and the replacements `(C)`, `...`, `->` and the like | Not described as ASG nodes (`charref` is the closest). | Replaces them with the characters. | Replaces them with the characters; the ASG gets `text`. | asciidoctor |
| R-04 | A level-0 section outside a book | Not defined. | Keeps level 0 and logs an error. | Keeps level 0 and reports `section.level0`. | asciidoctor |
| R-05 | Xref to a section title (`<<Some Title>>`), `file.adoc#id` references, the text of an xref | The ASG has `ref` with a target only. | Resolves by id, then by title; fills in the text. | The resolver does the same; the ASG output keeps the target as written. | asciidoctor |
| R-06 | A styled paragraph that makes a parent block (`NOTE: text`, `[sidebar]` on a paragraph) | The parent blocks have `form: delimited` and a `delimiter`. | Has no delimiter for them. | The ASG output has `form: delimited` and an empty `delimiter`. | open |
