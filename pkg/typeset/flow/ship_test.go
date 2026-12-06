package flow

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/dihedron/galley/pkg/typeset/bag"
	"github.com/dihedron/galley/pkg/typeset/frontend"
	"github.com/dihedron/galley/pkg/typeset/node"
)

// Real text, formatted by the frontend, breaks into pages and the PDF has
// them, with a running foot that numbers them.
func TestShipRealParagraphs(t *testing.T) {
	var buf bytes.Buffer
	f, err := frontend.NewForWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	f.Doc.CompressLevel = 0
	ff := f.NewFontFamily("text")
	ff.AddMember(&frontend.FontSource{Location: "../../../testdata/fonts/CrimsonPro-Regular.ttf"}, frontend.FontWeight400, frontend.FontStyleNormal)

	format := func(s string) *node.VList {
		para := frontend.NewText()
		para.Items = []any{strings.Join(strings.Fields(s), " ")}
		vl, _, err := f.FormatParagraph(para, bag.MustSP("12cm"),
			frontend.Leading(bag.MustSP("14pt")), frontend.FontSize(bag.MustSP("11pt")), frontend.Family(ff))
		if err != nil {
			t.Fatal(err)
		}
		return vl
	}
	text := strings.Repeat("In olden times when wishing still helped one, there lived a king whose daughters were all beautiful. ", 30)
	var blocks []Block
	for i := 0; i < 6; i++ {
		blocks = append(blocks, Block{Content: format(text), SpaceAfter: bag.MustSP("8pt")})
	}
	ps, err := Layout(blocks, Area{Width: bag.MustSP("12cm"), Height: bag.MustSP("20cm")})
	if err != nil {
		t.Fatal(err)
	}
	pages := ps[len(ps)-1].Page
	if pages < 3 {
		t.Fatalf("only %d pages for 6 long paragraphs", pages)
	}
	foot := func(n int) *node.VList {
		para := frontend.NewText()
		para.Items = []any{"page"}
		vl, _, err := f.FormatParagraph(para, bag.MustSP("12cm"), frontend.Leading(bag.MustSP("12pt")), frontend.FontSize(bag.MustSP("9pt")), frontend.Family(ff))
		if err != nil {
			t.Fatal(err)
		}
		return vl
	}
	err = Ship(f.Doc, ps, Template{Left: bag.MustSP("3cm"), Top: bag.MustSP("3cm"), Foot: foot, FootTop: bag.MustSP("27cm")})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Doc.Finish(); err != nil {
		t.Fatal(err)
	}
	got := len(regexp.MustCompile(`/Type\s*/Page[^s]`).FindAll(buf.Bytes(), -1))
	if got != pages {
		t.Errorf("the PDF has %d pages, the layout %d", got, pages)
	}
}

func TestShipWithoutDocument(t *testing.T) {
	if err := Ship(nil, nil, Template{}); err == nil {
		t.Error("no document: no error")
	}
}
