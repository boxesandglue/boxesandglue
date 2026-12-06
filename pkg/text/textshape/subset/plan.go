package subset

import (
	"math"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Plan holds the computed glyph mapping and metadata for subsetting.
type Plan struct {
	source *ot.Font
	input  *Input

	// glyphMap maps old glyph IDs to new glyph IDs.
	glyphMap map[ot.GlyphID]ot.GlyphID

	// reverseMap maps new glyph IDs to old glyph IDs.
	reverseMap map[ot.GlyphID]ot.GlyphID

	// unicodeMap maps codepoints to new glyph IDs.
	unicodeMap map[rune]ot.GlyphID

	// glyphSet contains all old glyph IDs to retain.
	glyphSet map[ot.GlyphID]bool

	// glyphSetGSUB contains the glyphs reached through cmap, the requested
	// glyph IDs and the GSUB closure, before composite glyphs are added
	// (plan->_glyphset_gsub). The layout tables are subset against it.
	glyphSetGSUB map[ot.GlyphID]bool

	// glyphMapGSUB is glyphMap restricted to glyphSetGSUB.
	glyphMapGSUB map[ot.GlyphID]ot.GlyphID

	// Layout plan (nil when the table is absent or dropped).
	gsubTable *layoutTable
	gposTable *layoutTable
	gsubPlan  *layoutPlan
	gposPlan  *layoutPlan

	// usedMarkSetsMap maps old to new GDEF mark glyph set indices.
	usedMarkSetsMap map[int]int

	// layoutVariationIdxDeltaMap maps the variation indices of the GDEF
	// and GPOS Device tables to their new index and the delta to add when
	// instancing (plan->layout_variation_idx_delta_map).
	// gdefVarStoreInnerMaps holds, per VarData of the GDEF
	// ItemVariationStore, the retained old inner indices in ascending
	// order; the position is the new inner index
	// (plan->gdef_varstore_inner_maps). hasGDEFVarStore tells whether the
	// subset GDEF keeps its variation store; GDEF is subset before GPOS.
	// For partial instances GDEF maps the indices on to its instanced
	// store; layoutVariationIdxDeltaMapPlan keeps the map of the plan.
	layoutVariationIdxDeltaMap     map[uint32]varIdxDelta
	layoutVariationIdxDeltaMapPlan map[uint32]varIdxDelta
	gdefVarStoreInnerMaps          [][]uint16
	hasGDEFVarStore                bool

	// Parsed tables (cached for subsetting)
	cmap    *ot.Cmap
	gdef    *ot.GDEF
	gsub    *ot.GSUB
	gpos    *ot.GPOS
	hmtx    *ot.Hmtx
	glyf    *ot.Glyf
	cff     *ot.CFF
	cffErr  error // why the source CFF table could not be parsed
	cff2    *ot.CFF2
	cff2Err error // why the source CFF2 table could not be parsed

	// Variation tables (for instancing)
	fvar *ot.Fvar
	avar *ot.Avar
	hvar *ot.Hvar
	gvar *ot.Gvar

	// Instanced advance widths (computed when axes are pinned)
	instancedAdvances map[ot.GlyphID]uint16

	// Instancing (hb-subset-plan-member-list.hh:139-171,
	// hb-subset-plan.hh:191-192), set by normalizeAxesLocation.
	// userAxesLocation are the axis ranges of the input in design space
	// without those that equal the fvar axis; axesLocation the same,
	// normalized and mapped through avar; axesLocationPreAvar before avar
	// (only with avar). normalizedCoords is the new default location in
	// F2DOT14 for every fvar axis, nil without instancing.
	userAxesLocation    map[ot.Tag]AxisRange
	axesLocation        map[ot.Tag]triple
	axesLocationPreAvar map[ot.Tag]triple
	axesTripleDistances map[ot.Tag]tripleDistances
	normalizedCoords    []int
	// axesIndexMap maps the old fvar axis index to the new one of the
	// axes that stay variable, axisTags lists them in fvar order;
	// axesOldIndexTagMap maps every old axis index to its tag.
	axesIndexMap       map[int]int
	axesOldIndexTagMap map[int]ot.Tag
	axisTags           []ot.Tag
	allAxesPinned      bool
	pinnedAtDefault    bool
	// avar version 2 partial instancing (hb-subset-plan-member-list.hh:
	// old_intermediates, avar2_reachable_ranges, avar2_self_contained;
	// hb-subset-plan.hh has_avar2), see plan_avar2.go.
	hasAvar2             bool
	oldIntermediates     map[ot.Tag]triple
	avar2ReachableRanges map[ot.Tag]triple
	avar2SelfContained   map[ot.Tag]float64
	// fontCoords are the normalized coordinates of a font set to the
	// instance (hb_font_set_variations), F2DOT14.
	fontCoords []int
	// instMetrics are the metrics of the instanced glyphs (glyf or CFF2),
	// nil when they were not computed (no instancing, no outlines to
	// instance).
	instMetrics *instanceMetrics

	// numOutputGlyphs is the number of glyphs in the output font.
	numOutputGlyphs int

	// nameIDs are the name IDs to keep: the input's plus those referenced
	// by STAT, fvar and the retained layout features (plan->name_ids),
	// inverted like Input.nameIDs.
	nameIDs         map[uint16]bool
	nameIDsInverted bool
}

// CreatePlan creates a subset plan from a font and input configuration.
func CreatePlan(font *ot.Font, input *Input) (*Plan, error) {
	// A font that needs its hinting keeps it: the plan works on a copy of
	// the input without FlagNoHinting, the caller's input is unchanged.
	// HarfBuzz equivalent: hb_subset_plan_t::hb_subset_plan_t in
	// hb-subset-plan.cc:765-770 (plan->flags, HarfBuzz e4802120b)
	if input.Flags&FlagNoHinting != 0 && faceRequiresHinting(font) {
		in := *input
		in.Flags &^= FlagNoHinting
		input = &in
	}
	p := &Plan{
		source:     font,
		input:      input,
		glyphMap:   make(map[ot.GlyphID]ot.GlyphID),
		reverseMap: make(map[ot.GlyphID]ot.GlyphID),
		unicodeMap: make(map[rune]ot.GlyphID),
		glyphSet:   make(map[ot.GlyphID]bool),

		glyphSetGSUB: make(map[ot.GlyphID]bool),
		glyphMapGSUB: make(map[ot.GlyphID]ot.GlyphID),
	}

	// Parse required tables
	if err := p.parseTables(); err != nil {
		return nil, err
	}

	// The layout closure needs all_axes_pinned.
	// HarfBuzz equivalent: hb-subset-plan.cc:866-869
	if err := p.normalizeAxesLocation(); err != nil {
		return nil, err
	}

	// Compute glyph closure
	p.computeGlyphClosure()

	// Create glyph mapping
	p.createGlyphMapping()

	if !p.shouldDropTable(ot.TagGDEF) {
		p.remapUsedMarkSets()
	}

	if p.IsInstanced() {
		p.computeInstancedAdvances()
	}

	// HarfBuzz collects the variation indices at the end of
	// _populate_gids_to_retain; here they need the normalized
	// coordinates, which computeInstancedAdvances sets.
	if !p.shouldDropTable(ot.TagGDEF) {
		p.collectLayoutVariationIndices()
	}

	// HarfBuzz runs _nameid_closure inside _populate_gids_to_retain; it
	// needs all_axes_pinned, known here after computeInstancedAdvances.
	p.nameIDClosure()

	// HarfBuzz equivalent: hb-subset-plan.cc:748-750
	if p.IsInstanced() {
		p.updateInstanceMetricsFromCFF2()
	}

	return p, nil
}

// parseTables parses the font tables needed for subsetting.
func (p *Plan) parseTables() error {
	// Parse cmap (required)
	if p.source.HasTable(ot.TagCmap) {
		data, err := p.source.TableData(ot.TagCmap)
		if err != nil {
			return err
		}
		p.cmap, err = ot.ParseCmap(data)
		if err != nil {
			return err
		}
	}

	// Parse GDEF (optional)
	if p.source.HasTable(ot.TagGDEF) {
		data, _ := p.source.TableData(ot.TagGDEF)
		p.gdef, _ = ot.ParseGDEF(data)
	}

	// Parse GSUB (optional)
	if p.source.HasTable(ot.TagGSUB) {
		data, _ := p.source.TableData(ot.TagGSUB)
		p.gsub, _ = ot.ParseGSUB(data)
		if p.gsub != nil {
			if t := parseLayoutTable(ot.TagGSUB, data); t != nil {
				t.lookupIntersects = gsubLookupIntersects(p.gsub)
				t.lookupContexts = gsubLookupContexts(p.gsub)
				p.gsubTable = t
			}
		}
	}

	// Parse GPOS (optional)
	if p.source.HasTable(ot.TagGPOS) {
		data, _ := p.source.TableData(ot.TagGPOS)
		p.gpos, _ = ot.ParseGPOS(data)
		if p.gpos != nil {
			if t := parseLayoutTable(ot.TagGPOS, data); t != nil {
				t.lookupIntersects = gposLookupIntersects(p.gpos)
				t.lookupContexts = gposLookupContexts(p.gpos)
				p.gposTable = t
			}
		}
	}

	// Parse hmtx (optional)
	if p.source.HasTable(ot.TagHmtx) && p.source.HasTable(ot.TagHhea) {
		p.hmtx, _ = ot.ParseHmtxFromFont(p.source)
	}

	// Parse glyf/loca (optional, for TrueType fonts)
	if p.source.HasTable(ot.TagGlyf) && p.source.HasTable(ot.TagLoca) {
		p.glyf, _ = ot.ParseGlyfFromFont(p.source)
	}

	// Parse CFF (optional, for OpenType/CFF fonts)
	if p.source.HasTable(ot.TagCFF) {
		data, _ := p.source.TableData(ot.TagCFF)
		p.cff, p.cffErr = ot.ParseCFF(data)
	}
	if p.source.HasTable(ot.TagCFF2) {
		data, _ := p.source.TableData(ot.TagCFF2)
		p.cff2, p.cff2Err = ot.ParseCFF2(data, p.source.NumGlyphs())
	}

	// Parse variation tables (for instancing)
	if p.source.HasTable(ot.TagFvar) {
		data, _ := p.source.TableData(ot.TagFvar)
		p.fvar, _ = ot.ParseFvar(data)
	}
	if p.source.HasTable(ot.TagAvar) {
		data, _ := p.source.TableData(ot.TagAvar)
		p.avar, _ = ot.ParseAvar(data)
	}
	if p.source.HasTable(ot.TagHvar) {
		data, _ := p.source.TableData(ot.TagHvar)
		p.hvar, _ = ot.ParseHvar(data)
	}
	if p.source.HasTable(ot.TagGvar) {
		data, _ := p.source.TableData(ot.TagGvar)
		p.gvar, _ = ot.ParseGvar(data)
	}

	return nil
}

// computeGlyphClosure computes all glyphs that need to be retained.
// HarfBuzz equivalent: hb-subset-plan.cc:439-509 (_populate_gids_to_retain)
// and :352-362 (requested glyph IDs). Not ported: variation selector
// glyphs of cmap 14, MATH, COLR and CFF seac closures.
func (p *Plan) computeGlyphClosure() {
	numGlyphs := p.source.NumGlyphs()

	// Requested glyph IDs that exist in the font
	for gid := range p.input.glyphs {
		if int(gid) < numGlyphs {
			p.glyphSetGSUB[gid] = true
		}
	}

	p.glyphSetGSUB[0] = true // .notdef

	// cmap closure
	if p.cmap != nil {
		for cp := range p.input.unicodes {
			if gid, ok := p.cmap.Lookup(ot.Codepoint(cp)); ok {
				p.glyphSetGSUB[gid] = true
			}
		}
	}

	// GSUB closure and GSUB/GPOS lookups, features and language systems
	p.layoutPopulateGidsToRetain()
	removeInvalidGIDs(p.glyphSetGSUB, numGlyphs)

	// Add the components of composite glyphs.
	for gid := range p.glyphSetGSUB {
		p.glyphSet[gid] = true
	}
	p.computeCompositeGlyphClosure()
	removeInvalidGIDs(p.glyphSet, numGlyphs)
}

// removeInvalidGIDs removes glyph IDs not in the font.
// HarfBuzz equivalent: hb-subset-plan.cc:177-182 (_remove_invalid_gids)
func removeInvalidGIDs(glyphs map[ot.GlyphID]bool, numGlyphs int) {
	for gid := range glyphs {
		if int(gid) >= numGlyphs {
			delete(glyphs, gid)
		}
	}
}

// computeCompositeGlyphClosure adds component glyphs from composites.
func (p *Plan) computeCompositeGlyphClosure() {
	if p.glyf == nil {
		return
	}

	// Iterate until no new glyphs are added (for nested composites)
	for {
		added := false

		// Check each glyph in the set
		for gid := range p.glyphSet {
			components := p.glyf.GetComponents(gid)
			for _, comp := range components {
				if !p.glyphSet[comp] {
					p.glyphSet[comp] = true
					added = true
				}
			}
		}

		if !added {
			break
		}
	}
}

// createGlyphMapping creates the old->new glyph ID mapping.
func (p *Plan) createGlyphMapping() {
	if p.input.Flags&FlagRetainGIDs != 0 {
		// Retain original GIDs
		p.createRetainGIDsMapping()
	} else {
		// Compact mapping (remove gaps)
		p.createCompactMapping()
	}

	// HarfBuzz equivalent: hb-subset-plan.cc (_create_glyph_map_gsub)
	for gid := range p.glyphSetGSUB {
		if newGID, ok := p.glyphMap[gid]; ok {
			p.glyphMapGSUB[gid] = newGID
		}
	}

	// Build unicode->new GID mapping: the requested codepoints and, when
	// glyphs are requested, every codepoint that cmap maps to one of them.
	// HarfBuzz equivalent: hb-subset-plan.cc:282-346
	// (_populate_unicodes_to_retain, the branch for requested glyphs)
	if p.cmap != nil {
		for cp := range p.input.unicodes {
			if oldGID, ok := p.cmap.Lookup(ot.Codepoint(cp)); ok {
				if newGID, ok := p.glyphMap[oldGID]; ok {
					p.unicodeMap[cp] = newGID
				}
			}
		}
		if len(p.input.glyphs) > 0 {
			for cp, oldGID := range p.cmap.CollectMapping() {
				if !p.input.glyphs[oldGID] {
					continue
				}
				if newGID, ok := p.glyphMap[oldGID]; ok {
					p.unicodeMap[cp] = newGID
				}
			}
		}
	}
}

// createRetainGIDsMapping keeps original glyph IDs.
func (p *Plan) createRetainGIDsMapping() {
	maxGID := ot.GlyphID(0)
	for gid := range p.glyphSet {
		p.glyphMap[gid] = gid
		p.reverseMap[gid] = gid
		if gid > maxGID {
			maxGID = gid
		}
	}
	p.numOutputGlyphs = int(maxGID) + 1
}

// createCompactMapping creates a compact glyph ID mapping.
func (p *Plan) createCompactMapping() {
	// Sort glyph IDs to ensure consistent ordering
	gids := make([]ot.GlyphID, 0, len(p.glyphSet))
	for gid := range p.glyphSet {
		gids = append(gids, gid)
	}
	sort.Slice(gids, func(i, j int) bool { return gids[i] < gids[j] })

	// Create compact mapping
	for newGID, oldGID := range gids {
		p.glyphMap[oldGID] = ot.GlyphID(newGID)
		p.reverseMap[ot.GlyphID(newGID)] = oldGID
	}
	p.numOutputGlyphs = len(gids)
}

// NumOutputGlyphs returns the number of glyphs in the output font.
func (p *Plan) NumOutputGlyphs() int {
	return p.numOutputGlyphs
}

// MapGlyph maps an old glyph ID to a new glyph ID.
// Returns (0, false) if the glyph is not in the subset.
func (p *Plan) MapGlyph(oldGID ot.GlyphID) (ot.GlyphID, bool) {
	newGID, ok := p.glyphMap[oldGID]
	return newGID, ok
}

// OldGlyph returns the old glyph ID for a new glyph ID.
func (p *Plan) OldGlyph(newGID ot.GlyphID) (ot.GlyphID, bool) {
	oldGID, ok := p.reverseMap[newGID]
	return oldGID, ok
}

// GlyphSet returns the set of old glyph IDs to retain.
func (p *Plan) GlyphSet() map[ot.GlyphID]bool {
	return p.glyphSet
}

// Source returns the source font.
func (p *Plan) Source() *ot.Font {
	return p.source
}

// Input returns the input configuration.
func (p *Plan) Input() *Input {
	return p.input
}

// Cmap returns the parsed cmap table.
func (p *Plan) Cmap() *ot.Cmap {
	return p.cmap
}

// Hmtx returns the parsed hmtx table.
func (p *Plan) Hmtx() *ot.Hmtx {
	return p.hmtx
}

// Glyf returns the parsed glyf table.
func (p *Plan) Glyf() *ot.Glyf {
	return p.glyf
}

// GlyphMap returns the old->new glyph ID mapping.
func (p *Plan) GlyphMap() map[ot.GlyphID]ot.GlyphID {
	return p.glyphMap
}

// CFF returns the parsed CFF table.
func (p *Plan) CFF() *ot.CFF {
	return p.cff
}

// Fvar returns the parsed fvar table.
func (p *Plan) Fvar() *ot.Fvar {
	return p.fvar
}

// computeInstancedAdvances computes the advance widths at the new default
// location (HVAR deltas applied) and the coordinates of a font set to the
// instance.
func (p *Plan) computeInstancedAdvances() {
	if p.fvar == nil || p.hmtx == nil {
		return
	}
	axes := p.fvar.AxisInfos()

	// The coordinates of a font set to the instance's variations, which
	// HarfBuzz uses for the extents and metrics of CFF2 glyphs; they are
	// normalized in 16.16 and can differ from the plan's by one unit.
	// HarfBuzz equivalent: _get_hb_font_with_variations in
	// hb-subset-plan-var.cc:384-415, hb_ot_var_normalize_variations in
	// hb-ot-var.cc:273-297 (via hb_ot_var_normalize_coords)
	design := make([]float32, len(axes))
	for i, axis := range axes {
		design[i] = axis.DefaultValue
		if r, ok := p.userAxesLocation[axis.Tag]; ok {
			design[i] = r.Default
		}
	}
	p.fontCoords = ot.NormalizeCoords(p.fvar, p.avar, design)
	if p.hasAvar2 {
		// Under avar2, instancing applies only to the self-contained
		// pins, whose constant final coordinates normalized_coords holds;
		// the user-space variations would run the full avar2 mapping and
		// bake contributions that stay live in the instance.
		// HarfBuzz equivalent: OT/glyf/glyf.hh:749-758,
		// hb-subset-plan-var.cc:389-398 (hb_font_set_var_coords_normalized)
		p.fontCoords = append([]int(nil), p.normalizedCoords...)
	}

	// Compute instanced advances for all glyphs in the subset
	p.instancedAdvances = make(map[ot.GlyphID]uint16)

	for oldGID := range p.glyphSet {
		baseAdvance := p.hmtx.GetAdvanceWidth(oldGID)

		// Apply HVAR delta if available
		if p.hvar != nil && p.hvar.HasData() {
			delta := p.hvar.GetAdvanceDelta(oldGID, p.normalizedCoords)
			baseAdvance = uint16(int32(baseAdvance) + roundToInt(delta))
		}

		p.instancedAdvances[oldGID] = baseAdvance
	}
}

// GetInstancedAdvance returns the instanced advance width for a glyph.
// If not instanced, returns the base advance from hmtx.
func (p *Plan) GetInstancedAdvance(oldGID ot.GlyphID) uint16 {
	if p.instancedAdvances != nil {
		if adv, ok := p.instancedAdvances[oldGID]; ok {
			return adv
		}
	}
	if p.hmtx != nil {
		return p.hmtx.GetAdvanceWidth(oldGID)
	}
	return 0
}

// roundf32 and roundf64 round like HarfBuzz' roundf, which hb-algs.hh
// redefines as floor(v + .5) for float and double: towards +infinity at
// .5, unlike C's roundf and round (away from zero), which HarfBuzz uses
// as round().
// The float variant adds .5 in double, so v + .5 is not rounded to
// float first.
// HarfBuzz equivalent: _hb_roundf in hb-algs.hh:343-350
func roundf32(v float32) float32 {
	return float32(math.Floor(float64(v) + .5))
}

func roundf64(v float64) float64 {
	return math.Floor(v + .5)
}

// roundToInt rounds a float32 to the nearest int32.
func roundToInt(v float64) int32 {
	if v >= 0 {
		return int32(v + 0.5)
	}
	return int32(v - 0.5)
}
