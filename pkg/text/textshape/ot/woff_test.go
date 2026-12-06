package ot

import (
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"os"
	"reflect"
	"sort"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/internal/testutil"
)

func readTestFont(t *testing.T, name string) []byte {
	t.Helper()
	path := testutil.FindTestFont(name)
	if path == "" {
		t.Skipf("%s not found", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// encodeWOFF wraps an sfnt into WOFF 1.0. Every other table stays
// uncompressed, so both storage forms are exercised.
func encodeWOFF(t *testing.T, sfnt *Font, flavor uint32) []byte {
	t.Helper()
	tags := make([]Tag, 0, len(sfnt.tables))
	for tag := range sfnt.tables {
		tags = append(tags, tag)
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i] < tags[j] })
	var body bytes.Buffer
	dir := make([]byte, 20*len(tags))
	offset := 44 + len(dir)
	for i, tag := range tags {
		data, _ := sfnt.TableData(tag)
		stored := data
		if i%2 == 0 {
			var z bytes.Buffer
			zw := zlib.NewWriter(&z)
			zw.Write(data)
			zw.Close()
			if z.Len() < len(data) {
				stored = z.Bytes()
			}
		}
		e := dir[20*i:]
		binary.BigEndian.PutUint32(e[0:], uint32(tag))
		binary.BigEndian.PutUint32(e[4:], uint32(offset+body.Len()))
		binary.BigEndian.PutUint32(e[8:], uint32(len(stored)))
		binary.BigEndian.PutUint32(e[12:], uint32(len(data)))
		body.Write(stored)
		for body.Len()%4 != 0 {
			body.WriteByte(0)
		}
	}
	hdr := make([]byte, 44)
	binary.BigEndian.PutUint32(hdr[0:], tagWOFF)
	binary.BigEndian.PutUint32(hdr[4:], flavor)
	binary.BigEndian.PutUint32(hdr[8:], uint32(44+len(dir)+body.Len()))
	binary.BigEndian.PutUint16(hdr[12:], uint16(len(tags)))
	return append(append(hdr, dir...), body.Bytes()...)
}

func TestWOFF1(t *testing.T) {
	for _, tc := range []struct {
		name   string
		flavor uint32
	}{
		{"Roboto-Regular.ttf", 0x00010000},
		{"SourceSansPro-Regular.otf", 0x4F54544F},
	} {
		t.Run(tc.name, func(t *testing.T) {
			orig, err := ParseFont(readTestFont(t, tc.name), 0)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := ParseFont(encodeWOFF(t, orig, tc.flavor), 0)
			if err != nil {
				t.Fatal(err)
			}
			compareTables(t, orig, decoded, nil)
			checkSfntChecksums(t, decoded)
		})
	}
}

// compareTables requires every table of want to be present in got with the
// same bytes, except the tables in skip.
func compareTables(t *testing.T, want, got *Font, skip map[Tag]bool) {
	t.Helper()
	if len(want.tables) != len(got.tables) {
		t.Errorf("got %d tables, want %d", len(got.tables), len(want.tables))
	}
	for tag := range want.tables {
		if skip[tag] {
			continue
		}
		a, _ := want.TableData(tag)
		b, err := got.TableData(tag)
		if err != nil {
			t.Errorf("table %s missing", tag)
			continue
		}
		if tag == TagHead {
			// checkSumAdjustment depends on the table layout of the file.
			a, b = bytes.Clone(a), bytes.Clone(b)
			copy(a[8:12], []byte{0, 0, 0, 0})
			copy(b[8:12], []byte{0, 0, 0, 0})
		}
		if !bytes.Equal(a, b) {
			t.Errorf("table %s differs", tag)
		}
	}
}

// checkSfntChecksums verifies the table checksums and the head
// checkSumAdjustment of a decoded font.
func checkSfntChecksums(t *testing.T, f *Font) {
	t.Helper()
	if got := sfntChecksum(f.data); got != 0xB1B0AFBA {
		t.Errorf("font checksum %08x, want b1b0afba", got)
	}
	numTables := int(binary.BigEndian.Uint16(f.data[4:]))
	for i := 0; i < numTables; i++ {
		rec := f.data[12+16*i:]
		tag := Tag(binary.BigEndian.Uint32(rec))
		data, _ := f.TableData(tag)
		if tag == TagHead {
			data = bytes.Clone(data)
			copy(data[8:12], []byte{0, 0, 0, 0})
		}
		if got, want := sfntChecksum(data), binary.BigEndian.Uint32(rec[4:]); got != want {
			t.Errorf("table %s checksum %08x, want %08x", tag, got, want)
		}
	}
}

// The WOFF2 files were made from the TrueType fonts next to them with
// woff2_compress from https://github.com/google/woff2, which transforms glyf
// and loca.
func TestWOFF2TrueType(t *testing.T) {
	for _, name := range []string{"Roboto-Regular", "AnekBangla-subset"} {
		t.Run(name, func(t *testing.T) {
			orig, err := ParseFont(readTestFont(t, name+".ttf"), 0)
			if err != nil {
				t.Fatal(err)
			}
			decoded, err := ParseFont(readTestFont(t, name+".woff2"), 0)
			if err != nil {
				t.Fatal(err)
			}
			// woff2_compress drops DSIG, a signature cannot survive the
			// transform anyway.
			delete(orig.tables, MakeTag('D', 'S', 'I', 'G'))
			compareTables(t, orig, decoded, map[Tag]bool{TagGlyf: true, TagLoca: true, TagHead: true})
			checkSfntChecksums(t, decoded)

			// The encoder sets bit 11 of head.flags ("font data has been
			// losslessly compressed"); everything else is unchanged.
			wantHead, _ := orig.TableData(TagHead)
			gotHead, _ := decoded.TableData(TagHead)
			wantHead, gotHead = bytes.Clone(wantHead), bytes.Clone(gotHead)
			for _, h := range [][]byte{wantHead, gotHead} {
				copy(h[8:12], []byte{0, 0, 0, 0})
				h[16] &^= 0x08
			}
			if !bytes.Equal(wantHead, gotHead) {
				t.Errorf("head differs")
			}

			compareGlyphs(t, orig, decoded)
		})
	}
}

// compareGlyphs compares every glyph of two TrueType fonts: header, contour
// end points and instructions byte by byte, the point data through the
// outline, since equal points can be encoded in more than one way.
func compareGlyphs(t *testing.T, want, got *Font) {
	t.Helper()
	wantFace, err := NewFace(want)
	if err != nil {
		t.Fatal(err)
	}
	gotFace, err := NewFace(got)
	if err != nil {
		t.Fatal(err)
	}
	wantGlyf, err := ParseGlyfFromFont(want)
	if err != nil {
		t.Fatal(err)
	}
	gotGlyf, err := ParseGlyfFromFont(got)
	if err != nil {
		t.Fatal(err)
	}
	composites, simple := 0, 0
	for gid := GlyphID(0); int(gid) < want.NumGlyphs(); gid++ {
		a, b := wantGlyf.GetGlyph(gid), gotGlyf.GetGlyph(gid)
		if a == nil || b == nil {
			t.Fatalf("glyph %d: missing", gid)
		}
		if a.NumberOfContours != b.NumberOfContours {
			t.Fatalf("glyph %d: %d contours, want %d", gid, b.NumberOfContours, a.NumberOfContours)
		}
		switch {
		case a.NumberOfContours < 0:
			composites++
			// Composite data is copied verbatim; only padding may differ.
			if !bytes.HasPrefix(b.Data, bytes.TrimRight(a.Data, "\x00")) {
				t.Errorf("composite glyph %d differs", gid)
			}
		case a.NumberOfContours > 0:
			simple++
			n := 10 + 2*int(a.NumberOfContours)
			n += 2 + int(binary.BigEndian.Uint16(a.Data[n:]))
			if !bytes.Equal(a.Data[:n], b.Data[:n]) {
				t.Errorf("glyph %d: header or instructions differ", gid)
			}
		}
		wo, _ := wantFace.GlyphOutline(gid)
		go_, _ := gotFace.GlyphOutline(gid)
		if !reflect.DeepEqual(wo, go_) {
			t.Errorf("glyph %d: outline differs", gid)
		}
	}
	if simple == 0 {
		t.Error("no simple glyphs compared")
	}
	t.Logf("%d simple, %d composite glyphs", simple, composites)
}

func TestWOFF2Hmtx(t *testing.T) {
	hhea := make([]byte, 36)
	binary.BigEndian.PutUint16(hhea[34:], 2) // numberOfHMetrics
	xMins := []int16{10, -20, 30, 40}
	// flags 3: no lsb arrays at all, advances 500 and 600
	got, err := reconstructHmtx([]byte{3, 0x01, 0xF4, 0x02, 0x58}, hhea, xMins, 12)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x01, 0xF4, 0, 10, 0x02, 0x58, 0xFF, 0xEC, 0, 30, 0, 40}
	if !bytes.Equal(got, want) {
		t.Errorf("got % x, want % x", got, want)
	}
	// flags 2: proportional lsbs present, monospaced ones from glyf
	got, err = reconstructHmtx([]byte{2, 0x01, 0xF4, 0x02, 0x58, 0, 1, 0, 2}, hhea, xMins, 12)
	if err != nil {
		t.Fatal(err)
	}
	want = []byte{0x01, 0xF4, 0, 1, 0x02, 0x58, 0, 2, 0, 30, 0, 40}
	if !bytes.Equal(got, want) {
		t.Errorf("got % x, want % x", got, want)
	}
}

func TestWOFFBase128(t *testing.T) {
	for _, tc := range []struct {
		in   []byte
		want uint32
		ok   bool
	}{
		{[]byte{0x3F}, 63, true},
		{[]byte{0x81, 0x00}, 128, true},
		{[]byte{0x8F, 0xFF, 0xFF, 0xFF, 0x7F}, 0xFFFFFFFF, true},
		{[]byte{0x80, 0x01}, 0, false},                   // leading zero
		{[]byte{0x90, 0x80, 0x80, 0x80, 0x00}, 0, false}, // overflow
		{[]byte{0x81}, 0, false},                         // truncated
	} {
		r := &woff2Reader{data: tc.in}
		got := r.base128()
		if (r.err == nil) != tc.ok || got != tc.want {
			t.Errorf("% x: got %d, err %v", tc.in, got, r.err)
		}
	}
}

// TestWOFFCorrupt feeds truncated and damaged files to the decoders. They
// must return errors, never panic.
func TestWOFFCorrupt(t *testing.T) {
	woff2 := readTestFont(t, "AnekBangla-subset.woff2")
	orig, err := ParseFont(readTestFont(t, "AnekBangla-subset.ttf"), 0)
	if err != nil {
		t.Fatal(err)
	}
	woff1 := encodeWOFF(t, orig, 0x00010000)
	for _, data := range [][]byte{woff1, woff2} {
		for n := 0; n < len(data); n += 7 {
			ParseFont(data[:n], 0)
		}
		for i := 4; i < len(data); i += 13 {
			damaged := bytes.Clone(data)
			damaged[i] ^= 0xA5
			ParseFont(damaged, 0)
		}
	}
}

// TestWOFF2CorruptGlyf damages the transformed glyf data behind the brotli
// layer, where byte flips in the file itself would only break the
// decompression.
func TestWOFF2CorruptGlyf(t *testing.T) {
	flavor, entries, raw, err := readWOFF2(readTestFont(t, "Roboto-Regular.woff2"))
	if err != nil {
		t.Fatal(err)
	}
	glyf := raw[TagGlyf]
	for i := 0; i < len(glyf); i += 97 {
		damaged := bytes.Clone(glyf)
		damaged[i] ^= 0xFF
		raw[TagGlyf] = damaged
		assembleWOFF2(flavor, entries, raw)
	}
	for n := 0; n < len(glyf); n += 1009 {
		raw[TagGlyf] = glyf[:n]
		if _, err := assembleWOFF2(flavor, entries, raw); err == nil {
			t.Errorf("glyf truncated to %d bytes: no error", n)
		}
	}
}
