package pdf

import (
	"errors"
	"io"
	"testing"
)

// failOnce fails the nth write and succeeds before and after: a flaky
// device or network file system, not a full disk.
type failOnce struct {
	n, calls int
}

var errFlaky = errors.New("flaky write")

func (w *failOnce) Write(p []byte) (int, error) {
	w.calls++
	if w.calls == w.n {
		return 0, errFlaky
	}
	return len(p), nil
}

// A write that fails in the middle of the file must not end in success,
// whatever the writes after it do: the file would be damaged.
func TestFinishReportsAnEarlierWriteError(t *testing.T) {
	var total int
	{
		w := &failOnce{}
		pw := onePage(w)
		if err := pw.Finish(); err != nil {
			t.Fatal(err)
		}
		total = w.calls
	}
	if total < 5 {
		t.Fatalf("only %d writes in a small document", total)
	}
	for n := 1; n <= total; n++ {
		w := &failOnce{n: n}
		pw := onePage(w)
		if err := pw.Finish(); !errors.Is(err, errFlaky) {
			t.Errorf("write %d of %d failed, Finish returned %v", n, total, err)
		}
	}
}

func onePage(w io.Writer) *PDF {
	pw := NewPDFWriter(w)
	content := pw.NewObject()
	content.Data.WriteString("0 0 m 10 10 l S")
	pw.AddPage(content, 0)
	return pw
}
