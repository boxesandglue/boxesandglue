package pdf

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// pdfWith builds a valid PDF of one empty page whose /Extra entry is body, with a
// correct cross-reference table.
func pdfWith(body string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	objs := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Count 1 /Kids [ 3 0 R ] >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 100 100] /Extra " + body + " >>",
		"<< /Unused true >>",
	}
	offsets := make([]int, len(objs))
	for i, o := range objs {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objs)+1, xref)
	return b.Bytes()
}

func TestPDFWithBuilderLoads(t *testing.T) {
	pw := NewPDFWriter(&bytes.Buffer{})
	if _, err := pw.LoadImageFromReader(bytes.NewReader(pdfWith("<< /A 1 >>")), "/MediaBox", 1); err != nil {
		t.Fatalf("the builder makes a PDF that does not load: %v", err)
	}
}

// A PDF whose objects nest 3 million arrays or dictionaries deep must come
// back as an error: a Go stack overflow is fatal and no recover catches it.
func TestLoadImagePDFDeepNesting(t *testing.T) {
	const n = 3_000_000
	for name, nest := range map[string]string{
		"arrays": strings.Repeat("[", n) + strings.Repeat("]", n),
		"dicts":  strings.Repeat("<</A ", n) + "1" + strings.Repeat(">>", n),
	} {
		t.Run(name, func(t *testing.T) {
			pw := NewPDFWriter(&bytes.Buffer{})
			_, err := pw.LoadImageFromReader(bytes.NewReader(pdfWith(nest)), "/MediaBox", 1)
			if err == nil {
				t.Error("no error for the nested object")
			}
		})
	}
}
