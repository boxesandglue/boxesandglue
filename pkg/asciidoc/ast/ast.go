// Package ast is the syntax tree of an AsciiDoc document.
//
// The tree is format-neutral and self-contained: a renderer needs neither the
// source text nor the order in which attributes were set (specification
// FR-10, FR-11). It is plain data, without functions or shared pointers, and
// it round-trips through JSON (FR-12), so it can be inspected, tested with
// golden files and, later, sent to another process.
//
// Special characters are not escaped in the tree; escaping belongs to each
// renderer (FR-7).
package ast

import "strings"

import "fmt"

// MaxDepth is the deepest nesting of nodes Decode accepts.
const MaxDepth = 128

// Position is a place in a source file. Line and Col count from 1.
type Position struct {
	File string `json:"file,omitempty"`
	Line int    `json:"line,omitempty"`
	Col  int    `json:"col,omitempty"`
}

// String returns "file:line:col".
func (p Position) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col) }

// Span is the part of the source a node comes from.
type Span struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Node is a block or an inline.
type Node interface {
	// Kind is the name of the node type, as it appears in JSON.
	Kind() string
	// Pos is where the node comes from in the source.
	Pos() Span
}

// Block is a node that stands on its own lines: a section, a paragraph.
type Block interface {
	Node
	block()
}

// Inline is a node inside the text of a block.
type Inline interface {
	Node
	inline()
}

// Blocks is a sequence of blocks.
type Blocks []Block

// Inlines is a sequence of inline nodes.
type Inlines []Inline

// BlockMeta is what every block can carry (FR-10): the ID, the title, the
// reference text, the style, the roles, the options and the attributes of its
// attribute list.
type BlockMeta struct {
	ID         string            `json:"id,omitempty"`
	Title      Inlines           `json:"title,omitempty"`
	Reftext    string            `json:"reftext,omitempty"`
	Style      string            `json:"style,omitempty"`
	Roles      []string          `json:"roles,omitempty"`
	Options    []string          `json:"options,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// Document is the root of the tree. Attributes are the document attributes at
// the end of the header, as the renderers see them.
type Document struct {
	Span       Span              `json:"span"`
	Title      Inlines           `json:"title,omitempty"`
	Header     Span              `json:"header,omitempty"` // the lines of the header; zero without a title
	Attributes map[string]string `json:"attributes,omitempty"`
	Blocks     Blocks            `json:"blocks,omitempty"`
}

// Section is a titled part of the document. Level 0 is a book part, 1 is
// "==".
type Section struct {
	Span Span `json:"span"`
	BlockMeta
	Level int `json:"level"`
	// Generated says the ID was made from the title, not written by the author.
	Generated bool   `json:"generated,omitempty"`
	Blocks    Blocks `json:"blocks,omitempty"`
}

// Paragraph is a run of text.
type Paragraph struct {
	Span Span `json:"span"`
	BlockMeta
	Content Inlines `json:"content,omitempty"`
}

// Text is plain text.
type Text struct {
	Span  Span   `json:"span"`
	Value string `json:"value"`
}

// Strong is bold text.
type Strong struct {
	Span          Span     `json:"span"`
	Roles         []string `json:"roles,omitempty"`
	Unconstrained bool     `json:"unconstrained,omitempty"`
	Content       Inlines  `json:"content,omitempty"`
}

// Emphasis is italic text.
type Emphasis struct {
	Span          Span     `json:"span"`
	Roles         []string `json:"roles,omitempty"`
	Unconstrained bool     `json:"unconstrained,omitempty"`
	Content       Inlines  `json:"content,omitempty"`
}

// Monospace is text in a fixed-width font.
type Monospace struct {
	Span          Span     `json:"span"`
	Roles         []string `json:"roles,omitempty"`
	Unconstrained bool     `json:"unconstrained,omitempty"`
	Content       Inlines  `json:"content,omitempty"`
}

// LineBreak is a forced line break inside a paragraph.
type LineBreak struct {
	Span Span `json:"span"`
}

func (n *Document) Kind() string  { return "document" }
func (n *Section) Kind() string   { return "section" }
func (n *Paragraph) Kind() string { return "paragraph" }
func (n *Text) Kind() string      { return "text" }
func (n *Strong) Kind() string    { return "strong" }
func (n *Emphasis) Kind() string  { return "emphasis" }
func (n *Monospace) Kind() string { return "monospace" }
func (n *LineBreak) Kind() string { return "line-break" }

func (n *Document) Pos() Span  { return n.Span }
func (n *Section) Pos() Span   { return n.Span }
func (n *Paragraph) Pos() Span { return n.Span }
func (n *Text) Pos() Span      { return n.Span }
func (n *Strong) Pos() Span    { return n.Span }
func (n *Emphasis) Pos() Span  { return n.Span }
func (n *Monospace) Pos() Span { return n.Span }
func (n *LineBreak) Pos() Span { return n.Span }

func (*Section) block()    {}
func (*Paragraph) block()  {}
func (*Text) inline()      {}
func (*LineBreak) inline() {}
func (*Strong) inline()    {}
func (*Emphasis) inline()  {}
func (*Monospace) inline() {}

// PlainText returns the text of inline nodes with the markup removed.
func PlainText(in Inlines) string {
	var b []byte
	var walk func(Inlines)
	walk = func(in Inlines) {
		for _, n := range in {
			switch n := n.(type) {
			case *Text:
				b = append(b, n.Value...)
			case *Strong:
				walk(n.Content)
			case *Emphasis:
				walk(n.Content)
			case *Monospace:
				walk(n.Content)
			case *Mark:
				walk(n.Content)
			case *Superscript:
				walk(n.Content)
			case *Subscript:
				walk(n.Content)
			case *LineBreak:
				b = append(b, '\n')
			case *Link:
				if len(n.Content) > 0 {
					walk(n.Content)
				} else {
					b = append(b, n.Target...)
				}
			case *Xref:
				walk(n.Content)
			case *Image:
				b = append(b, n.Alt...)
			case *IndexTerm:
				if n.Visible && len(n.Terms) > 0 {
					b = append(b, n.Terms[len(n.Terms)-1]...)
				}
			case *UI:
				sep := "+"
				if n.Name == "menu" {
					sep = "\u00a0› "
				}
				b = append(b, strings.Join(n.Items, sep)...)
			case *Passthrough:
				b = append(b, n.Value...)
			case *Stem:
				b = append(b, n.Value...)
			}
		}
	}
	walk(in)
	return string(b)
}
