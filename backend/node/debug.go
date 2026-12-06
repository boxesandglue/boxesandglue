package node

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"os"
	"sort"
)

// dump encodes the node list as indented XML.
func dump(n Node) (string, error) {
	w := new(bytes.Buffer)
	enc := xml.NewEncoder(w)
	enc.Indent("", "    ")
	err := debugNode(n, enc)
	if err == nil {
		err = enc.Flush()
	}
	return w.String(), err
}

// Debug shows node list debug output.
func Debug(n Node) {
	s, err := dump(n)
	if err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "node debug:", err)
	}
	_, _ = fmt.Fprintln(os.Stdout, s)
}

// DebugToString returns node list debug output. If the list cannot be
// shown, the output ends in an XML comment with the reason.
func DebugToString(n Node) string {
	s, err := dump(n)
	if err != nil {
		s += fmt.Sprintf("<!-- node debug: %v -->", err)
	}
	return s + "\n"
}

// DebugToFile writes an XML file with the node list.
func DebugToFile(n Node, fn string) error {
	s, err := dump(n)
	if err != nil {
		return err
	}
	return os.WriteFile(fn, []byte(s), 0o600)
}

type kv struct {
	value any
	key   string
}

func encodeAttributes(enc *xml.Encoder, start *xml.StartElement, attributes []kv, extraAttributes H) error {
	for _, attr := range attributes {
		start.Attr = append(start.Attr, xml.Attr{
			Name:  xml.Name{Local: attr.key},
			Value: fmt.Sprint(attr.value),
		})
	}
	keys := make([]string, 0, len(extraAttributes))
	for k := range extraAttributes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		// The H map is an open namespace (callers may set any key, e.g.
		// "id"), so prefix its entries to keep them from clashing with
		// the typed attributes above.
		start.Attr = append(start.Attr, xml.Attr{
			Name:  xml.Name{Local: "attr-" + k},
			Value: fmt.Sprintf("%v", extraAttributes[k]),
		})
	}
	return enc.EncodeToken(*start)
}

func debugNode(n Node, enc *xml.Encoder) error {
	for e := n; e != nil; e = e.Next() {
		start := xml.StartElement{Name: xml.Name{Local: e.Name()}}
		attrs, extra := e.DebugAttributes()
		if err := encodeAttributes(enc, &start, attrs, extra); err != nil {
			return err
		}
		var err error
		switch v := e.(type) {
		case *HList:
			err = debugNode(v.List, enc)
		case *VList:
			err = debugNode(v.List, enc)
		}
		if err != nil {
			return err
		}
		if err := enc.EncodeToken(start.End()); err != nil {
			return err
		}
	}
	return nil
}
