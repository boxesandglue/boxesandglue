package parser

import (
	"strings"

	"github.com/dihedron/galley/internal/preprocessor"
)

// metadata consumes a block title, anchor or attribute list line and keeps
// what it says for the next block.
func (p *parser) metadata(l preprocessor.Line) bool {
	switch {
	case anchorRx.MatchString(l.Text):
		m := anchorRx.FindStringSubmatch(l.Text)
		p.meta.ID, p.meta.Reftext = m[1], m[2]
	case blockTRx.MatchString(l.Text):
		s := lineSpan(l)
		s.Start.Col = 2
		p.meta.Title = text(s, strings.TrimSpace(l.Text[1:]))
	case attrsRx.MatchString(l.Text):
		p.attributeList(l.Text[1 : len(l.Text)-1])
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

// attributeList reads "style#id.role%option,key=value".
func (p *parser) attributeList(s string) {
	for i, part := range splitList(s) {
		if k, v, ok := strings.Cut(part, "="); ok {
			p.named(strings.TrimSpace(k), v)
			continue
		}
		if i == 0 {
			p.shorthand(part)
		}
	}
}

func (p *parser) named(k, v string) {
	switch k {
	case "id":
		p.meta.ID = v
	case "role":
		p.meta.Roles = append(p.meta.Roles, strings.Fields(v)...)
	case "opts", "options":
		for _, o := range strings.Split(v, ",") {
			p.meta.Options = append(p.meta.Options, strings.TrimSpace(o))
		}
	case "reftext":
		p.meta.Reftext = v
	default:
		if p.meta.Attributes == nil {
			p.meta.Attributes = map[string]string{}
		}
		p.meta.Attributes[k] = v
	}
}

// shorthand reads the first positional entry: style#id.role.role%option.
func (p *parser) shorthand(s string) {
	i := strings.IndexAny(s, "#.%")
	if i < 0 {
		p.meta.Style = s
		return
	}
	if i > 0 {
		p.meta.Style = s[:i]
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
			p.meta.ID = tok
		case '.':
			p.meta.Roles = append(p.meta.Roles, tok)
		case '%':
			p.meta.Options = append(p.meta.Options, tok)
		}
	}
}
