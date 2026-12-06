package pdf

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/dihedron/galley/pkg/asciidoc/ast"
	"github.com/dihedron/galley/pkg/render"
	"github.com/dihedron/galley/pkg/render/pdf/fonts"
	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/document"
	"github.com/dihedron/galley/pkg/typeset/flow"
	"github.com/dihedron/galley/pkg/typeset/frontend"
	"github.com/dihedron/galley/pkg/typeset/node"
)

// maxPages is the most pages a document may have (rule P-10).
const maxPages = 20000

type builder struct {
	ctx    context.Context
	f      *frontend.Document
	th     *Theme
	host   render.Host
	fam    map[string]*frontend.FontFamily
	width  bag.ScaledPoint
	blocks []flow.Block
	notes  []note
	warned map[string]bool
	// pageBreak makes the next block start a page
	pageBreak bool
	attrs     map[string]string
}

// typeset builds the PDF of doc in w.
func typeset(ctx context.Context, doc *ast.Document, th *Theme, o options, host render.Host, w io.Writer) error {
	f, err := frontend.NewForWriter(w)
	if err != nil {
		return err
	}
	pw, ph, err := th.pageSize()
	if err != nil {
		return err
	}
	if o.pageSize != "" {
		over := &Theme{}
		over.Page.Size = o.pageSize
		if pw, ph, err = over.pageSize(); err != nil {
			return fmt.Errorf("pdf: the option page-size: %w", err)
		}
	}
	f.Doc.DefaultPageWidth, f.Doc.DefaultPageHeight = pw, ph
	f.Doc.CreationDate = o.created
	f.Doc.SuppressInfo = o.fixed
	f.Doc.Creator = "galley"
	if !o.compress {
		f.Doc.CompressLevel = 0
	}
	f.Doc.Title = ast.PlainText(doc.Title)
	f.Doc.Author = doc.Attributes["author"]

	b := &builder{ctx: ctx, f: f, th: th, host: host, fam: map[string]*frontend.FontFamily{}, warned: map[string]bool{}, attrs: doc.Attributes}
	if err := b.loadFonts(); err != nil {
		return err
	}
	area := flow.Area{
		Width:  pw - th.Page.Margin.Left.SP - th.Page.Margin.Right.SP,
		Height: ph - th.Page.Margin.Top.SP - th.Page.Margin.Bottom.SP,
	}
	if area.Width < bag.MustSP("20mm") || area.Height < bag.MustSP("20mm") {
		return fmt.Errorf("pdf: the margins leave no room for text on a page of %v by %v", pw, ph)
	}
	b.width = area.Width
	if len(doc.Title) > 0 {
		if err := b.title(doc.Title); err != nil {
			return err
		}
	}
	if err := b.sequence(doc.Blocks, 0); err != nil {
		return err
	}
	if err := b.endnotes(); err != nil {
		return err
	}
	if len(b.blocks) == 0 { // an empty document still has a page
		vl, err := b.format([]any{" "}, nil, "serif", th.Base.Size.SP, th.Base.Leading.SP, area.Width, frontend.HAlignLeft)
		if err != nil {
			return err
		}
		b.blocks = append(b.blocks, flow.Block{Content: vl})
	}
	placements, err := flow.Layout(b.blocks, area)
	if err != nil {
		return err
	}
	if n := placements[len(placements)-1].Page; n > maxPages {
		return fmt.Errorf("pdf: the document has more than %d pages", maxPages)
	}
	for _, p := range placements {
		if p.Overflow {
			b.report(render.SeverityWarning, "pdf.overflow", ast.Span{}, "a block is taller than a page and was placed alone")
			break
		}
	}
	foot := func(page int) *node.VList {
		vl, err := b.format([]any{strconv.Itoa(page)}, frontend.TypesettingSettings{frontend.SettingColor: string(th.Footer.Color)},
			"serif", th.Footer.Size.SP, th.Footer.Size.SP+th.Footer.Size.SP/4, area.Width, frontend.HAlignCenter)
		if err != nil {
			return nil
		}
		return vl
	}
	err = flow.Ship(f.Doc, placements, flow.Template{
		Left: th.Page.Margin.Left.SP, Top: th.Page.Margin.Top.SP,
		Foot: foot, FootTop: ph - th.Footer.Distance.SP,
	})
	if err != nil {
		return err
	}
	return f.Finish()
}

func (b *builder) report(sev render.Severity, code string, sp ast.Span, format string, args ...any) {
	b.host.Report(render.Diagnostic{Severity: sev, Code: code, Message: fmt.Sprintf(format, args...), Span: sp})
}

// unsupported reports a kind of node once per document.
func (b *builder) unsupported(kind string, sp ast.Span, what string) {
	if b.warned[kind] {
		return
	}
	b.warned[kind] = true
	b.report(render.SeverityInfo, "pdf.unsupported", sp, "%s", what)
}

func (b *builder) loadFonts() error {
	for role, name := range map[string]string{"serif": b.th.Fonts.Serif, "sans": b.th.Fonts.Sans, "mono": b.th.Fonts.Mono} {
		faces, ok := fonts.Family(name)
		if !ok {
			return fmt.Errorf("pdf: no font family %q", name)
		}
		ff := b.f.NewFontFamily(role)
		for _, face := range faces {
			weight, style := frontend.FontWeight400, frontend.FontStyleNormal
			label := name
			if face.Bold {
				weight, label = frontend.FontWeight700, label+" Bold"
			}
			if face.Italic {
				style, label = frontend.FontStyleItalic, label+" Italic"
			}
			if err := ff.AddMember(&frontend.FontSource{Name: label, Data: face.Data}, weight, style); err != nil {
				return fmt.Errorf("pdf: font %s: %w", label, err)
			}
		}
		b.fam[role] = ff
	}
	return nil
}

// format sets text in a family of the theme and returns the lines.
func (b *builder) format(items []any, settings frontend.TypesettingSettings, role string, size, leading, width bag.ScaledPoint, align frontend.HorizontalAlignment) (*node.VList, error) {
	t := frontend.NewText()
	for k, v := range settings {
		t.Settings[k] = v
	}
	t.Items = items
	vl, _, err := b.f.FormatParagraph(t, width,
		frontend.Family(b.fam[role]), frontend.FontSize(size), frontend.Leading(leading), frontend.HorizontalAlign(align))
	return vl, err
}

func (b *builder) add(vl *node.VList, before, after bag.ScaledPoint, indent bag.ScaledPoint) *flow.Block {
	vl.ShiftX = indent
	b.blocks = append(b.blocks, flow.Block{Content: vl, SpaceBefore: before, SpaceAfter: after, BreakBefore: b.pageBreak})
	b.pageBreak = false
	return &b.blocks[len(b.blocks)-1]
}

func (b *builder) alignment() frontend.HorizontalAlignment {
	if b.th.Base.Align == "justify" {
		return frontend.HAlignJustified
	}
	return frontend.HAlignLeft
}

func (b *builder) title(in ast.Inlines) error {
	t := b.th.Title
	items := b.inlines(in)
	vl, err := b.format(items, frontend.TypesettingSettings{
		frontend.SettingFontWeight: frontend.FontWeight700, frontend.SettingColor: string(t.Color),
	}, t.Font, t.Size.SP, t.Leading.SP, b.width, frontend.HAlignLeft)
	if err != nil {
		return err
	}
	b.add(vl, 0, t.SpaceAfter.SP, 0).KeepWithNext = true
	return nil
}

// sequence turns blocks into flow blocks; depth is the indent in list levels.
func (b *builder) sequence(bs ast.Blocks, depth int) error {
	for _, blk := range bs {
		if err := b.ctx.Err(); err != nil {
			return err
		}
		if err := b.block(blk, depth); err != nil {
			return err
		}
	}
	return nil
}

func (b *builder) indent(depth int) bag.ScaledPoint {
	return bag.ScaledPoint(depth) * b.th.List.Indent.SP
}

func (b *builder) block(blk ast.Block, depth int) error {
	th := b.th
	switch blk := blk.(type) {
	case *ast.Section:
		level := min(max(blk.Level, 0), len(th.Heading.Levels)-1)
		l := th.Heading.Levels[level]
		vl, err := b.format(b.inlines(blk.Title), frontend.TypesettingSettings{
			frontend.SettingFontWeight: frontend.FontWeight700, frontend.SettingColor: string(th.Heading.Color),
		}, th.Heading.Font, l.Size.SP, l.Leading.SP, b.width, frontend.HAlignLeft)
		if err != nil {
			return err
		}
		bl := b.add(vl, l.SpaceBefore.SP, l.SpaceAfter.SP, 0)
		bl.KeepWithNext, bl.KeepTogether = true, true
		return b.sequence(blk.Blocks, depth)
	case *ast.Paragraph:
		return b.paragraph(blk.Content, depth)
	case *ast.BlockNode:
		return b.blockNode(blk, depth)
	case *ast.List:
		return b.list(blk, depth)
	case *ast.Break:
		if blk.Variant == "page" {
			b.pageBreak = true
			return nil
		}
		return b.rule(depth)
	case *ast.Macro:
		b.unsupported("macro:"+blk.Name, blk.Span, "the "+blk.Name+" block macro is not set yet: its target is shown")
		return b.paragraph(ast.Inlines{&ast.Text{Value: "[" + blk.Name + ": " + blk.Target + "]"}}, depth)
	case *ast.Table:
		b.unsupported("table", blk.Span, "tables are not set yet (slice P2): each row is shown as a line of text")
		return b.table(blk, depth)
	}
	b.unsupported("block:"+blk.Kind(), blk.Pos(), "a "+blk.Kind()+" is not supported and is left out")
	return nil
}

var spaces = regexp.MustCompile(`\s+`)

// paragraph sets inline text; a hard line break starts a paragraph of its own
// with no space before it.
func (b *builder) paragraph(in ast.Inlines, depth int) error {
	th := b.th
	segments := splitBreaks(in)
	for i, seg := range segments {
		items := b.inlines(seg)
		if len(items) == 0 {
			continue
		}
		vl, err := b.format(items, frontend.TypesettingSettings{frontend.SettingColor: string(th.Base.Color)},
			th.Base.Font, th.Base.Size.SP, th.Base.Leading.SP, b.width-b.indent(depth), b.alignment())
		if err != nil {
			return err
		}
		after := th.Base.SpaceAfter.SP
		if i < len(segments)-1 {
			after = 0
		}
		b.add(vl, 0, after, b.indent(depth))
	}
	return nil
}

func splitBreaks(in ast.Inlines) []ast.Inlines {
	var out []ast.Inlines
	var cur ast.Inlines
	for _, n := range in {
		if _, ok := n.(*ast.LineBreak); ok {
			out, cur = append(out, cur), nil
			continue
		}
		cur = append(cur, n)
	}
	return append(out, cur)
}

func (b *builder) rule(depth int) error {
	r := node.NewRule()
	r.Width, r.Height = b.width-b.indent(depth), bag.MustSP("0.5pt")
	b.add(node.Vpack(node.Hpack(r)), bag.MustSP("6pt"), bag.MustSP("10pt"), b.indent(depth))
	return nil
}

func (b *builder) blockNode(blk *ast.BlockNode, depth int) error {
	switch blk.Name {
	case "listing", "literal", "pass", "stem":
		return b.code(blk.Lines, depth)
	case "admonition":
		b.unsupported("admonition", blk.Span, "admonitions are set as a label above their text (slice P3)")
		label := ast.Inlines{&ast.Strong{Content: ast.Inlines{&ast.Text{Value: strings.ToUpper(blk.Style)}}}}
		if err := b.paragraph(label, depth); err != nil {
			return err
		}
		return b.sequence(blk.Blocks, depth)
	case "quote", "verse":
		b.unsupported(blk.Name, blk.Span, "quotes and verse are set as indented paragraphs (slice P3)")
		return b.sequence(blk.Blocks, depth+1)
	case "example", "sidebar", "open":
		b.unsupported(blk.Name, blk.Span, "example, sidebar and open blocks are set as plain content (slice P3)")
	default:
		b.unsupported("block:"+blk.Name, blk.Span, "the "+blk.Name+" block is not supported: its content is shown")
	}
	return b.sequence(blk.Blocks, depth)
}

// code sets verbatim text in the monospace font on a background.
func (b *builder) code(text string, depth int) error {
	c := b.th.Code
	text = strings.TrimRight(text, "\n")
	if text == "" {
		return nil
	}
	vl, err := b.format([]any{text}, frontend.TypesettingSettings{
		frontend.SettingPreserveWhitespace: true,
		frontend.SettingBackgroundColor:    string(c.Background),
		frontend.SettingColor:              string(c.Color),
	}, c.Font, c.Size.SP, c.Leading.SP, b.width-b.indent(depth), frontend.HAlignLeft)
	if err != nil {
		return err
	}
	b.add(vl, 0, c.SpaceAfter.SP, b.indent(depth))
	return nil
}

func (b *builder) list(l *ast.List, depth int) error {
	for i, it := range l.Items {
		marker := "• "
		switch l.Variant {
		case "ordered":
			marker = strconv.Itoa(i+1) + ". "
		case "description":
			marker = ""
		}
		if l.Variant != "ordered" && l.Variant != "unordered" && l.Variant != "description" {
			marker = "<" + strconv.Itoa(i+1) + "> " // callout list
		}
		if it.Checked != nil {
			marker = map[bool]string{true: "[x] ", false: "[ ] "}[*it.Checked]
		}
		for _, term := range it.Terms {
			t := ast.Inlines{&ast.Strong{Content: term}}
			if err := b.paragraph(t, depth); err != nil {
				return err
			}
		}
		rest := it.Blocks
		first := depth
		if len(rest) > 0 {
			if p, ok := rest[0].(*ast.Paragraph); ok && marker != "" {
				in := append(ast.Inlines{&ast.Text{Value: marker}}, p.Content...)
				if err := b.paragraph(in, first); err != nil {
					return err
				}
				rest = rest[1:]
			} else if marker != "" {
				if err := b.paragraph(ast.Inlines{&ast.Text{Value: marker}}, first); err != nil {
					return err
				}
			}
		}
		if err := b.sequence(rest, depth+1); err != nil {
			return err
		}
	}
	return nil
}

// table sets each row as a line of text, the cells apart by a bar.
func (b *builder) table(t *ast.Table, depth int) error {
	rows := slicesConcat(t.Header, t.Body, t.Footer)
	for _, r := range rows {
		var cells []string
		for _, c := range r.Cells {
			cells = append(cells, blocksText(c.Blocks))
		}
		in := ast.Inlines{&ast.Text{Value: strings.Join(cells, " | ")}}
		if err := b.paragraph(in, depth); err != nil {
			return err
		}
	}
	return nil
}

func slicesConcat(rs ...[]*ast.Row) []*ast.Row {
	var out []*ast.Row
	for _, r := range rs {
		out = append(out, r...)
	}
	return out
}

// blocksText is the text of the paragraphs and verbatim blocks in bs.
func blocksText(bs ast.Blocks) string {
	var parts []string
	for _, blk := range bs {
		switch blk := blk.(type) {
		case *ast.Paragraph:
			parts = append(parts, ast.PlainText(blk.Content))
		case *ast.BlockNode:
			parts = append(parts, blk.Lines, blocksText(blk.Blocks))
		}
	}
	return strings.TrimSpace(strings.Join(parts, " "))
}

// inlines converts inline nodes to the items of a Text.
func (b *builder) inlines(in ast.Inlines) []any {
	var out []any
	for _, n := range in {
		out = append(out, b.inline(n)...)
	}
	return out
}

func (b *builder) span(settings frontend.TypesettingSettings, in ast.Inlines) []any {
	t := frontend.NewText()
	for k, v := range settings {
		t.Settings[k] = v
	}
	t.Items = b.inlines(in)
	if len(t.Items) == 0 {
		return nil
	}
	return []any{t}
}

func (b *builder) inline(n ast.Inline) []any {
	th := b.th
	switch n := n.(type) {
	case *ast.Text:
		s := spaces.ReplaceAllString(n.Value, " ")
		if s == "" {
			return nil
		}
		return []any{s}
	case *ast.Strong:
		return b.span(frontend.TypesettingSettings{frontend.SettingFontWeight: frontend.FontWeight700}, n.Content)
	case *ast.Emphasis:
		return b.span(frontend.TypesettingSettings{frontend.SettingStyle: frontend.FontStyleItalic}, n.Content)
	case *ast.Monospace:
		return b.span(frontend.TypesettingSettings{
			frontend.SettingFontFamily: b.fam[th.Code.Font],
			frontend.SettingSize:       th.Base.Size.SP * 9 / 10,
		}, n.Content)
	case *ast.Mark:
		return b.span(frontend.TypesettingSettings{frontend.SettingBackgroundColor: "#ffff99"}, n.Content)
	case *ast.Superscript:
		return b.span(frontend.TypesettingSettings{
			frontend.SettingSize: th.Base.Size.SP * 7 / 10, frontend.SettingYOffset: th.Base.Size.SP * 35 / 100}, n.Content)
	case *ast.Subscript:
		return b.span(frontend.TypesettingSettings{
			frontend.SettingSize: th.Base.Size.SP * 7 / 10, frontend.SettingYOffset: -th.Base.Size.SP * 15 / 100}, n.Content)
	case *ast.Link:
		content := n.Content
		if len(content) == 0 {
			content = ast.Inlines{&ast.Text{Value: n.Target}}
		}
		return b.span(frontend.TypesettingSettings{
			frontend.SettingColor:              "#2156a5",
			frontend.SettingTextDecorationLine: frontend.TextDecorationUnderline,
			frontend.SettingHyperlink:          document.Hyperlink{URI: n.Target},
		}, content)
	case *ast.Xref:
		if len(n.Content) > 0 {
			return b.inlines(n.Content)
		}
		return []any{n.Target}
	case *ast.Image:
		return []any{"[" + n.Alt + "]"}
	case *ast.Footnote:
		num := n.Number
		if len(n.Content) > 0 {
			b.notes = append(b.notes, note{num, n.Content})
		}
		sup := &ast.Superscript{Content: ast.Inlines{&ast.Text{Value: strconv.Itoa(num)}}}
		return b.inline(sup)
	case *ast.Passthrough:
		return []any{n.Value}
	case *ast.Stem:
		return []any{n.Value}
	case *ast.IndexTerm:
		if n.Visible {
			return []any{strings.Join(n.Terms, ", ")}
		}
	case *ast.Anchor:
	default:
		return []any{ast.PlainText(ast.Inlines{n})}
	}
	return nil
}

// endnotes sets the footnotes after the text (footnotes at the page foot come
// in slice P4).
func (b *builder) endnotes() error {
	if len(b.notes) == 0 {
		return nil
	}
	b.unsupported("footnote", ast.Span{}, "footnotes are set at the end of the document (slice P4)")
	head := ast.Inlines{&ast.Strong{Content: ast.Inlines{&ast.Text{Value: "Notes"}}}}
	if err := b.paragraph(head, 0); err != nil {
		return err
	}
	for _, n := range b.notes {
		in := append(ast.Inlines{&ast.Text{Value: strconv.Itoa(n.number) + ". "}}, n.content...)
		if err := b.paragraph(in, 0); err != nil {
			return err
		}
	}
	return nil
}

type note struct {
	number  int
	content ast.Inlines
}
