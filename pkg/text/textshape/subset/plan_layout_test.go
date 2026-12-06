package subset

import (
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// testLangSys and testFeature describe a hand-built GSUBGPOS table.
type testLangSys struct {
	tag      string // empty for the default LangSys
	req      uint16
	features []uint16
}

type testScript struct {
	tag     string
	langSys []testLangSys // first entry with tag "" is the default
}

type testFeature struct {
	tag     string
	lookups []uint16
}

// buildLayoutTable serializes a GSUBGPOS 1.0 table without lookups (the
// LookupList holds lookupCount null offsets).
func buildLayoutTable(scripts []testScript, features []testFeature, lookupCount int) []byte {
	be := binary.BigEndian
	u16 := func(b []byte, v int) []byte { return be.AppendUint16(b, uint16(v)) }
	tag := func(b []byte, s string) []byte { return append(b, s...) }
	langSys := func(l testLangSys) []byte {
		b := u16(nil, 0)
		b = u16(b, int(l.req))
		b = u16(b, len(l.features))
		for _, f := range l.features {
			b = u16(b, int(f))
		}
		return b
	}

	// ScriptList
	var scriptTables [][]byte
	for _, s := range scripts {
		var def *testLangSys
		var recs []testLangSys
		for i := range s.langSys {
			if s.langSys[i].tag == "" {
				def = &s.langSys[i]
			} else {
				recs = append(recs, s.langSys[i])
			}
		}
		head := 4 + 6*len(recs)
		var body []byte
		b := []byte{}
		if def != nil {
			b = u16(b, head)
			body = append(body, langSys(*def)...)
		} else {
			b = u16(b, 0)
		}
		b = u16(b, len(recs))
		for _, r := range recs {
			b = tag(b, r.tag)
			b = u16(b, head+len(body))
			body = append(body, langSys(r)...)
		}
		scriptTables = append(scriptTables, append(b, body...))
	}
	scriptList := u16(nil, len(scripts))
	off := 2 + 6*len(scripts)
	for i, s := range scripts {
		scriptList = tag(scriptList, s.tag)
		scriptList = u16(scriptList, off)
		off += len(scriptTables[i])
	}
	for _, t := range scriptTables {
		scriptList = append(scriptList, t...)
	}

	// FeatureList
	featureList := u16(nil, len(features))
	off = 2 + 6*len(features)
	var featureBody []byte
	for _, f := range features {
		featureList = tag(featureList, f.tag)
		featureList = u16(featureList, off+len(featureBody))
		featureBody = u16(featureBody, 0)
		featureBody = u16(featureBody, len(f.lookups))
		for _, l := range f.lookups {
			featureBody = u16(featureBody, int(l))
		}
	}
	featureList = append(featureList, featureBody...)

	lookupList := u16(nil, lookupCount)
	for i := 0; i < lookupCount; i++ {
		lookupList = u16(lookupList, 0)
	}

	out := u16(nil, 1)
	out = u16(out, 0)
	out = u16(out, 10)
	out = u16(out, 10+len(scriptList))
	out = u16(out, 10+len(scriptList)+len(featureList))
	out = append(out, scriptList...)
	out = append(out, featureList...)
	return append(out, lookupList...)
}

func tagOf(s string) ot.Tag { return ot.MakeTag(s[0], s[1], s[2], s[3]) }

// testTable: DFLT has a default LangSys and a TRK LangSys with the same
// features; latn has a required feature. Feature 3 duplicates feature 0.
func testTable(t *testing.T) *layoutTable {
	t.Helper()
	data := buildLayoutTable(
		[]testScript{
			{tag: "DFLT", langSys: []testLangSys{
				{req: 0xFFFF, features: []uint16{0, 1}},
				{tag: "TRK ", req: 0xFFFF, features: []uint16{3, 1}},
			}},
			{tag: "latn", langSys: []testLangSys{
				{req: 2, features: []uint16{1, 3}},
			}},
		},
		[]testFeature{
			{"liga", []uint16{0}},
			{"kern", []uint16{1}},
			{"ccmp", []uint16{2}},
			{"liga", []uint16{0}},
			{"pref", nil},
		},
		3,
	)
	lt := parseLayoutTable(ot.TagGSUB, data)
	if lt == nil {
		t.Fatal("parseLayoutTable returned nil")
	}
	return lt
}

func TestParseLayoutTable(t *testing.T) {
	lt := testTable(t)
	if len(lt.scripts) != 2 || len(lt.features) != 5 || lt.lookupCount != 3 {
		t.Fatalf("scripts %d, features %d, lookups %d", len(lt.scripts), len(lt.features), lt.lookupCount)
	}
	if got := lt.scripts[0].langSysTags; !reflect.DeepEqual(got, []ot.Tag{tagOf("TRK ")}) {
		t.Errorf("DFLT langsys tags %v", got)
	}
	if lt.scripts[1].defaultLangSys.reqFeatureIndex != 2 {
		t.Errorf("latn required feature %d", lt.scripts[1].defaultLangSys.reqFeatureIndex)
	}
	if i, ok := lt.findScriptIndex(tagOf("latn")); !ok || i != 1 {
		t.Errorf("findScriptIndex(latn) = %d, %v", i, ok)
	}
	if _, ok := lt.findScriptIndex(tagOf("cyrl")); ok {
		t.Error("findScriptIndex(cyrl) found")
	}
}

func TestCollectFeatures(t *testing.T) {
	lt := testTable(t)
	all := lt.collectFeatures(nil, nil)
	if got := all.sorted(); !reflect.DeepEqual(got, []int{0, 1, 2, 3}) {
		t.Errorf("all features: %v", got)
	}
	// With a feature filter HarfBuzz does not add the required feature,
	// even when its tag passes the filter.
	filtered := lt.collectFeatures(nil, []ot.Tag{tagOf("liga"), tagOf("ccmp")})
	if got := filtered.sorted(); !reflect.DeepEqual(got, []int{0, 3}) {
		t.Errorf("filtered features: %v", got)
	}
	latn := lt.collectFeatures([]ot.Tag{tagOf("latn")}, nil)
	if got := latn.sorted(); !reflect.DeepEqual(got, []int{1, 2, 3}) {
		t.Errorf("latn features: %v", got)
	}
}

func TestFilterTagList(t *testing.T) {
	tags := []ot.Tag{tagOf("liga"), tagOf("kern"), tagOf("liga"), 0}
	keep := func(tag ot.Tag) bool { return tag == tagOf("liga") }
	got, removed := filterTagList(tags, keep)
	if !removed || !reflect.DeepEqual(got, []ot.Tag{tagOf("liga")}) {
		t.Errorf("got %v, removed %v", got, removed)
	}
	// Duplicates alone do not count as removed.
	_, removed = filterTagList([]ot.Tag{tagOf("liga"), tagOf("liga")}, keep)
	if removed {
		t.Error("duplicate counted as removed")
	}
}

func TestPruneAndRemapFeatures(t *testing.T) {
	lt := testTable(t)
	lookups := map[int]int{0: 0, 1: 1} // lookup 2 (ccmp) did not survive
	features := indexSet{0: true, 1: true, 2: true, 3: true, 4: true}

	lt.pruneFeatures(lookups, &layoutVarState{}, features)
	// ccmp loses its only lookup; pref is never dropped.
	if got := features.sorted(); !reflect.DeepEqual(got, []int{0, 1, 3, 4}) {
		t.Fatalf("pruned features: %v", got)
	}

	dup := lt.findDuplicateFeatures(lookups, features, &layoutVarState{}, false)
	want := map[int]int{0: 0, 1: 1, 3: 0, 4: 4}
	if !reflect.DeepEqual(dup, want) {
		t.Fatalf("duplicates %v, want %v", dup, want)
	}

	keepAll := func(ot.Tag) bool { return true }
	langsys, kept := lt.pruneLangsys(dup, keepAll)
	// TRK maps to the same features as the DFLT default (3 is a duplicate
	// of 0) and is dropped. latn's required feature 2 is gone.
	if len(langsys[0]) != 0 {
		t.Errorf("DFLT langsys kept: %v", langsys[0].sorted())
	}
	if got := kept.sorted(); !reflect.DeepEqual(got, []int{0, 1, 3}) {
		t.Errorf("features after prune_langsys: %v", got)
	}

	mapping, withDup := remapFeatureIndices(kept, dup, nil)
	if !reflect.DeepEqual(mapping, map[int]int{0: 0, 1: 1}) {
		t.Errorf("mapping %v", mapping)
	}
	if !reflect.DeepEqual(withDup, map[int]int{0: 0, 1: 1, 3: 0}) {
		t.Errorf("mapping with duplicates %v", withDup)
	}
}

func TestSerializeLayoutRoundTrip(t *testing.T) {
	lt := testTable(t)
	lp := &layoutPlan{
		lookups:                map[int]int{0: 0, 1: 1},
		features:               map[int]int{0: 0, 1: 1},
		featuresWithDuplicates: map[int]int{0: 0, 1: 1, 3: 0},
		langsys:                map[int]indexSet{0: {}, 1: {}},
	}
	p := &Plan{input: NewInput(), usedMarkSetsMap: map[int]int{5: 0}}
	p.input.KeepAllScripts()
	lookups := []layoutLookupOut{
		{lookupType: 1, subtables: [][]byte{{0, 1, 0, 0, 0, 0}}},
		{lookupType: 4, extension: true, flag: ot.LookupFlagUseMarkFilteringSet, markFilteringSet: 0,
			subtables: [][]byte{{0, 1, 0, 0, 0, 0}}},
	}
	data, err := p.serializeLayout(lt, lp, lookups)
	if err != nil {
		t.Fatal(err)
	}
	got := parseLayoutTable(ot.TagGSUB, data)
	if got == nil {
		t.Fatal("cannot parse the serialized table")
	}
	if !reflect.DeepEqual(got.featureTags, []ot.Tag{tagOf("liga"), tagOf("kern")}) {
		t.Errorf("features %v", got.featureTags)
	}
	if !reflect.DeepEqual(got.scriptTags, []ot.Tag{tagOf("DFLT"), tagOf("latn")}) {
		t.Fatalf("scripts %v", got.scriptTags)
	}
	// TRK is redundant (not in the langsys map); latn's required feature
	// ccmp is gone and feature 3 maps to 0.
	if n := len(got.scripts[0].langSys); n != 0 {
		t.Errorf("DFLT has %d LangSys records", n)
	}
	latn := got.scripts[1].defaultLangSys
	if latn.reqFeatureIndex != 0xFFFF || !reflect.DeepEqual(latn.featureIndices, []uint16{1, 0}) {
		t.Errorf("latn default LangSys %+v", latn)
	}
	want := []layoutLookup{
		{lookupType: 1},
		{lookupType: 7, extensionType: 4, flag: ot.LookupFlagUseMarkFilteringSet},
	}
	if !reflect.DeepEqual(got.lookups, want) {
		t.Errorf("lookups %+v, want %+v", got.lookups, want)
	}
}

func TestLookupMarkFilteringSetFallback(t *testing.T) {
	lt := &layoutTable{extensionTyp: 7, lookups: []layoutLookup{
		{lookupType: 1, flag: ot.LookupFlagUseMarkFilteringSet, markFilteringSet: 3},
	}}
	p := &Plan{usedMarkSetsMap: map[int]int{}}
	out := p.newLayoutLookupOut(lt, 0)
	if out.flag != ot.LookupFlagIgnoreMarks {
		t.Errorf("flag %#x, want IgnoreMarks only", out.flag)
	}
}

func TestSerializeLayoutPromotesOnOverflow(t *testing.T) {
	lt := testTable(t)
	lp := &layoutPlan{lookups: map[int]int{0: 0, 1: 1, 2: 2}, features: map[int]int{}, featuresWithDuplicates: map[int]int{}}
	p := &Plan{input: NewInput()}
	// The third lookup starts beyond 64K.
	big := make([]byte, 40000)
	lookups := []layoutLookupOut{
		{lookupType: 1, subtables: [][]byte{big}},
		{lookupType: 1, subtables: [][]byte{big}},
		{lookupType: 1, subtables: [][]byte{big}},
	}
	if _, ok := buildLookupList(lookups, 7); ok {
		t.Fatal("expected an overflow without Extension lookups")
	}
	data, err := p.serializeLayout(lt, lp, lookups)
	if err != nil {
		t.Fatal(err)
	}
	got := parseLayoutTable(ot.TagGSUB, data)
	if len(got.lookups) != 3 {
		t.Fatalf("%d lookups", len(got.lookups))
	}
	for i, l := range got.lookups {
		if l.lookupType != 7 || l.extensionType != 1 {
			t.Errorf("lookup %d: %+v, want Extension of type 1", i, l)
		}
	}
}
