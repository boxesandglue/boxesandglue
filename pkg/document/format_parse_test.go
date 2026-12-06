package document

import "testing"

func TestParseFormat(t *testing.T) {
	cases := []struct {
		in     string
		want   Format
		wantOK bool
	}{
		{"", Format{}, true},
		{"PDF", Format{}, true},
		{"pdf", Format{}, true},
		{"PDF/A-3b", FormatPDFA3b, true},
		{"  pdf/a-3B  ", FormatPDFA3b, true},
		{"PDF/UA", FormatPDFUA, true},
		{"PDF/UA-1", FormatPDFUA, true},
		{"PDF/UA-2", FormatPDFUA2, true},
		{"PDF/A-3b, PDF/UA-1", Format{PDFA: &PDFAConf{3, PDFALevelB}, PDFUA: &PDFUAConf{1, "2014"}}, true},
		{"PDF/X-4", Format{}, false}, // PDF/X is not supported
		{"PDF/Z-99", Format{}, false},
		{"PDF/A-3b, gibberish", Format{}, false},
	}
	for _, c := range cases {
		got, err := ParseFormat(c.in)
		if c.wantOK && err != nil {
			t.Errorf("ParseFormat(%q): unexpected error: %v", c.in, err)
			continue
		}
		if !c.wantOK {
			if err == nil {
				t.Errorf("ParseFormat(%q): want error, got %v", c.in, got)
			}
			continue
		}
		if got.IsPDFA() != c.want.IsPDFA() || got.IsPDFUA() != c.want.IsPDFUA() {
			t.Errorf("ParseFormat(%q): sub-conformance presence mismatch: got %+v, want %+v", c.in, got, c.want)
		}
		if got.IsPDFA() && (got.PDFA.Part != c.want.PDFA.Part || got.PDFA.Level != c.want.PDFA.Level) {
			t.Errorf("ParseFormat(%q): PDFA mismatch: got %+v, want %+v", c.in, got.PDFA, c.want.PDFA)
		}
		if got.IsPDFUA() && (got.PDFUA.Part != c.want.PDFUA.Part || got.PDFUA.Rev != c.want.PDFUA.Rev) {
			t.Errorf("ParseFormat(%q): PDFUA mismatch: got %+v, want %+v", c.in, got.PDFUA, c.want.PDFUA)
		}
	}
}

func TestFormatStringRoundTrip(t *testing.T) {
	cases := []Format{
		FormatPDF,
		FormatPDFA3b,
		FormatPDFUA,
		FormatPDFUA2,
		{PDFA: &PDFAConf{3, PDFALevelB}, PDFUA: &PDFUAConf{1, "2014"}},
	}
	for _, c := range cases {
		s := c.String()
		got, err := ParseFormat(s)
		if err != nil {
			t.Errorf("round-trip of %+v via %q failed: %v", c, s, err)
			continue
		}
		if got.String() != s {
			t.Errorf("round-trip diverged: %q → %q", s, got.String())
		}
	}
}

func TestParseFormatRejectsUA2WithPDF1x(t *testing.T) {
	for _, s := range []string{
		"PDF/A-3b, PDF/UA-2",
		"PDF/UA-2, PDF/A-3b",
	} {
		if f, err := ParseFormat(s); err == nil {
			t.Errorf("ParseFormat(%q) = %v, want an error", s, f)
		}
	}
	if _, err := ParseFormat("PDF/A-3b, PDF/UA-1"); err != nil {
		t.Errorf("PDF/UA-1 stays combinable with PDF/A-3b: %v", err)
	}
}

func TestParseFormatAxes(t *testing.T) {
	for _, c := range []struct {
		ua, a   string
		want    string
		wantErr bool
	}{
		{"", "", "PDF", false},
		{"none", "NONE", "PDF", false},
		{"1", "3b", "PDF/A-3b, PDF/UA-1", false},
		{"2", "", "PDF/UA-2", false},
		{"2", "3b", "", true}, // UA-2 wants PDF 2.0, A-3 is PDF 1.7
		{"3", "", "", true},
		{"", "1a", "", true},
	} {
		got, err := ParseFormatAxes(c.ua, c.a)
		if (err != nil) != c.wantErr {
			t.Errorf("ParseFormatAxes(%q, %q): err = %v, want error %t", c.ua, c.a, err, c.wantErr)
			continue
		}
		if err == nil && got.String() != c.want {
			t.Errorf("ParseFormatAxes(%q, %q) = %q, want %q", c.ua, c.a, got, c.want)
		}
	}
}
