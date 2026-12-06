package ast

import (
	"encoding/json"
	"errors"
	"fmt"
)

// typed adds the "type" member to the JSON of a node.
func typed(kind string, v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	head := fmt.Sprintf(`{"type":%q`, kind)
	if len(b) <= 2 { // {}
		return []byte(head + "}"), nil
	}
	return append([]byte(head+","), b[1:]...), nil
}

func (n *Document) MarshalJSON() ([]byte, error) { type a Document; return typed(n.Kind(), (*a)(n)) }
func (n *Section) MarshalJSON() ([]byte, error)  { type a Section; return typed(n.Kind(), (*a)(n)) }
func (n *Paragraph) MarshalJSON() ([]byte, error) {
	type a Paragraph
	return typed(n.Kind(), (*a)(n))
}
func (n *Text) MarshalJSON() ([]byte, error)      { type a Text; return typed(n.Kind(), (*a)(n)) }
func (n *Strong) MarshalJSON() ([]byte, error)    { type a Strong; return typed(n.Kind(), (*a)(n)) }
func (n *Emphasis) MarshalJSON() ([]byte, error)  { type a Emphasis; return typed(n.Kind(), (*a)(n)) }
func (n *Monospace) MarshalJSON() ([]byte, error) { type a Monospace; return typed(n.Kind(), (*a)(n)) }
func (n *LineBreak) MarshalJSON() ([]byte, error) { type a LineBreak; return typed(n.Kind(), (*a)(n)) }

// kindOf reads the "type" member of a node's JSON.
func kindOf(raw json.RawMessage) (string, error) {
	var h struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(raw, &h); err != nil {
		return "", err
	}
	if h.Type == "" {
		return "", errors.New("ast: a node has no type")
	}
	return h.Type, nil
}

// into decodes raw into v, which is a pointer to a node of the named shape.
func into[T any](raw json.RawMessage, v *T) (*T, error) {
	if err := json.Unmarshal(raw, v); err != nil {
		return nil, err
	}
	return v, nil
}

func decodeBlock(raw json.RawMessage) (Block, error) {
	kind, err := kindOf(raw)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "section":
		return into(raw, new(Section))
	case "paragraph":
		return into(raw, new(Paragraph))
	case "block":
		return into(raw, new(BlockNode))
	case "list":
		return into(raw, new(List))
	case "break":
		return into(raw, new(Break))
	case "macro":
		return into(raw, new(Macro))
	case "table":
		return into(raw, new(Table))
	}
	return nil, fmt.Errorf("ast: %q is not a block type", kind)
}

func decodeInline(raw json.RawMessage) (Inline, error) {
	kind, err := kindOf(raw)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "text":
		return into(raw, new(Text))
	case "strong":
		return into(raw, new(Strong))
	case "emphasis":
		return into(raw, new(Emphasis))
	case "monospace":
		return into(raw, new(Monospace))
	case "line-break":
		return into(raw, new(LineBreak))
	case "ui":
		return into(raw, new(UI))
	case "mark":
		return into(raw, new(Mark))
	case "superscript":
		return into(raw, new(Superscript))
	case "subscript":
		return into(raw, new(Subscript))
	case "link":
		return into(raw, new(Link))
	case "xref":
		return into(raw, new(Xref))
	case "anchor":
		return into(raw, new(Anchor))
	case "image":
		return into(raw, new(Image))
	case "footnote":
		return into(raw, new(Footnote))
	case "index-term":
		return into(raw, new(IndexTerm))
	case "passthrough":
		return into(raw, new(Passthrough))
	case "stem":
		return into(raw, new(Stem))
	}
	return nil, fmt.Errorf("ast: %q is not an inline type", kind)
}

// UnmarshalJSON decodes a sequence of blocks by their "type" member.
func (bs *Blocks) UnmarshalJSON(data []byte) error {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return err
	}
	if len(raws) == 0 { // an empty list is the absent one, as omitempty writes it
		*bs = nil
		return nil
	}
	out := make(Blocks, 0, len(raws))
	for _, r := range raws {
		b, err := decodeBlock(r)
		if err != nil {
			return err
		}
		out = append(out, b)
	}
	*bs = out
	return nil
}

// UnmarshalJSON decodes a sequence of inline nodes by their "type" member.
func (is *Inlines) UnmarshalJSON(data []byte) error {
	var raws []json.RawMessage
	if err := json.Unmarshal(data, &raws); err != nil {
		return err
	}
	if len(raws) == 0 {
		*is = nil
		return nil
	}
	out := make(Inlines, 0, len(raws))
	for _, r := range raws {
		n, err := decodeInline(r)
		if err != nil {
			return err
		}
		out = append(out, n)
	}
	*is = out
	return nil
}

// Decode reads the JSON of a document. It refuses a node type it does not
// know, a block where an inline belongs (and the reverse), and a tree nested
// deeper than MaxDepth.
func Decode(data []byte) (*Document, error) {
	if err := checkDepth(data); err != nil {
		return nil, err
	}
	kind, err := kindOf(data)
	if err != nil {
		return nil, err
	}
	if kind != "document" {
		return nil, fmt.Errorf("ast: the root is a %q, not a document", kind)
	}
	return into(data, new(Document))
}

// checkDepth refuses JSON nested deeper than a tree of MaxDepth nodes can
// need: each level of nodes is two levels of JSON (an object in an array).
func checkDepth(data []byte) error {
	limit := 2*MaxDepth + 8
	depth, inString, escaped := 0, false, false
	for _, c := range data {
		switch {
		case escaped:
			escaped = false
		case inString:
			switch c {
			case '\\':
				escaped = true
			case '"':
				inString = false
			}
		case c == '"':
			inString = true
		case c == '{' || c == '[':
			if depth++; depth > limit {
				return fmt.Errorf("ast: the tree is nested deeper than %d nodes", MaxDepth)
			}
		case c == '}' || c == ']':
			depth--
		}
	}
	return nil
}
