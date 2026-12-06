package ast

import (
	"encoding/json"
	"testing"
)

// Decode never panics, and what it accepts encodes and decodes to the same
// tree (specification §13: fuzz the tree decoding).
func FuzzDecode(f *testing.F) {
	b, _ := json.Marshal(sample())
	f.Add(b)
	f.Add([]byte(`{"type":"document"}`))
	f.Add([]byte(`{"type":"document","blocks":[{"type":"paragraph","content":[{"type":"text","value":"é"}]}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		doc, err := Decode(data)
		if err != nil {
			return
		}
		enc, err := json.Marshal(doc)
		if err != nil {
			t.Fatalf("an accepted tree does not encode: %v", err)
		}
		again, err := Decode(enc)
		if err != nil {
			t.Fatalf("an encoded tree does not decode: %v\n%s", err, enc)
		}
		// the encodings compare, not the trees: an empty map or list in the
		// input is the absent one in the output
		enc2, err := json.Marshal(again)
		if err != nil || string(enc2) != string(enc) {
			t.Fatalf("the round trip changed the tree:\n%s\n%s", enc, enc2)
		}
	})
}
