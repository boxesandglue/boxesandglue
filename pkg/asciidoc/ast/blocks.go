package ast

// BlockNode is a delimited or styled block. Name is one of "listing", "literal",
// "pass" (their text is in Lines) and "example", "sidebar", "quote", "verse",
// "open" (also abstract and partintro, as the Style), "admonition" (their content is in Blocks). An admonition's Style is
// NOTE, TIP, IMPORTANT, WARNING or CAUTION.
type BlockNode struct {
	Span Span `json:"span"`
	BlockMeta
	Name string `json:"name"`
	// Form is "delimited" (Delimiter is the delimiter line), "paragraph" (a
	// styled paragraph) or "indented" (a literal paragraph).
	Form      string `json:"form,omitempty"`
	Delimiter string `json:"delimiter,omitempty"`
	Lines     string `json:"lines,omitempty"`
	Blocks    Blocks `json:"blocks,omitempty"`
	// Simple says the block came from a styled paragraph ("NOTE: text",
	// "[quote]" and a paragraph): Blocks holds that one paragraph, not parsed
	// content between delimiters.
	Simple bool `json:"simple,omitempty"`
}

// List is a list. Variant is "unordered", "ordered" or "description"; Marker
// is the marker that makes it ("*", "**", "-", ".", "..", "::").
type List struct {
	Span Span `json:"span"`
	BlockMeta
	Variant string      `json:"variant"`
	Marker  string      `json:"marker"`
	Items   []*ListItem `json:"items"`
}

// ListItem is an item of a list: the terms of a description item, and the
// blocks of the item, of which the first is the principal text.
type ListItem struct {
	Span    Span      `json:"span"`
	Terms   []Inlines `json:"terms,omitempty"`
	Checked *bool     `json:"checked,omitempty"`
	Blocks  Blocks    `json:"blocks,omitempty"`
}

// Break is a thematic break (Variant "thematic") or a page break ("page").
type Break struct {
	Span Span `json:"span"`
	BlockMeta
	Variant string `json:"variant"`
}

// Macro is a block macro: image, video, audio or toc.
type Macro struct {
	Span Span `json:"span"`
	BlockMeta
	Name   string `json:"name"`
	Target string `json:"target,omitempty"`
}

func (n *BlockNode) Kind() string { return "block" }
func (n *List) Kind() string      { return "list" }
func (n *Break) Kind() string     { return "break" }
func (n *Macro) Kind() string     { return "macro" }

func (n *BlockNode) Pos() Span { return n.Span }
func (n *List) Pos() Span      { return n.Span }
func (n *Break) Pos() Span     { return n.Span }
func (n *Macro) Pos() Span     { return n.Span }

func (*BlockNode) block() {}
func (*List) block()      {}
func (*Break) block()     {}
func (*Macro) block()     {}

func (n *BlockNode) MarshalJSON() ([]byte, error) { type a BlockNode; return typed(n.Kind(), (*a)(n)) }
func (n *List) MarshalJSON() ([]byte, error)      { type a List; return typed(n.Kind(), (*a)(n)) }
func (n *Break) MarshalJSON() ([]byte, error)     { type a Break; return typed(n.Kind(), (*a)(n)) }
func (n *Macro) MarshalJSON() ([]byte, error)     { type a Macro; return typed(n.Kind(), (*a)(n)) }

// Table is a table. Format is "psv", "csv" or "dsv".
type Table struct {
	Span Span `json:"span"`
	BlockMeta
	Format  string   `json:"format"`
	Columns []Column `json:"columns,omitempty"`
	Header  []*Row   `json:"header,omitempty"`
	Body    []*Row   `json:"body,omitempty"`
	Footer  []*Row   `json:"footer,omitempty"`
}

// Column is the default of the cells of a column. Width is relative, 0 for
// automatic; Align is "left", "center" or "right"; VAlign is "top", "middle"
// or "bottom"; Style is "asciidoc", "emphasis", "header", "literal",
// "monospaced", "strong", "verse" or "" for the default.
type Column struct {
	Width  int    `json:"width,omitempty"`
	Align  string `json:"align,omitempty"`
	VAlign string `json:"valign,omitempty"`
	Style  string `json:"style,omitempty"`
}

// Row is a row of cells.
type Row struct {
	Cells []*Cell `json:"cells"`
}

// Cell is a cell; its content is blocks. A zero span is one.
type Cell struct {
	Span    Span   `json:"span"`
	ColSpan int    `json:"colspan,omitempty"`
	RowSpan int    `json:"rowspan,omitempty"`
	Align   string `json:"align,omitempty"`
	VAlign  string `json:"valign,omitempty"`
	Style   string `json:"style,omitempty"`
	Blocks  Blocks `json:"blocks,omitempty"`
}

func (n *Table) Kind() string { return "table" }
func (n *Table) Pos() Span    { return n.Span }
func (*Table) block()         {}

func (n *Table) MarshalJSON() ([]byte, error) { type a Table; return typed(n.Kind(), (*a)(n)) }
