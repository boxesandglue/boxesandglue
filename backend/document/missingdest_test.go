package document

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/boxesandglue/boxesandglue/backend/bag"
	"github.com/boxesandglue/boxesandglue/backend/node"
)

// localLinkTo is a line with a link to the destination target and, if dest is
// not empty, a destination of that name.
func localLinkTo(target, dest string) *node.VList {
	start := node.NewStartStop()
	start.Action = node.ActionHyperlink
	start.Value = &Hyperlink{Local: target}
	line := linkLine(start)
	if dest != "" {
		d := node.NewStartStop()
		d.Action = node.ActionDest
		d.Value = dest
		line.List = node.InsertBefore(line.List, line.List, d)
	}
	return vbox(line)
}

// An internal link to a destination that the document does not have leads
// nowhere, and under PDF/UA-2 it has no structure destination. Finish warns
// once per name; a link to a destination that exists is quiet.
func TestLinkToMissingDestinationWarns(t *testing.T) {
	for _, tc := range []struct {
		name   string
		format Format
		dest   string
		warn   bool
	}{
		{"missing", FormatPDF, "", true},
		{"missing UA-2", FormatPDFUA2, "", true},
		{"present", FormatPDF, "target", false},
		{"present UA-2", FormatPDFUA2, "target", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			old := bag.Logger
			defer bag.SetLogger(old)
			bag.SetLogger(slog.New(slog.NewTextHandler(&buf, nil)))
			opacityPDF(t, tc.format, vbox(localLinkTo("target", tc.dest), localLinkTo("target", "")))
			n := strings.Count(buf.String(), "destination that does not exist")
			switch {
			case tc.warn && n != 1:
				t.Errorf("%d warnings, want 1 for the name:\n%s", n, buf.String())
			case !tc.warn && n != 0:
				t.Errorf("a warning for a destination that exists:\n%s", buf.String())
			}
			if tc.warn && !strings.Contains(buf.String(), "destination=target") {
				t.Errorf("the warning does not name the destination:\n%s", buf.String())
			}
		})
	}
}
