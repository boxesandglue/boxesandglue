package pdf

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/dihedron/galley/pkg/render/pdf/fonts"
	"github.com/dihedron/galley/pkg/typeset/bag"
)

//go:embed default-theme.yaml
var defaultTheme []byte

// Length is a size in points, read from "12pt", "5mm", "2cm" or "1in".
type Length struct {
	SP bag.ScaledPoint
}

// UnmarshalYAML implements yaml.Unmarshaler.
func (l *Length) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	sp, err := parseLength(s)
	if err != nil {
		return fmt.Errorf("line %d, column %d: %w", n.Line, n.Column, err)
	}
	l.SP = sp
	return nil
}

func parseLength(s string) (bag.ScaledPoint, error) {
	s = strings.TrimSpace(s)
	for _, unit := range []string{"pt", "mm", "cm", "in"} {
		num, ok := strings.CutSuffix(s, unit)
		if !ok {
			continue
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(num), 64)
		if err != nil || v < 0 || v > 10000 {
			return 0, fmt.Errorf("%q is not a length: write a number from 0 to 10000 and a unit (pt, mm, cm, in)", s)
		}
		sp, err := bag.SP(strconv.FormatFloat(v, 'f', -1, 64) + unit)
		if err != nil {
			return 0, fmt.Errorf("%q is not a length: %v", s, err)
		}
		return sp, nil
	}
	return 0, fmt.Errorf("%q is not a length: write a number and a unit (pt, mm, cm, in)", s)
}

// Color is an RGB colour, read from "#rrggbb".
type Color string

// UnmarshalYAML implements yaml.Unmarshaler.
func (c *Color) UnmarshalYAML(n *yaml.Node) error {
	var s string
	if err := n.Decode(&s); err != nil {
		return err
	}
	if len(s) != 7 || s[0] != '#' {
		return fmt.Errorf("line %d, column %d: %q is not a colour: write \"#rrggbb\"", n.Line, n.Column, s)
	}
	if _, err := strconv.ParseUint(s[1:], 16, 32); err != nil {
		return fmt.Errorf("line %d, column %d: %q is not a colour: write \"#rrggbb\"", n.Line, n.Column, s)
	}
	*c = Color(strings.ToLower(s))
	return nil
}

// Theme is the look of the PDF output.
type Theme struct {
	Page struct {
		Size   string `yaml:"size"`
		Margin struct {
			Top, Right, Bottom, Left Length
		} `yaml:"margin"`
	} `yaml:"page"`
	Fonts struct {
		Serif string `yaml:"serif"`
		Sans  string `yaml:"sans"`
		Mono  string `yaml:"mono"`
	} `yaml:"fonts"`
	Base struct {
		Font       string `yaml:"font"`
		Size       Length `yaml:"size"`
		Leading    Length `yaml:"leading"`
		Color      Color  `yaml:"color"`
		Align      string `yaml:"align"`
		SpaceAfter Length `yaml:"space-after"`
	} `yaml:"base"`
	Heading struct {
		Font   string  `yaml:"font"`
		Color  Color   `yaml:"color"`
		Levels []Level `yaml:"levels"`
	} `yaml:"heading"`
	Title struct {
		Font       string `yaml:"font"`
		Color      Color  `yaml:"color"`
		Size       Length `yaml:"size"`
		Leading    Length `yaml:"leading"`
		SpaceAfter Length `yaml:"space-after"`
	} `yaml:"title"`
	Code struct {
		Font       string `yaml:"font"`
		Size       Length `yaml:"size"`
		Leading    Length `yaml:"leading"`
		Color      Color  `yaml:"color"`
		Background Color  `yaml:"background"`
		SpaceAfter Length `yaml:"space-after"`
	} `yaml:"code"`
	List struct {
		Indent Length `yaml:"indent"`
		Space  Length `yaml:"space"`
	} `yaml:"list"`
	Footer struct {
		Size     Length `yaml:"size"`
		Color    Color  `yaml:"color"`
		Distance Length `yaml:"distance"`
	} `yaml:"footer"`
}

// Level is the look of the headings of one level.
type Level struct {
	Size        Length `yaml:"size"`
	Leading     Length `yaml:"leading"`
	SpaceBefore Length `yaml:"space-before"`
	SpaceAfter  Length `yaml:"space-after"`
}

var pageSizes = map[string][2]string{
	"a3": {"297mm", "420mm"}, "a4": {"210mm", "297mm"}, "a5": {"148mm", "210mm"},
	"letter": {"8.5in", "11in"}, "legal": {"8.5in", "14in"},
}

// pageSize returns the width and height of the page.
func (t *Theme) pageSize() (w, h bag.ScaledPoint, err error) {
	if dims, ok := pageSizes[strings.ToLower(strings.TrimSpace(t.Page.Size))]; ok {
		w, _ = parseLength(dims[0])
		h, _ = parseLength(dims[1])
		return w, h, nil
	}
	ws, hs, ok := strings.Cut(strings.ToLower(t.Page.Size), "x")
	if !ok {
		return 0, 0, fmt.Errorf("%q is not a page size: use A3, A4, A5, Letter, Legal or a size like 210mm x 297mm", t.Page.Size)
	}
	if w, err = parseLength(ws); err == nil {
		h, err = parseLength(hs)
	}
	if err != nil || w < bag.MustSP("50mm") || h < bag.MustSP("50mm") {
		return 0, 0, fmt.Errorf("%q is not a page size: each side is 50mm or more", t.Page.Size)
	}
	return w, h, nil
}

// load reads a theme: the default one, changed by data (nil for none).
func load(data []byte) (*Theme, error) {
	t := &Theme{}
	if err := yaml.Unmarshal(defaultTheme, t); err != nil {
		return nil, fmt.Errorf("the default theme is broken: %w", err)
	}
	if len(data) == 0 {
		return t, nil
	}
	dec := yaml.NewDecoder(strings.NewReader(string(data)))
	dec.KnownFields(true)
	// the levels list is replaced as a whole by a theme that has one; keep the
	// default entries a short list does not reach
	defaults := append([]Level(nil), t.Heading.Levels...)
	t.Heading.Levels = nil
	if err := dec.Decode(t); err != nil && err.Error() != "EOF" {
		return nil, err
	}
	for i := len(t.Heading.Levels); i < len(defaults); i++ {
		t.Heading.Levels = append(t.Heading.Levels, defaults[i])
	}
	return t, t.validate()
}

func (t *Theme) validate() error {
	if _, _, err := t.pageSize(); err != nil {
		return err
	}
	for _, c := range []struct{ name, v string }{{"base.font", t.Base.Font}, {"heading.font", t.Heading.Font}, {"title.font", t.Title.Font}, {"code.font", t.Code.Font}} {
		if c.v != "serif" && c.v != "sans" && c.v != "mono" {
			return fmt.Errorf("%s is %q: use serif, sans or mono", c.name, c.v)
		}
	}
	for _, c := range []struct{ name, v string }{{"fonts.serif", t.Fonts.Serif}, {"fonts.sans", t.Fonts.Sans}, {"fonts.mono", t.Fonts.Mono}} {
		if _, ok := fonts.Family(c.v); !ok {
			return fmt.Errorf("%s is %q: the families that ship with galley are %s", c.name, c.v, strings.Join(fonts.Names(), ", "))
		}
	}
	if t.Base.Align != "left" && t.Base.Align != "justify" {
		return fmt.Errorf("base.align is %q: use left or justify", t.Base.Align)
	}
	if len(t.Heading.Levels) > 6 {
		return fmt.Errorf("heading.levels has %d entries: levels 0 to 5 are six", len(t.Heading.Levels))
	}
	for _, c := range []struct {
		name string
		l    Length
	}{{"base.size", t.Base.Size}, {"base.leading", t.Base.Leading}, {"code.size", t.Code.Size}, {"code.leading", t.Code.Leading}, {"footer.size", t.Footer.Size}, {"title.size", t.Title.Size}} {
		if c.l.SP <= 0 {
			return fmt.Errorf("%s must be more than 0", c.name)
		}
	}
	for i, l := range t.Heading.Levels {
		if l.Size.SP <= 0 || l.Leading.SP <= 0 {
			return fmt.Errorf("heading.levels[%d]: size and leading must be more than 0", i)
		}
	}
	return nil
}
