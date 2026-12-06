// Package resolve links the parts of a parsed document that name one
// another: xrefs to their targets and footnotes to their numbers
// (specification .specs/galley-resolver.md).
package resolve

import (
	"fmt"
	"path"
	"strings"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// Diagnostic is a problem found while resolving.
type Diagnostic struct {
	Span    ast.Span
	Code    string
	Message string
}

func (d Diagnostic) String() string {
	return fmt.Sprintf("%s: %s: %s", d.Span.Start, d.Code, d.Message)
}

// target is what an id names.
type target struct {
	text string // the text of an xref to it
}

var docExt = map[string]bool{".adoc": true, ".asciidoc": true, ".ad": true, ".asc": true}

// Document resolves doc in place and returns what it could not resolve.
func Document(doc *ast.Document) []Diagnostic {
	r := &resolver{ids: map[string]target{}, titles: map[string]string{}, notes: map[string]int{}}
	// pass 1: ids
	eachBlock(doc.Blocks, func(b ast.Block) {
		m := metaOf(b)
		if m == nil || m.ID == "" {
			return
		}
		text := m.Reftext
		if text == "" {
			text = ast.PlainText(m.Title)
		}
		r.add(m.ID, text, b.Pos())
		if _, ok := b.(*ast.Section); ok {
			if t := ast.PlainText(m.Title); t != "" {
				if _, taken := r.titles[t]; !taken {
					r.titles[t] = m.ID
				}
			}
		}
	})
	walkInlines(doc, func(n ast.Inline) {
		if a, ok := n.(*ast.Anchor); ok {
			r.add(a.ID, a.Reftext, a.Span)
		}
	})
	// pass 2: xrefs and footnotes, in document order
	walkInlines(doc, func(n ast.Inline) {
		switch n := n.(type) {
		case *ast.Xref:
			r.xref(n)
		case *ast.Footnote:
			r.footnote(n)
		}
	})
	return r.diags
}

type resolver struct {
	ids    map[string]target
	titles map[string]string // plain section title -> id
	notes  map[string]int    // footnote id -> number
	count  int
	diags  []Diagnostic
}

func (r *resolver) diag(sp ast.Span, code, format string, args ...any) {
	r.diags = append(r.diags, Diagnostic{Span: sp, Code: code, Message: fmt.Sprintf(format, args...)})
}

func (r *resolver) add(id, text string, sp ast.Span) {
	if _, dup := r.ids[id]; dup {
		r.diag(sp, "id.duplicate", "the id %q is used more than once: the first use keeps it", id)
		return
	}
	if text == "" {
		text = "[" + id + "]"
	}
	r.ids[id] = target{text: text}
}

func setText(x *ast.Xref, text string) {
	if len(x.Content) == 0 {
		x.Content = ast.Inlines{&ast.Text{Span: x.Span, Value: text}}
	}
}

func (r *resolver) xref(x *ast.Xref) {
	t := strings.TrimSpace(x.Target)
	if file, frag, _ := strings.Cut(t, "#"); file != "" && docExt[path.Ext(file)] {
		x.File, x.Ref = file, frag
		if frag != "" {
			setText(x, frag)
		} else {
			setText(x, file)
		}
		return
	}
	id := strings.TrimPrefix(t, "#")
	if _, ok := r.ids[id]; !ok {
		if sid, ok := r.titles[id]; ok { // conformance: R-05
			id = sid
		}
	}
	if tg, ok := r.ids[id]; ok {
		x.Ref = id
		setText(x, tg.text)
		return
	}
	r.diag(x.Span, "xref.unresolved", "no id or section title %q", t)
	setText(x, "["+t+"]")
}

func (r *resolver) footnote(f *ast.Footnote) {
	if len(f.Content) == 0 && f.ID != "" {
		if n, ok := r.notes[f.ID]; ok {
			f.Number = n
		} else {
			r.diag(f.Span, "footnote.unresolved", "no footnote with the id %q before this reference", f.ID)
		}
		return
	}
	r.count++
	f.Number = r.count
	if f.ID != "" {
		if _, dup := r.notes[f.ID]; dup {
			r.diag(f.Span, "footnote.duplicate", "the footnote id %q is used more than once: the first keeps it", f.ID)
		} else {
			r.notes[f.ID] = f.Number
		}
	}
}

// metaOf returns the metadata of a block, or nil.
func metaOf(b ast.Block) *ast.BlockMeta {
	switch b := b.(type) {
	case *ast.Section:
		return &b.BlockMeta
	case *ast.Paragraph:
		return &b.BlockMeta
	case *ast.BlockNode:
		return &b.BlockMeta
	case *ast.List:
		return &b.BlockMeta
	case *ast.Table:
		return &b.BlockMeta
	case *ast.Macro:
		return &b.BlockMeta
	}
	return nil
}

// eachBlock calls fn for every block, in document order, in the blocks of
// sections, compound blocks, list items and table cells.
func eachBlock(bs ast.Blocks, fn func(ast.Block)) {
	for _, b := range bs {
		fn(b)
		switch b := b.(type) {
		case *ast.Section:
			eachBlock(b.Blocks, fn)
		case *ast.BlockNode:
			eachBlock(b.Blocks, fn)
		case *ast.List:
			for _, it := range b.Items {
				eachBlock(it.Blocks, fn)
			}
		case *ast.Table:
			for _, rows := range [][]*ast.Row{b.Header, b.Body, b.Footer} {
				for _, row := range rows {
					for _, c := range row.Cells {
						eachBlock(c.Blocks, fn)
					}
				}
			}
		}
	}
}

// walkInlines calls fn for every inline of the document, in document order,
// with the nodes that hold inlines visited before their content.
func walkInlines(doc *ast.Document, fn func(ast.Inline)) {
	walk(doc.Title, fn)
	var blocks func(bs ast.Blocks)
	blocks = func(bs ast.Blocks) {
		for _, b := range bs {
			if m := metaOf(b); m != nil {
				walk(m.Title, fn)
			}
			switch b := b.(type) {
			case *ast.Section:
				blocks(b.Blocks)
			case *ast.Paragraph:
				walk(b.Content, fn)
			case *ast.BlockNode:
				blocks(b.Blocks)
			case *ast.List:
				for _, it := range b.Items {
					for _, t := range it.Terms {
						walk(t, fn)
					}
					blocks(it.Blocks)
				}
			case *ast.Table:
				for _, rows := range [][]*ast.Row{b.Header, b.Body, b.Footer} {
					for _, row := range rows {
						for _, c := range row.Cells {
							blocks(c.Blocks)
						}
					}
				}
			}
		}
	}
	blocks(doc.Blocks)
}

func walk(in ast.Inlines, fn func(ast.Inline)) {
	for _, n := range in {
		fn(n)
		switch n := n.(type) {
		case *ast.Strong:
			walk(n.Content, fn)
		case *ast.Emphasis:
			walk(n.Content, fn)
		case *ast.Monospace:
			walk(n.Content, fn)
		case *ast.Mark:
			walk(n.Content, fn)
		case *ast.Superscript:
			walk(n.Content, fn)
		case *ast.Subscript:
			walk(n.Content, fn)
		case *ast.Link:
			walk(n.Content, fn)
		case *ast.Xref:
			walk(n.Content, fn)
		case *ast.Footnote:
			walk(n.Content, fn)
		}
	}
}
