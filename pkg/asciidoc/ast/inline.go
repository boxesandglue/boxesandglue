package ast

// Mark is highlighted text; with roles it is a span of text with a role.
type Mark struct {
	Span          Span     `json:"span"`
	Roles         []string `json:"roles,omitempty"`
	Unconstrained bool     `json:"unconstrained,omitempty"`
	Content       Inlines  `json:"content,omitempty"`
}

// Superscript is raised text.
type Superscript struct {
	Span    Span    `json:"span"`
	Content Inlines `json:"content,omitempty"`
}

// Subscript is lowered text.
type Subscript struct {
	Span    Span    `json:"span"`
	Content Inlines `json:"content,omitempty"`
}

// Link is a link to a URL, a file or an address. With no content the target
// is the text. Attributes hold what the attribute list gave (window, role).
type Link struct {
	Span       Span              `json:"span"`
	Target     string            `json:"target"`
	Content    Inlines           `json:"content,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// Xref is a cross reference. The target is kept as written; the resolver
// turns it into a reference to a node.
type Xref struct {
	Span    Span    `json:"span"`
	Target  string  `json:"target"`
	Ref     string  `json:"ref,omitempty"`  // id in this document, set by the resolver
	File    string  `json:"file,omitempty"` // other document, set by the resolver
	Content Inlines `json:"content,omitempty"`
}

// Anchor marks a place that an xref can name.
type Anchor struct {
	Span    Span   `json:"span"`
	ID      string `json:"id"`
	Reftext string `json:"reftext,omitempty"`
}

// Image is an inline image.
type Image struct {
	Span       Span              `json:"span"`
	Target     string            `json:"target"`
	Alt        string            `json:"alt,omitempty"`
	Attributes map[string]string `json:"attributes,omitempty"`
}

// Footnote is a footnote. A footnote with an ID and no content refers to the
// footnote of that ID.
type Footnote struct {
	Span    Span    `json:"span"`
	ID      string  `json:"id,omitempty"`
	Number  int     `json:"number,omitempty"` // set by the resolver
	Content Inlines `json:"content,omitempty"`
}

// IndexTerm is an index entry: a path of terms. A visible one is also text.
type IndexTerm struct {
	Span    Span     `json:"span"`
	Terms   []string `json:"terms"`
	Visible bool     `json:"visible,omitempty"`
}

// Passthrough is text that goes to the output as it is. Subs are the
// substitutions that the author asked for in pass:subs[].
type Passthrough struct {
	Span  Span   `json:"span"`
	Value string `json:"value"`
	Subs  string `json:"subs,omitempty"`
}

// Stem is a mathematical formula. Notation is "latexmath", "asciimath" or ""
// for the document's default.
type Stem struct {
	Span     Span   `json:"span"`
	Notation string `json:"notation,omitempty"`
	Value    string `json:"value"`
}

func (n *Mark) Kind() string        { return "mark" }
func (n *Superscript) Kind() string { return "superscript" }
func (n *Subscript) Kind() string   { return "subscript" }
func (n *Link) Kind() string        { return "link" }
func (n *Xref) Kind() string        { return "xref" }
func (n *Anchor) Kind() string      { return "anchor" }
func (n *Image) Kind() string       { return "image" }
func (n *Footnote) Kind() string    { return "footnote" }
func (n *IndexTerm) Kind() string   { return "index-term" }
func (n *Passthrough) Kind() string { return "passthrough" }
func (n *Stem) Kind() string        { return "stem" }

func (n *Mark) Pos() Span        { return n.Span }
func (n *Superscript) Pos() Span { return n.Span }
func (n *Subscript) Pos() Span   { return n.Span }
func (n *Link) Pos() Span        { return n.Span }
func (n *Xref) Pos() Span        { return n.Span }
func (n *Anchor) Pos() Span      { return n.Span }
func (n *Image) Pos() Span       { return n.Span }
func (n *Footnote) Pos() Span    { return n.Span }
func (n *IndexTerm) Pos() Span   { return n.Span }
func (n *Passthrough) Pos() Span { return n.Span }
func (n *Stem) Pos() Span        { return n.Span }

func (*Mark) inline()        {}
func (*Superscript) inline() {}
func (*Subscript) inline()   {}
func (*Link) inline()        {}
func (*Xref) inline()        {}
func (*Anchor) inline()      {}
func (*Image) inline()       {}
func (*Footnote) inline()    {}
func (*IndexTerm) inline()   {}
func (*Passthrough) inline() {}
func (*Stem) inline()        {}

func (n *Mark) MarshalJSON() ([]byte, error) { type a Mark; return typed(n.Kind(), (*a)(n)) }
func (n *Superscript) MarshalJSON() ([]byte, error) {
	type a Superscript
	return typed(n.Kind(), (*a)(n))
}
func (n *Subscript) MarshalJSON() ([]byte, error) { type a Subscript; return typed(n.Kind(), (*a)(n)) }
func (n *Link) MarshalJSON() ([]byte, error)      { type a Link; return typed(n.Kind(), (*a)(n)) }
func (n *Xref) MarshalJSON() ([]byte, error)      { type a Xref; return typed(n.Kind(), (*a)(n)) }
func (n *Anchor) MarshalJSON() ([]byte, error)    { type a Anchor; return typed(n.Kind(), (*a)(n)) }
func (n *Image) MarshalJSON() ([]byte, error)     { type a Image; return typed(n.Kind(), (*a)(n)) }
func (n *Footnote) MarshalJSON() ([]byte, error)  { type a Footnote; return typed(n.Kind(), (*a)(n)) }
func (n *IndexTerm) MarshalJSON() ([]byte, error) { type a IndexTerm; return typed(n.Kind(), (*a)(n)) }
func (n *Passthrough) MarshalJSON() ([]byte, error) {
	type a Passthrough
	return typed(n.Kind(), (*a)(n))
}
func (n *Stem) MarshalJSON() ([]byte, error) { type a Stem; return typed(n.Kind(), (*a)(n)) }

// UI is a user interface macro: kbd (Items are the keys), btn (one label) or
// menu (the menu, then its items).
type UI struct {
	Span  Span     `json:"span"`
	Name  string   `json:"name"`
	Items []string `json:"items"`
}

func (n *UI) Kind() string                 { return "ui" }
func (n *UI) Pos() Span                    { return n.Span }
func (*UI) inline()                        {}
func (n *UI) MarshalJSON() ([]byte, error) { type a UI; return typed(n.Kind(), (*a)(n)) }
