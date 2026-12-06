package fonts

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func readSums(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("SHA256SUMS")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestFilesMatchTheirChecksums(t *testing.T) {
	sums := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(readSums(t)), "\n") {
		f := strings.Fields(line)
		sums[f[1]] = f[0]
	}
	if len(sums) != 10 {
		t.Fatalf("%d checksums, want 10", len(sums))
	}
	for name, want := range sums {
		data, err := files.ReadFile(name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		got := sha256.Sum256(data)
		if hex.EncodeToString(got[:]) != want {
			t.Errorf("%s was changed: the OFL reserves the font names, keep the files as the Noto project published them", name)
		}
	}
}

func TestFamilies(t *testing.T) {
	for _, name := range Names() {
		faces, ok := Family(name)
		if !ok || len(faces) < 2 || faces[0].Bold || faces[0].Italic {
			t.Errorf("%s: %d faces, regular first: %v", name, len(faces), ok)
		}
		for _, f := range faces {
			if !bytes.HasPrefix(f.Data, []byte{0, 1, 0, 0}) { // TrueType
				t.Errorf("%s: not a TrueType file", name)
			}
		}
	}
	if _, ok := Family("Comic Sans"); ok {
		t.Error("unknown family found")
	}
	if mono, _ := Family("Noto Sans Mono"); len(mono) != 2 {
		t.Error("Noto Sans Mono has no italic")
	}
	if !bytes.Contains(License(), []byte("SIL OPEN FONT LICENSE")) {
		t.Error("licence text missing")
	}
}
