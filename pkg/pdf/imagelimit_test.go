package pdf

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"testing"
)

// pngHeaderOnly is a PNG of a few dozen bytes whose header claims w x h pixels.
func pngHeaderOnly(w, h uint32) []byte {
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:], w)
	binary.BigEndian.PutUint32(ihdr[4:], h)
	ihdr[8], ihdr[9] = 8, 6 // 8 bits, RGBA
	var b bytes.Buffer
	b.WriteString("\x89PNG\r\n\x1a\n")
	for _, c := range []struct {
		name string
		data []byte
	}{{"IHDR", ihdr}, {"IDAT", nil}, {"IEND", nil}} {
		_ = binary.Write(&b, binary.BigEndian, uint32(len(c.data)))
		b.WriteString(c.name)
		b.Write(c.data)
		_ = binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(append([]byte(c.name), c.data...)))
	}
	return b.Bytes()
}

// A small file must not make the loader allocate memory for the size its
// header claims: 60,000 x 60,000 RGBA pixels are 14 GB.
func TestLoadImageRefusesHugeDimensions(t *testing.T) {
	pw := NewPDFWriter(&bytes.Buffer{})
	_, err := pw.LoadImageFromReader(bytes.NewReader(pngHeaderOnly(60000, 60000)), "/MediaBox", 1)
	if !errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("err = %v, want ErrImageTooLarge", err)
	}
}

func TestLoadImageAcceptsLimitSize(t *testing.T) {
	pw := NewPDFWriter(&bytes.Buffer{})
	// within the limit, the header is accepted and the missing data is the error
	_, err := pw.LoadImageFromReader(bytes.NewReader(pngHeaderOnly(100, 100)), "/MediaBox", 1)
	if errors.Is(err, ErrImageTooLarge) {
		t.Fatalf("100 x 100 refused: %v", err)
	}
}

func TestReadBytesDoesNotTrustTheLength(t *testing.T) {
	got, err := readBytes(bytes.NewReader([]byte("abc")), 3)
	if err != nil || string(got) != "abc" {
		t.Fatalf("readBytes = %q, %v", got, err)
	}
	if _, err := readBytes(bytes.NewReader([]byte("abc")), 1<<31); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("short data: err = %v, want ErrUnexpectedEOF", err)
	}
	if _, err := readBytes(bytes.NewReader(nil), -1); err == nil {
		t.Error("negative length: no error")
	}
}
