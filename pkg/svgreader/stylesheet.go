package svgreader

import (
	"bytes"
	"encoding/xml"
	"sort"
	"strings"
)

// cssDecl is one property: value pair of a style rule.
type cssDecl struct {
	prop, value string
}

// compoundSelector is a selector without combinators: an optional element
// name followed by any number of .class and #id parts, such as rect,
// .box or text.label#title.
type compoundSelector struct {
	tag     string // "" or "*" matches every element
	id      string
	classes []string
}

// specificity returns the CSS specificity (ids, classes, element names)
// packed into one comparable number.
func (s compoundSelector) specificity() int {
	spec := len(s.classes) * 100
	if s.id != "" {
		spec += 10000
	}
	if s.tag != "" && s.tag != "*" {
		spec++
	}
	return spec
}

func (s compoundSelector) matches(tag string, attrs map[string]string) bool {
	if s.tag != "" && s.tag != "*" && s.tag != tag {
		return false
	}
	if s.id != "" && attrs["id"] != s.id {
		return false
	}
	if len(s.classes) == 0 {
		return true
	}
	have := strings.Fields(attrs["class"])
	for _, want := range s.classes {
		found := false
		for _, c := range have {
			if c == want {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

type cssRule struct {
	sel   compoundSelector
	decls []cssDecl
	order int
}

// styleSheet holds the rules of all <style> elements of a document.
type styleSheet struct {
	rules []cssRule
}

// collectStyleSheet reads the text of every <style> element in data. The
// rules apply to the whole document, also to elements before the <style>
// element, so the sheet is read in a pass of its own before the drawing
// elements are parsed.
func collectStyleSheet(data []byte) *styleSheet {
	dec := xml.NewDecoder(bytes.NewReader(data))
	var css strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "style" {
			continue
		}
		if t := attrMap(se.Attr)["type"]; t != "" && t != "text/css" {
			skipElement(dec)
			continue
		}
		text, err := parseTextContent(dec, 0)
		if err != nil {
			break
		}
		css.WriteString(text)
		css.WriteString("\n")
	}
	if css.Len() == 0 {
		return nil
	}
	sheet := parseStyleSheet(css.String())
	if len(sheet.rules) == 0 {
		return nil
	}
	return sheet
}

// parseStyleSheet reads rules of the form "selector, selector { decls }".
// At-rules and selectors with combinators or pseudo-classes are skipped:
// they are rare in SVG files and the elements then keep their attributes.
func parseStyleSheet(css string) *styleSheet {
	css = stripCSSComments(css)
	sheet := &styleSheet{}
	order := 0
	for {
		css = strings.TrimSpace(css)
		if css == "" {
			break
		}
		if css[0] == '@' {
			css = skipAtRule(css)
			continue
		}
		open := strings.IndexByte(css, '{')
		if open < 0 {
			break
		}
		closing := strings.IndexByte(css[open:], '}')
		if closing < 0 {
			break
		}
		prelude := css[:open]
		body := css[open+1 : open+closing]
		css = css[open+closing+1:]

		decls := parseDecls(body)
		if len(decls) == 0 {
			continue
		}
		for _, part := range strings.Split(prelude, ",") {
			sel, ok := parseCompoundSelector(strings.TrimSpace(part))
			if !ok {
				continue
			}
			sheet.rules = append(sheet.rules, cssRule{sel: sel, decls: decls, order: order})
			order++
		}
	}
	return sheet
}

func stripCSSComments(css string) string {
	var b strings.Builder
	for {
		start := strings.Index(css, "/*")
		if start < 0 {
			b.WriteString(css)
			return b.String()
		}
		b.WriteString(css[:start])
		end := strings.Index(css[start+2:], "*/")
		if end < 0 {
			return b.String()
		}
		css = css[start+2+end+2:]
	}
}

// skipAtRule returns css after the at-rule it starts with: either a
// statement ending in ";" or a block with nested braces.
func skipAtRule(css string) string {
	semi := strings.IndexByte(css, ';')
	brace := strings.IndexByte(css, '{')
	if brace < 0 || (semi >= 0 && semi < brace) {
		if semi < 0 {
			return ""
		}
		return css[semi+1:]
	}
	depth := 0
	for i := brace; i < len(css); i++ {
		switch css[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return css[i+1:]
			}
		}
	}
	return ""
}

func parseDecls(body string) []cssDecl {
	var decls []cssDecl
	for _, d := range strings.Split(body, ";") {
		parts := strings.SplitN(d, ":", 2)
		if len(parts) != 2 {
			continue
		}
		prop := strings.ToLower(strings.TrimSpace(parts[0]))
		val := strings.TrimSpace(parts[1])
		val = strings.TrimSpace(strings.TrimSuffix(val, "!important"))
		if prop == "" || val == "" {
			continue
		}
		decls = append(decls, cssDecl{prop: prop, value: val})
	}
	return decls
}

// parseCompoundSelector reads a selector such as rect.box#a. It reports
// false for anything with a combinator, attribute selector or pseudo-class.
func parseCompoundSelector(s string) (compoundSelector, bool) {
	var sel compoundSelector
	if s == "" || strings.ContainsAny(s, " \t\n>+~[:") {
		return sel, false
	}
	i := 0
	readName := func() string {
		start := i
		for i < len(s) && s[i] != '.' && s[i] != '#' {
			i++
		}
		return s[start:i]
	}
	sel.tag = readName()
	for i < len(s) {
		kind := s[i]
		i++
		name := readName()
		if name == "" {
			return sel, false
		}
		if kind == '.' {
			sel.classes = append(sel.classes, name)
		} else {
			sel.id = name
		}
	}
	return sel, true
}

// apply writes the declarations that match the element into attrs. A
// stylesheet declaration overrides a presentation attribute and loses
// against the style attribute, which extractStyle reads afterwards.
func (sheet *styleSheet) apply(tag string, attrs map[string]string) {
	if sheet == nil {
		return
	}
	var matched []cssRule
	for _, r := range sheet.rules {
		if r.sel.matches(tag, attrs) {
			matched = append(matched, r)
		}
	}
	sort.SliceStable(matched, func(a, b int) bool {
		sa, sb := matched[a].sel.specificity(), matched[b].sel.specificity()
		if sa != sb {
			return sa < sb
		}
		return matched[a].order < matched[b].order
	})
	for _, r := range matched {
		for _, d := range r.decls {
			attrs[d.prop] = d.value
		}
	}
}

// elementAttrs returns the attributes of start with the document's
// stylesheet applied.
func (doc *Document) elementAttrs(start xml.StartElement) map[string]string {
	attrs := attrMap(start.Attr)
	doc.sheet.apply(start.Name.Local, attrs)
	return attrs
}
