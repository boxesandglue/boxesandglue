package parser

import (
	"strconv"
	"strings"

	"github.com/dihedron/galley/internal/preprocessor"
	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// metadata consumes a block title, anchor or attribute list line and keeps
// what it says for the next block.
func (p *parser) metadata(l preprocessor.Line) bool {
	switch {
	case anchorRx.MatchString(l.Text):
		m := anchorRx.FindStringSubmatch(l.Text)
		p.meta.ID, p.meta.Reftext = m[1], m[2]
	case blockTRx.MatchString(l.Text):
		p.meta.Title = p.inlines(l, 2, strings.TrimSpace(l.Text[1:]))
	case attrsRx.MatchString(l.Text):
		readAttrList(&p.meta, l.Text[1:len(l.Text)-1], false)
	default:
		return false
	}
	p.next()
	p.hasMeta = true
	return true
}

// splitList splits on commas outside quotes and removes the quotes.
func splitList(s string) []string {
	var parts []string
	var cur strings.Builder
	var quote rune
	for _, c := range s {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteRune(c)
			}
		case c == '"' || c == '\'':
			quote = c
		case c == ',':
			parts = append(parts, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteRune(c)
		}
	}
	return append(parts, strings.TrimSpace(cur.String()))
}

// readAttrList reads "style#id.role%option,key=value" into m. The positional
// entries after the first are kept as "$1", "$2"; for a macro the first
// positional entry is "$0" and there is no style.
func readAttrList(m *ast.BlockMeta, s string, macro bool) {
	pos := 1
	if macro {
		pos = 0
	}
	for i, part := range splitList(s) {
		if k, v, ok := strings.Cut(part, "="); ok && isName(strings.TrimSpace(k)) {
			named(m, strings.TrimSpace(k), v)
			continue
		}
		switch {
		case i == 0 && !macro:
			shorthand(m, part)
		case part != "":
			setAttr(m, "$"+strconv.Itoa(pos), part)
			pos++
		default:
			pos++
		}
	}
}

func setAttr(m *ast.BlockMeta, k, v string) {
	if m.Attributes == nil {
		m.Attributes = map[string]string{}
	}
	m.Attributes[k] = v
}

// positional gives names to the positional attributes of a block, in order
// from "$first": the 2nd entry of [quote, Author, Source], for instance.
func positional(m *ast.BlockMeta, first int, names ...string) {
	for i, name := range names {
		key := "$" + strconv.Itoa(first+i)
		if v, ok := m.Attributes[key]; ok {
			if name != "" {
				if name == "linenums" && v == "linenums" {
					v = ""
				}
				m.Attributes[name] = v
			}
			delete(m.Attributes, key)
		}
	}
	for k := range m.Attributes { // none stays under a made-up name
		if strings.HasPrefix(k, "$") {
			delete(m.Attributes, k)
		}
	}
	if len(m.Attributes) == 0 {
		m.Attributes = nil
	}
}

func named(m *ast.BlockMeta, k, v string) {
	switch k {
	case "id":
		m.ID = v
	case "role":
		m.Roles = append(m.Roles, strings.Fields(v)...)
	case "opts", "options":
		for _, o := range strings.Split(v, ",") {
			m.Options = append(m.Options, strings.TrimSpace(o))
		}
	case "reftext":
		m.Reftext = v
	default:
		setAttr(m, k, v)
	}
}

// shorthand reads the first positional entry: style#id.role.role%option.
func shorthand(m *ast.BlockMeta, s string) {
	i := strings.IndexAny(s, "#.%")
	if i < 0 {
		m.Style = s
		return
	}
	if i > 0 {
		m.Style = s[:i]
	}
	for s = s[i:]; s != ""; {
		kind := s[0]
		end := strings.IndexAny(s[1:], "#.%")
		var tok string
		if end < 0 {
			tok, s = s[1:], ""
		} else {
			tok, s = s[1:end+1], s[end+1:]
		}
		if tok == "" {
			continue
		}
		switch kind {
		case '#':
			m.ID = tok
		case '.':
			m.Roles = append(m.Roles, tok)
		case '%':
			m.Options = append(m.Options, tok)
		}
	}
}

func isName(k string) bool { return k != "" && !strings.ContainsAny(k, " #.%\t") }
