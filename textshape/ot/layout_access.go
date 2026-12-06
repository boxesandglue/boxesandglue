package ot

// Read accessors for the subsetter (package subset). They expose parsed
// lookup subtable data that the shaper keeps unexported.

// Coverage returns the coverage table.
func (s *SingleSubst) Coverage() *Coverage { return s.coverage }

// Format returns the subtable format (1 or 2).
func (s *SingleSubst) Format() uint16 { return s.format }

// Delta returns deltaGlyphID (format 1 only).
func (s *SingleSubst) Delta() int16 { return s.delta }

// Substitutes returns the substitute array, indexed by coverage index
// (format 2 only).
func (s *SingleSubst) Substitutes() []GlyphID { return s.substitutes }

// Coverage returns the coverage table.
func (m *MultipleSubst) Coverage() *Coverage { return m.coverage }

// Sequences returns the replacement sequences, indexed by coverage index.
func (m *MultipleSubst) Sequences() [][]GlyphID { return m.sequences }

// Coverage returns the coverage table.
func (a *AlternateSubst) Coverage() *Coverage { return a.coverage }

// AlternateSets returns the alternate sets, indexed by coverage index.
func (a *AlternateSubst) AlternateSets() [][]GlyphID { return a.alternateSets }

// Coverage returns the input coverage table.
func (r *ReverseChainSingleSubst) Coverage() *Coverage { return r.coverage }

// BacktrackCoverages returns the backtrack coverage tables.
func (r *ReverseChainSingleSubst) BacktrackCoverages() []*Coverage { return r.backtrackCoverages }

// LookaheadCoverages returns the lookahead coverage tables.
func (r *ReverseChainSingleSubst) LookaheadCoverages() []*Coverage { return r.lookaheadCoverages }

// Substitutes returns the substitute array, indexed by coverage index.
func (r *ReverseChainSingleSubst) Substitutes() []GlyphID { return r.substitutes }

// GlyphClassDef returns the glyph class definitions, nil for a null
// offset.
func (g *GDEF) GlyphClassDef() *ClassDef { return g.glyphClassDef }

// MarkAttachClassDef returns the mark attachment class definitions, nil
// for a null offset.
func (g *GDEF) MarkAttachClassDef() *ClassDef { return g.markAttachClassDef }

// AttachList returns the coverage of the AttachList and the contour point
// indices of each AttachPoint table in coverage index order. A nil entry
// is a null AttachPoint offset. cov is nil without an AttachList.
func (g *GDEF) AttachList() (cov *Coverage, points [][]uint16) {
	if g.attachList == nil {
		return nil, nil
	}
	return g.attachList.coverage, g.attachList.attachPoints
}

// LigCaretList returns the coverage of the LigCaretList and the caret
// values of each LigGlyph table in coverage index order. A nil entry is
// a null LigGlyph offset. cov is nil without a LigCaretList.
func (g *GDEF) LigCaretList() (cov *Coverage, carets [][]CaretValue) {
	if g.ligCaretList == nil {
		return nil, nil
	}
	carets = make([][]CaretValue, len(g.ligCaretList.ligGlyphs))
	for i := range g.ligCaretList.ligGlyphs {
		carets[i] = g.ligCaretList.ligGlyphs[i].caretValues
	}
	return g.ligCaretList.coverage, carets
}

// VarStore returns the ItemVariationStore of a version 1.3 GDEF table,
// nil when there is none.
func (g *GDEF) VarStore() *ItemVariationStore { return g.varStore }

// Data returns the bytes of the store, starting at its header and
// running to the end of the enclosing table.
func (vs *ItemVariationStore) Data() []byte { return vs.data }

// MarkGlyphSetCoverage returns the coverage of mark glyph set i, nil for
// a null offset.
func (g *GDEF) MarkGlyphSetCoverage(i int) *Coverage {
	if g.markGlyphSetsDef == nil || i < 0 || i >= len(g.markGlyphSetsDef.coverages) {
		return nil
	}
	return g.markGlyphSetsDef.coverages[i]
}

// FeatureSubstitution is one FeatureTableSubstitutionRecord: the feature
// index it replaces and the lookup indices of the alternate feature table.
type FeatureSubstitution struct {
	FeatureIndex uint16
	Lookups      []uint16
}

// Substitutions returns the feature substitutions of FeatureVariationRecord
// i, or nil.
func (fv *FeatureVariations) Substitutions(i int) []FeatureSubstitution {
	if fv == nil || i < 0 || i >= len(fv.records) {
		return nil
	}
	fts := fv.records[i].featureTableSubst
	if fts == nil {
		return nil
	}
	out := make([]FeatureSubstitution, len(fts.records))
	for j, rec := range fts.records {
		out[j] = FeatureSubstitution{FeatureIndex: rec.featureIndex, Lookups: rec.lookupIndices}
	}
	return out
}

// Format returns the ClassDef format (1 or 2), 0 for a null ClassDef.
func (cd *ClassDef) Format() uint16 {
	if cd == nil {
		return 0
	}
	return cd.format
}

// StartGlyph returns the first glyph of the class value array (format 1).
func (cd *ClassDef) StartGlyph() GlyphID { return cd.startGlyph }

// ClassValues returns the class value array (format 1).
func (cd *ClassDef) ClassValues() []uint16 { return cd.classValues }

// RangeCount returns the number of class range records (format 2).
func (cd *ClassDef) RangeCount() int { return len(cd.classRanges) }

// Range returns class range record i (format 2).
func (cd *ClassDef) Range(i int) (first, last GlyphID, class uint16) {
	r := &cd.classRanges[i]
	return r.startGlyph, r.endGlyph, r.class
}

// ContextSubtable is a read-only view of a (chaining) context subtable,
// GSUB 5/6 or GPOS 7/8, in a shape shared by all four types. Context
// (non-chaining) subtables leave the backtrack and lookahead parts empty
// and keep their single ClassDef in InputClassDef.
type ContextSubtable struct {
	Format uint16

	// Format 1 and 2: coverage of the first input glyph.
	Coverage *Coverage

	// Format 2.
	BacktrackClassDef *ClassDef
	InputClassDef     *ClassDef
	LookaheadClassDef *ClassDef

	// Format 1 and 2: rule sets, indexed by coverage index (format 1) or
	// by input class (format 2). Rule values are glyphs (format 1) or
	// classes (format 2); Input starts with the second glyph.
	RuleSets [][]ChainRule

	// Format 3: coverage tables per position; InputCoverages[0] is the
	// coverage of the first glyph.
	BacktrackCoverages []*Coverage
	InputCoverages     []*Coverage
	LookaheadCoverages []*Coverage
	LookupRecords      []LookupRecord
}

// ContextSubtable returns the subtable data.
func (cs *ContextSubst) ContextSubtable() *ContextSubtable {
	out := &ContextSubtable{
		Format:         cs.format,
		Coverage:       cs.coverage,
		InputClassDef:  cs.classDef,
		InputCoverages: cs.inputCoverages,
		LookupRecords:  cs.lookupRecords,
	}
	if cs.ruleSets != nil {
		out.RuleSets = make([][]ChainRule, len(cs.ruleSets))
		for i, rs := range cs.ruleSets {
			for _, r := range rs {
				out.RuleSets[i] = append(out.RuleSets[i], ChainRule{Input: r.Input, LookupRecords: r.LookupRecords})
			}
		}
	}
	return out
}

// ContextSubtable returns the subtable data.
func (ccs *ChainContextSubst) ContextSubtable() *ContextSubtable {
	return &ContextSubtable{
		Format:             ccs.format,
		Coverage:           ccs.coverage,
		BacktrackClassDef:  ccs.backtrackClassDef,
		InputClassDef:      ccs.inputClassDef,
		LookaheadClassDef:  ccs.lookaheadClassDef,
		RuleSets:           ccs.chainRuleSets,
		BacktrackCoverages: ccs.backtrackCoverages,
		InputCoverages:     ccs.inputCoverages,
		LookaheadCoverages: ccs.lookaheadCoverages,
		LookupRecords:      ccs.lookupRecords,
	}
}

func gposLookupRecords(in []GPOSLookupRecord) []LookupRecord {
	if in == nil {
		return nil
	}
	out := make([]LookupRecord, len(in))
	for i, r := range in {
		out[i] = LookupRecord{SequenceIndex: r.SequenceIndex, LookupIndex: r.LookupIndex}
	}
	return out
}

// ContextSubtable returns the subtable data.
func (cp *ContextPos) ContextSubtable() *ContextSubtable {
	out := &ContextSubtable{
		Format:         cp.format,
		Coverage:       cp.coverage,
		InputClassDef:  cp.classDef,
		InputCoverages: cp.inputCoverages,
		LookupRecords:  gposLookupRecords(cp.lookupRecords),
	}
	if cp.ruleSets != nil {
		out.RuleSets = make([][]ChainRule, len(cp.ruleSets))
		for i, rs := range cp.ruleSets {
			for _, r := range rs {
				out.RuleSets[i] = append(out.RuleSets[i], ChainRule{Input: r.Input, LookupRecords: gposLookupRecords(r.LookupRecords)})
			}
		}
	}
	return out
}

// ContextSubtable returns the subtable data.
func (ccp *ChainContextPos) ContextSubtable() *ContextSubtable {
	out := &ContextSubtable{
		Format:             ccp.format,
		Coverage:           ccp.coverage,
		BacktrackClassDef:  ccp.backtrackClassDef,
		InputClassDef:      ccp.inputClassDef,
		LookaheadClassDef:  ccp.lookaheadClassDef,
		BacktrackCoverages: ccp.backtrackCoverages,
		InputCoverages:     ccp.inputCoverages,
		LookaheadCoverages: ccp.lookaheadCoverages,
		LookupRecords:      gposLookupRecords(ccp.lookupRecords),
	}
	if ccp.chainRuleSets != nil {
		out.RuleSets = make([][]ChainRule, len(ccp.chainRuleSets))
		for i, rs := range ccp.chainRuleSets {
			for _, r := range rs {
				out.RuleSets[i] = append(out.RuleSets[i], ChainRule{
					Backtrack: r.Backtrack, Input: r.Input, Lookahead: r.Lookahead,
					LookupRecords: gposLookupRecords(r.LookupRecords),
				})
			}
		}
	}
	return out
}
