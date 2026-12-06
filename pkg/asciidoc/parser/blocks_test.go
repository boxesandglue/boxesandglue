package parser

import (
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
)

// shape writes blocks compactly: p[text] paragraphs, name<lines> verbatim
// blocks, name{...} compound blocks, ul(...) lists of items [...], hr, pb.
func shape(bs ast.Blocks) string {
	var parts []string
	for _, b := range bs {
		switch b := b.(type) {
		case *ast.Paragraph:
			parts = append(parts, "p["+strings.ReplaceAll(ast.PlainText(b.Content), "\n", "⏎")+"]")
		case *ast.Section:
			parts = append(parts, "§"+string(rune('0'+b.Level))+"{"+shape(b.Blocks)+"}")
		case *ast.BlockNode:
			name := b.Name
			if b.Name == "admonition" {
				name = b.Style
			}
			switch b.Name {
			case "listing", "literal", "pass":
				parts = append(parts, name+"<"+strings.ReplaceAll(b.Lines, "\n", "⏎")+">")
			default:
				parts = append(parts, name+"{"+shape(b.Blocks)+"}")
			}
		case *ast.List:
			pre := map[string]string{"unordered": "ul", "ordered": "ol", "description": "dl", "callout": "co"}[b.Variant]
			var items []string
			for _, it := range b.Items {
				s := ""
				for _, t := range it.Terms {
					s += "t:" + ast.PlainText(t) + " "
				}
				items = append(items, "["+strings.TrimSpace(s+shape(it.Blocks))+"]")
			}
			parts = append(parts, pre+"("+strings.Join(items, " ")+")")
		case *ast.Break:
			parts = append(parts, map[string]string{"thematic": "hr", "page": "pb"}[b.Variant])
		case *ast.Table:
			parts = append(parts, "table")
		case *ast.Macro:
			parts = append(parts, b.Name+"("+b.Target+")")
		}
	}
	return strings.Join(parts, " ")
}

func TestBlocks(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"listing":            {"----\ncode *x*\n\nmore\n----\n\nafter", "listing<code *x*⏎⏎more> p[after]"},
		"listing longer":     {"------\n----\nx\n------", "listing<----⏎x>"},
		"literal":            {"....\n  lit\n....", "literal<  lit>"},
		"pass":               {"++++\n<b>x</b>\n++++", "pass<<b>x</b>>"},
		"example":            {"====\npara\n\n----\ncode\n----\n====", "example{p[para] listing<code>}"},
		"sidebar":            {"****\nside\n****", "sidebar{p[side]}"},
		"quote":              {"____\nquoted\n____", "quote{p[quoted]}"},
		"open":               {"--\ninside\n--", "open{p[inside]}"},
		"nested":             {"====\n****\nin\n****\n====", "example{sidebar{p[in]}}"},
		"title in block":     {"====\n== not a section\n====", "example{p[== not a section]}"},
		"empty":              {"----\n----", "listing<>"},
		"comment line":       {"----\n// kept\n----", "listing<// kept>"},
		"source style":       {"[source,go]\n----\nx\n----", "listing<x>"},
		"listing para":       {"[listing]\nplain *x*", "listing<plain *x*>"},
		"source on literal":  {"[source]\n....\ncode\n....", "listing<code>"},
		"literal on listing": {"[literal]\n----\ntext\n----", "literal<text>"},
		"literal style":      {"[literal]\nplain", "literal<plain>"},
		"literal indent":     {"  one\n   two\n\nnext", "literal<one⏎ two> p[next]"},
		"literal tab":        {"\tone\n\ttwo", "literal<one⏎two>"},
		"quote para":         {"[quote, Author]\nWords", "quote{p[Words]}"},
		"verse":              {"[verse]\nlines\nhere", "verse{p[lines⏎here]}"},
		"open quote":         {"[quote]\n--\nwords\n--", "quote{p[words]}"},
		"example admon":      {"[NOTE]\n====\ntext\n====", "NOTE{p[text]}"},
		"admon para":         {"NOTE: careful", "NOTE{p[careful]}"},
		"admon style":        {"[TIP]\nuse it", "TIP{p[use it]}"},
		"admon all":          {"IMPORTANT: a\n\nWARNING: b\n\nCAUTION: c", "IMPORTANT{p[a]} WARNING{p[b]} CAUTION{p[c]}"},
		"not admon":          {"NOTE:no space\n\nNote: lower", "p[NOTE:no space] p[Note: lower]"},
		"thematic":           {"a\n\n'''\n\nb", "p[a] hr p[b]"},
		"page break":         {"a\n\n<<<\n\nb", "p[a] pb p[b]"},
		"image":              {"image::pic.png[Alt text,300]", "image(pic.png)"},
		"toc":                {"toc::[]", "toc()"},
		"video":              {"video::v.mp4[]", "video(v.mp4)"},
		"md breaks":          {"a\n\n---\n\n***\n\n- - -\n\n* * *\n\n___\n\n_ _ _", "p[a] hr hr hr hr hr hr"},
		"abstract":           {"[abstract]\nSummary.", "open{p[Summary.]}"},
		"abstract block":     {"[abstract]\n--\nSummary.\n--", "open{p[Summary.]}"},
		"discrete":           {"== A\n\n[discrete]\n=== Not in outline\n\ntext", "§1{§2{} p[text]}"},
		"callouts":           {"----\ncode <1>\n----\n<1> note\n<2> other", "listing<code <1>> co([p[note]] [p[other]])"},
		"sections apart":     {"== A\n\n----\nx\n----\n\n== B\n\ntext", "§1{listing<x>} §1{p[text]}"},
	} {
		t.Run(name, func(t *testing.T) {
			doc, d := parse(t, tc.src, Options{})
			if got := shape(doc.Blocks); got != tc.want {
				t.Errorf("shape = %s\nwant    %s\ndiagnostics %v", got, tc.want, d)
			}
		})
	}
}

func TestBlockMetadataOnDelimited(t *testing.T) {
	doc, _ := parse(t, ".Caption\n[source,go,linenums]\n----\nx\n----", Options{})
	b := doc.Blocks[0].(*ast.BlockNode)
	if b.Style != "source" || ast.PlainText(b.Title) != "Caption" || b.Attributes["linenums"] != "" {
		t.Errorf("meta %+v", b.BlockMeta)
	}
	doc, _ = parse(t, "[quote, Author, Source]\n____\nx\n____", Options{})
	if b := doc.Blocks[0].(*ast.BlockNode); b.Attributes["attribution"] != "Author" || b.Attributes["citetitle"] != "Source" {
		t.Errorf("quote attrs %+v", b.BlockMeta)
	}
	doc, _ = parse(t, "image::a.png[Alt,300,200,title=T]", Options{})
	m := doc.Blocks[0].(*ast.Macro)
	if m.Attributes["alt"] != "Alt" || m.Attributes["width"] != "300" || m.Attributes["height"] != "200" || m.Attributes["title"] != "T" {
		t.Errorf("image attrs %v", m.Attributes)
	}
}

func TestBlockProblems(t *testing.T) {
	for name, src := range map[string]string{
		"unclosed listing": "----\nnever closed",
		"unclosed example": "====\npara",
		"too deep":         deepBlocks(),
	} {
		t.Run(name, func(t *testing.T) {
			_, d := parse(t, src, Options{})
			if len(d) == 0 {
				t.Error("no diagnostic")
			}
		})
	}
	doc, _ := parse(t, "----\nnever closed\nmore", Options{})
	if shape(doc.Blocks) != "listing<never closed⏎more>" {
		t.Errorf("shape %s", shape(doc.Blocks))
	}
}

func TestLists(t *testing.T) {
	for name, tc := range map[string]struct{ src, want string }{
		"unordered":     {"* a\n* b\n* c", "ul([p[a]] [p[b]] [p[c]])"},
		"dash":          {"- a\n- b", "ul([p[a]] [p[b]])"},
		"ordered":       {". a\n. b", "ol([p[a]] [p[b]])"},
		"ordered num":   {"1. a\n2. b", "ol([p[a]] [p[b]])"},
		"continued":     {"* a\nmore\n* b", "ul([p[a⏎more]] [p[b]])"},
		"nested":        {"* a\n** b\n** c\n* d", "ul([p[a] ul([p[b]] [p[c]])] [p[d]])"},
		"nested deep":   {"* a\n** b\n*** c\n* d", "ul([p[a] ul([p[b] ul([p[c]])])] [p[d]])"},
		"mixed nested":  {"* a\n. b\n. c\n* d", "ul([p[a] ol([p[b]] [p[c]])] [p[d]])"},
		"back up":       {"* a\n** b\n*** c\n** d\n* e", "ul([p[a] ul([p[b] ul([p[c]])] [p[d]])] [p[e]])"},
		"blank between": {"* a\n\n* b", "ul([p[a]] [p[b]])"},
		"blank nested":  {"* a\n\n** b\n\n* c", "ul([p[a] ul([p[b]])] [p[c]])"},
		"ends":          {"* a\n* b\n\ntext", "ul([p[a]] [p[b]]) p[text]"},
		"two lists":     {"* a\n\n[x]\n- b", "ul([p[a]]) ul([p[b]])"},
		"description":   {"term:: def\nother:: def2", "dl([t:term p[def]] [t:other p[def2]])"},
		"desc next":     {"term::\ndef text\nother:: x", "dl([t:term p[def text]] [t:other p[x]])"},
		"desc empty":    {"term::\n\nother:: x", "dl([t:term] [t:other p[x]])"},
		"desc nested":   {"a:: x\nb::: y\nc:: z", "dl([t:a p[x] dl([t:b p[y]])] [t:c p[z]])"},
		"desc semi":     {"a;; x", "dl([t:a p[x]])"},
		"desc inline":   {"*a*:: _x_", "dl([t:a p[x]])"},
		"not desc":      {"http://x.org text", "p[http://x.org text]"},
		"not list":      {"*bold* text\n\n-x", "p[bold text] p[-x]"},
		"continuation":  {"* a\n+\nattached\n* b", "ul([p[a] p[attached]] [p[b]])"},
		"cont block":    {"* a\n+\n----\ncode\n----\n* b", "ul([p[a] listing<code>] [p[b]])"},
		"cont two":      {"* a\n+\none\n+\ntwo", "ul([p[a] p[one] p[two]])"},
		"cont nested":   {"* a\n** b\n+\nattached to b\n* c", "ul([p[a] ul([p[b] p[attached to b]])] [p[c]])"},
		"list in block": {"====\n* a\n* b\n====\n\nafter", "example{ul([p[a]] [p[b]])} p[after]"},
		"delim ends":    {"* a\n----\ncode\n----", "ul([p[a]]) listing<code>"},
		"attr ends":     {"* a\n[quote]\nq", "ul([p[a]]) quote{p[q]}"},
		"list attr":     {"[square]\n* a", "ul([p[a]])"},
		"literal item":  {"* a\n\n  literal", "ul([p[a] literal<literal>])"},
		"star text":     {"* a *b*", "ul([p[a b]])"},
	} {
		t.Run(name, func(t *testing.T) {
			doc, d := parse(t, tc.src, Options{})
			if got := shape(doc.Blocks); got != tc.want {
				t.Errorf("shape = %s\nwant    %s\ndiagnostics %v", got, tc.want, d)
			}
		})
	}
}

func TestListMarkers(t *testing.T) {
	doc, _ := parse(t, "** a\n** b", Options{})
	if l := doc.Blocks[0].(*ast.List); l.Marker != "**" || l.Variant != "unordered" || len(l.Items) != 2 {
		t.Errorf("list %+v", l)
	}
	doc, _ = parse(t, "a:: x", Options{})
	if l := doc.Blocks[0].(*ast.List); l.Marker != "::" || l.Variant != "description" {
		t.Errorf("dlist %+v", l)
	}
	doc, _ = parse(t, "* a\n* b", Options{})
	l := doc.Blocks[0].(*ast.List)
	if l.Span.Start.Line != 1 || l.Span.End.Line != 2 || l.Items[1].Span.Start.Line != 2 {
		t.Errorf("spans %v %v", l.Span, l.Items[1].Span)
	}
}

func TestListNestingIsBounded(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 40; i++ {
		sb.WriteString(strings.Repeat(" ", 0))
		if i%2 == 0 {
			sb.WriteString(strings.Repeat("*", i/2%5+1) + " x\n")
		} else {
			sb.WriteString(strings.Repeat(".", i/2%5+1) + " x\n")
		}
	}
	doc, _ := parse(t, sb.String(), Options{})
	if doc == nil || len(doc.Blocks) == 0 {
		t.Fatal("no document")
	}
}

func deepBlocks() string {
	var sb strings.Builder
	for i := 4; i < 50; i++ {
		sb.WriteString(strings.Repeat("=", i) + "\n")
	}
	return sb.String()
}

func TestSimpleAndDiscrete(t *testing.T) {
	doc, _ := parse(t, "NOTE: x\n\n[NOTE]\n====\nx\n====", Options{})
	if !doc.Blocks[0].(*ast.BlockNode).Simple || doc.Blocks[1].(*ast.BlockNode).Simple {
		t.Error("Simple should be set for the paragraph form only")
	}
	doc, _ = parse(t, "[discrete]\n== D\n\n== E", Options{})
	if len(doc.Blocks) != 2 || doc.Blocks[0].(*ast.Section).Style != "discrete" || len(doc.Blocks[0].(*ast.Section).Blocks) != 0 {
		t.Errorf("shape %s", shape(doc.Blocks))
	}
}
