package ot

// USE Shaper - Universal Shaping Engine implementation
// HarfBuzz equivalent: hb-ot-shaper-use.cc
//
// The Universal Shaping Engine (USE) is Microsoft's specification for
// shaping complex scripts that don't have dedicated shapers.
// It handles scripts like Khmer, Tibetan, Javanese, Balinese, etc.
//
// Reference: https://docs.microsoft.com/en-us/typography/script-development/use
//
// Like HarfBuzz, USE category is stored directly on GlyphInfo.USECategory
// so it survives GSUB operations automatically.

// useSyllableAccessor implements SyllableAccessor for USE shaper.
type useSyllableAccessor struct {
	buf *Buffer
}

func (a *useSyllableAccessor) GetSyllable(i int) uint8 {
	return a.buf.Info[i].Syllable
}

func (a *useSyllableAccessor) GetCategory(i int) uint8 {
	return a.buf.Info[i].USECategory
}

func (a *useSyllableAccessor) SetCategory(i int, cat uint8) {
	a.buf.Info[i].USECategory = cat
}

func (a *useSyllableAccessor) Len() int {
	return len(a.buf.Info)
}

// USE Features - applied in order
// HarfBuzz equivalent: use_basic_features[], use_topographical_features[], use_other_features[]
var (
	// Basic features - applied before reordering
	// HarfBuzz: F_MANUAL_ZWJ | F_PER_SYLLABLE
	useBasicFeatures = []Tag{
		MakeTag('r', 'k', 'r', 'f'), // Rakar Forms
		MakeTag('a', 'b', 'v', 'f'), // Above-base Forms
		MakeTag('b', 'l', 'w', 'f'), // Below-base Forms
		MakeTag('h', 'a', 'l', 'f'), // Half Forms
		MakeTag('p', 's', 't', 'f'), // Post-base Forms
		MakeTag('v', 'a', 't', 'u'), // Vattu Variants
		MakeTag('c', 'j', 'c', 't'), // Conjunct Forms
	}

	// Topographical features - applied for positional forms (like Arabic)
	useTopographicalFeatures = []Tag{
		MakeTag('i', 's', 'o', 'l'), // Isolated Forms
		MakeTag('i', 'n', 'i', 't'), // Initial Forms
		MakeTag('m', 'e', 'd', 'i'), // Medial Forms
		MakeTag('f', 'i', 'n', 'a'), // Final Forms
	}

	// Other features - applied after reordering
	// HarfBuzz: F_MANUAL_ZWJ (NOT per-syllable)
	useOtherFeatures = []Tag{
		MakeTag('a', 'b', 'v', 's'), // Above-base Substitutions
		MakeTag('b', 'l', 'w', 's'), // Below-base Substitutions
		MakeTag('h', 'a', 'l', 'n'), // Halant Forms
		MakeTag('p', 'r', 'e', 's'), // Pre-base Substitutions
		MakeTag('p', 's', 't', 's'), // Post-base Substitutions
	}

	// Horizontal features - applied after other features (like all scripts)
	// HarfBuzz equivalent: horizontal_features[] in hb-ot-shape.cc:309-319
	useHorizontalFeatures = []Tag{
		MakeTag('c', 'a', 'l', 't'), // Contextual Alternates
		MakeTag('c', 'l', 'i', 'g'), // Contextual Ligatures
		MakeTag('l', 'i', 'g', 'a'), // Standard Ligatures
		MakeTag('r', 'c', 'l', 't'), // Required Contextual Alternates
	}

	// Repha feature
	useRphfFeature = MakeTag('r', 'p', 'h', 'f')
	// Pre-base feature
	usePrefFeature = MakeTag('p', 'r', 'e', 'f')
)

// JoiningForm represents the joining form for topographical features.
type JoiningForm uint8

const (
	JoiningFormIsol JoiningForm = iota
	JoiningFormInit
	JoiningFormMedi
	JoiningFormFina
	JoiningFormNone
)

// shapeUSE applies USE shaping to the buffer.
// HarfBuzz equivalent: _hb_ot_shaper_use in hb-ot-shaper-use.cc
func (s *Shaper) shapeUSE(buf *Buffer, features []Feature) {
	// Set direction based on script if not already set
	if buf.Direction == 0 {
		buf.Direction = DirectionLTR
	}

	// Step 0: Preprocess vowel constraints (insert dotted circles)
	// HarfBuzz: _hb_preprocess_text_vowel_constraints()
	PreprocessVowelConstraints(buf)

	// Step 1: Normalize Unicode
	// HarfBuzz: compose_use() prevents recomposition when 'a' is a mark
	s.composeFilter = composeUSE
	s.normalizeBuffer(buf, NormalizationModeComposedDiacritics)
	s.composeFilter = nil

	// Step 1.5: The plan's map: the features of hb_ot_shape_collect_features
	// and collect_features_use in their GSUB stages.
	gsubVariationsIndex, gposVariationsIndex := uint32(VariationsNotFoundIndex), uint32(VariationsNotFoundIndex)
	if s.gsub != nil {
		gsubVariationsIndex = s.gsub.FindVariationsIndex(s.normalizedCoordsI)
	}
	if s.gpos != nil {
		gposVariationsIndex = s.gpos.FindVariationsIndex(s.normalizedCoordsI)
	}
	m := compileMapWithVariations(s.gsub, s.gpos, useMapFeatures(buf, features), buf.Script, buf.Language, gsubVariationsIndex, gposVariationsIndex)

	// Step 1.6: Masks
	// HarfBuzz: hb_set_unicode_props sets the global mask, hb_ot_rotate_chars
	// adds rtlm (kept here), hb_ot_shape_setup_masks (hb-ot-shape.cc:741-773)
	// adds the fraction masks, the shaper's masks and the user ranges.
	for i := range buf.Info {
		buf.Info[i].Mask = m.GlobalMask | buf.Info[i].Mask&maskRtlm
	}
	fractions := s.compileFractionPlan(buf, features, gsubVariationsIndex)
	setupMasksFraction(buf, &fractions)

	// HarfBuzz: setup_masks_use() calling setup_masks_arabic_plan()
	useArabicJoining := hasArabicJoining(buf.Script)
	if useArabicJoining {
		s.setupMasksArabicPlan(buf)
	}
	m.setupUserFeatureMasks(buf, features)

	// Step 2: Map codepoints to glyphs
	s.mapCodepointsToGlyphs(buf)

	// Step 2b: Set glyph classes from GDEF (or synthesize from Unicode)
	// HarfBuzz: this is done in the main shaping pipeline (hb-ot-shape.cc)
	// and is needed for zeroMarkWidthsByGDEF to correctly identify marks.
	s.setGlyphClasses(buf)

	// Step 3: Setup USE categories on GlyphInfo
	// HarfBuzz: setup_masks_use() -> info.use_category() = data[cp]
	s.setupUSECategories(buf)

	// Step 4: GSUB, stage by stage with the pauses of collect_features_use
	// (hb-ot-shaper-use.cc:110-146)
	rphfFound := m.hasFeature(useRphfFeature)
	var topographical [4]bool
	for i, tag := range useTopographicalFeatures {
		topographical[i] = m.hasFeature(tag)
	}
	hasBroken := false
	m.applyGSUBStages(s.gsub, buf, s.font, s.gdef, useGSUBStages, func(stage int) {
		switch stage {
		case useStageSetupSyllables:
			// HarfBuzz: setup_syllables_use(), hb-ot-shaper-use.cc:313-326
			hasBroken = s.findUSESyllables(buf)
			unsafeToBreakSyllables(buf)
			if rphfFound {
				s.setupRphfMask(buf)
			}
			if !useArabicJoining {
				s.setupTopographicalMasks(buf, topographical)
			}
		case useStageClearBeforeRphf, useStageClearBeforePref:
			// HarfBuzz: _hb_clear_substitution_flags
			clearSubstitutionFlags(buf)
		case useStageRecordRphf:
			if rphfFound {
				recordRphfUSE(buf)
			}
		case useStageRecordPref:
			recordPrefUSE(buf)
		case useStageReorder:
			// HarfBuzz: reorder_use(), dotted circles first
			s.reorderUSE(buf, hasBroken)
		}
	})
	// The fraction masks are fixed bits; no later pass may see them
	// (see fractions.go).
	for i := range buf.Info {
		buf.Info[i].Mask &^= maskNumr | maskFrac | maskDnom
	}

	// Step 14: Set base advances
	s.setBaseAdvances(buf)

	// Step 15: Zero mark widths (EARLY mode - before GPOS!)
	// HarfBuzz: zero_width_marks = HB_OT_SHAPE_ZERO_WIDTH_MARKS_BY_GDEF_EARLY
	s.zeroMarkWidthsByGDEFEarly(buf)

	// Step 16: Apply GPOS features
	_, gposFeatures := s.categorizeFeatures(features)
	gposFeatures = append(gposFeatures, s.getUSEGPOSFeatures()...)
	s.applyGPOS(buf, gposFeatures)

	// Step 16b: Zero width of default ignorables
	// HarfBuzz: hb_ot_zero_width_default_ignorables() in hb-ot-shape.cc:1085
	zeroWidthDefaultIgnorables(buf)

	// Step 16c: Propagate attachment offsets (cursive → marks)
	// HarfBuzz: GPOS::position_finish_offsets() in hb-ot-shape.cc:1086
	PropagateAttachmentOffsets(buf.Pos, buf.Direction)

	// Step 17: Reverse buffer if RTL
	if buf.Direction == DirectionRTL {
		s.reverseBuffer(buf)
	}
}

// setupUSECategories assigns USE categories to each glyph's USECategory field.
// HarfBuzz equivalent: setup_masks_use() -> info.use_category() = data[cp]
func (s *Shaper) setupUSECategories(buf *Buffer) {
	for i := range buf.Info {
		buf.Info[i].USECategory = uint8(getUSECategory(buf.Info[i].Codepoint))
	}
}

// findUSESyllables runs the Ragel state machine and stores syllable data on GlyphInfo.
// Returns true if any broken clusters were found.
func (s *Shaper) findUSESyllables(buf *Buffer) bool {
	// Build temporary USESyllableInfo slice for the state machine
	syllables := make([]USESyllableInfo, len(buf.Info))
	for i := range buf.Info {
		syllables[i].Category = USECategory(buf.Info[i].USECategory)
		syllables[i].Codepoint = buf.Info[i].Codepoint
	}

	hasBroken := FindSyllablesUSE(syllables)

	// Copy results back to buffer
	for i := range syllables {
		buf.Info[i].Syllable = syllables[i].Syllable
	}

	return hasBroken
}

// setupRphfMask sets up masks for rphf (repha) feature.
// HarfBuzz equivalent: setup_rphf_mask() in hb-ot-shaper-use.cc:213-229
func (s *Shaper) setupRphfMask(buf *Buffer) {
	n := len(buf.Info)
	i := 0

	for i < n {
		syllable := buf.Info[i].Syllable
		start := i

		end := i + 1
		for end < n && buf.Info[end].Syllable == syllable {
			end++
		}

		// Mark first 1 or 3 chars for rphf
		var limit int
		if USECategory(buf.Info[start].USECategory) == USE_R {
			limit = 1
		} else {
			limit = min(3, end-start)
		}

		for j := start; j < start+limit; j++ {
			buf.Info[j].Mask |= MaskRphf
		}

		i = end
	}
}

// recordRphfUSE marks a substituted repha as USE(R).
// HarfBuzz equivalent: record_rphf_use() in hb-ot-shaper-use.cc:328-349
func recordRphfUSE(buf *Buffer) {
	for start, n := 0, len(buf.Info); start < n; {
		end := start + 1
		for end < n && buf.Info[end].Syllable == buf.Info[start].Syllable {
			end++
		}
		for j := start; j < end && buf.Info[j].Mask&MaskRphf != 0; j++ {
			if buf.Info[j].GlyphProps&GlyphPropsSubstituted != 0 {
				buf.Info[j].USECategory = uint8(USE_R)
				break
			}
		}
		start = end
	}
}

// recordPrefUSE marks a substituted pref as VPre, as they behave the
// same way.
// HarfBuzz equivalent: record_pref_use() in hb-ot-shaper-use.cc:351-369
func recordPrefUSE(buf *Buffer) {
	for start, n := 0, len(buf.Info); start < n; {
		end := start + 1
		for end < n && buf.Info[end].Syllable == buf.Info[start].Syllable {
			end++
		}
		for j := start; j < end; j++ {
			if buf.Info[j].GlyphProps&GlyphPropsSubstituted != 0 {
				buf.Info[j].USECategory = uint8(USE_VPre)
				break
			}
		}
		start = end
	}
}

// The GSUB stages of the USE plan: the pauses of hb_ot_shape_collect_features
// (after rvrn) and collect_features_use, numbered by the stage they end.
const (
	useStageRvrn            = iota // pause (nullptr) after rvrn
	useStageSetupSyllables         // setup_syllables_use
	useStageClearBeforeRphf        // _hb_clear_substitution_flags
	useStageRecordRphf             // record_rphf_use
	useStageClearBeforePref        // _hb_clear_substitution_flags
	useStageRecordPref             // record_pref_use
	useStageReorder                // reorder_use
	useStageClearSyllables         // hb_syllabic_clear_var
	useStageTopographical          // pause (nullptr) after the topographical features
	useStageFinal                  // the rest, ended by compile()'s own pause
	useGSUBStages
)

// useMapFeatures returns the features of the USE plan with their GSUB
// stages, in the order HarfBuzz adds them.
// HarfBuzz equivalent: hb_ot_shape_collect_features() in hb-ot-shape.cc:309-388
// with collect_features_use() in hb-ot-shaper-use.cc:110-146
func useMapFeatures(buf *Buffer, userFeatures []Feature) []Feature {
	var fs []Feature
	add := func(stage int, f Feature) {
		f.stage = stage
		fs = append(fs, f)
	}
	global := func(stage int, tag Tag) { add(stage, Feature{Tag: tag, Value: 1}) }

	global(useStageRvrn, MakeTag('r', 'v', 'r', 'n'))

	stage := useStageSetupSyllables
	switch buf.Direction {
	case DirectionLTR:
		global(stage, MakeTag('l', 't', 'r', 'a'))
		global(stage, MakeTag('l', 't', 'r', 'm'))
	case DirectionRTL:
		global(stage, MakeTag('r', 't', 'l', 'a'))
		add(stage, Feature{Tag: MakeTag('r', 't', 'l', 'm'), Value: 1, nonGlobal: true, fixedMask: maskRtlm})
	}
	// Automatic fractions
	add(stage, Feature{Tag: tagFrac, Value: 1, nonGlobal: true, fixedMask: maskFrac})
	add(stage, Feature{Tag: tagNumr, Value: 1, nonGlobal: true, fixedMask: maskNumr})
	add(stage, Feature{Tag: tagDnom, Value: 1, nonGlobal: true, fixedMask: maskDnom})
	// Random!
	add(stage, Feature{Tag: MakeTag('r', 'a', 'n', 'd'), Value: otMapMaxValue, Random: true})
	global(stage, MakeTag('H', 'a', 'r', 'f')) // Considered required.
	global(stage, MakeTag('H', 'A', 'R', 'F')) // Considered discretionary.

	// "Default glyph pre-processing group"
	stage = useStageClearBeforeRphf
	add(stage, Feature{Tag: MakeTag('l', 'o', 'c', 'l'), Value: 1, PerSyllable: true})
	add(stage, Feature{Tag: MakeTag('c', 'c', 'm', 'p'), Value: 1, PerSyllable: true})
	add(stage, Feature{Tag: MakeTag('n', 'u', 'k', 't'), Value: 1, PerSyllable: true})
	add(stage, Feature{Tag: MakeTag('a', 'k', 'h', 'n'), Value: 1, PerSyllable: true, ManualZWJ: true})

	// "Reordering group"
	add(useStageRecordRphf, Feature{Tag: useRphfFeature, Value: 1, nonGlobal: true, PerSyllable: true, ManualZWJ: true})
	add(useStageRecordPref, Feature{Tag: usePrefFeature, Value: 1, PerSyllable: true, ManualZWJ: true})

	// "Orthographic unit shaping group"
	for _, tag := range useBasicFeatures {
		add(useStageReorder, Feature{Tag: tag, Value: 1, PerSyllable: true, ManualZWJ: true})
	}

	// "Topographical features"
	for _, tag := range useTopographicalFeatures {
		add(useStageTopographical, Feature{Tag: tag, Value: 1, nonGlobal: true})
	}

	// "Standard typographic presentation"
	stage = useStageFinal
	for _, tag := range useOtherFeatures {
		add(stage, Feature{Tag: tag, Value: 1, ManualZWJ: true})
	}
	global(stage, MakeTag('B', 'u', 'z', 'z')) // Considered required.
	global(stage, MakeTag('B', 'U', 'Z', 'Z')) // Considered discretionary.
	// common_features[] (hb-ot-shape.cc:280-289)
	for _, tag := range []Tag{MakeTag('a', 'b', 'v', 'm'), MakeTag('b', 'l', 'w', 'm'), MakeTag('c', 'c', 'm', 'p'), MakeTag('l', 'o', 'c', 'l')} {
		global(stage, tag)
	}
	// mark and mkmk are F_GLOBAL_MANUAL_JOINERS
	add(stage, Feature{Tag: MakeTag('m', 'a', 'r', 'k'), Value: 1, ManualZWJ: true})
	add(stage, Feature{Tag: MakeTag('m', 'k', 'm', 'k'), Value: 1, ManualZWJ: true})
	global(stage, MakeTag('r', 'l', 'i', 'g'))
	if buf.Direction.IsHorizontal() {
		// horizontal_features[] (hb-ot-shape.cc:292-301)
		for _, tag := range []Tag{MakeTag('c', 'a', 'l', 't'), MakeTag('c', 'l', 'i', 'g'), MakeTag('c', 'u', 'r', 's'), MakeTag('d', 'i', 's', 't'), MakeTag('k', 'e', 'r', 'n'), MakeTag('l', 'i', 'g', 'a'), MakeTag('r', 'c', 'l', 't')} {
			global(stage, tag)
		}
	} else {
		add(stage, Feature{Tag: MakeTag('v', 'k', 'r', 'n'), Value: 0})
		global(stage, MakeTag('v', 'e', 'r', 't'))
	}
	for _, f := range userFeatures {
		add(stage, f)
	}
	return fs
}

// reorderUSE reorders glyphs within syllables.
// HarfBuzz equivalent: reorder_use() in hb-ot-shaper-use.cc:447-470
// In HarfBuzz, this function first inserts dotted circles for broken clusters,
// then reorders each syllable.
func (s *Shaper) reorderUSE(buf *Buffer, hasBroken bool) {
	// HarfBuzz: hb_syllabic_insert_dotted_circles() called inside reorder_use()
	// This happens AFTER basic features, not before pre-processing.
	if hasBroken {
		accessor := &useSyllableAccessor{buf: buf}
		if s.insertSyllabicDottedCircles(buf, accessor,
			uint8(USE_BrokenCluster),
			uint8(USE_B),
			int(USE_R),
			-1) {
			// Set USECategory on inserted dotted circles.
			// The generic function copies Syllable but doesn't know about USECategory.
			// We set it here: dotted circle (U+25CC) gets USE_B category.
			for i := range buf.Info {
				if buf.Info[i].Codepoint == 0x25CC && buf.Info[i].USECategory == 0 {
					buf.Info[i].USECategory = uint8(USE_B)
				}
			}
		}
	}

	n := len(buf.Info)
	i := 0

	for i < n {
		syllable := buf.Info[i].Syllable
		start := i

		end := i + 1
		for end < n && buf.Info[end].Syllable == syllable {
			end++
		}

		s.reorderSyllableUSE(buf, start, end)

		i = end
	}
}

// reorderSyllableUSE reorders a single syllable.
// HarfBuzz equivalent: reorder_syllable_use() in hb-ot-shaper-use.cc:361-445
func (s *Shaper) reorderSyllableUSE(buf *Buffer, start, end int) {
	syllableType := USESyllableType(buf.Info[start].Syllable & 0x0F)

	if syllableType != USE_ViramaTerminatedCluster &&
		syllableType != USE_SakotTerminatedCluster &&
		syllableType != USE_StandardCluster &&
		syllableType != USE_SymbolCluster &&
		syllableType != USE_BrokenCluster {
		return
	}

	// Move repha (R) forward
	if USECategory(buf.Info[start].USECategory) == USE_R && end-start > 1 {
		s.moveRephaForward(buf, start, end)
	}

	// Move VPre and VMPre backward
	s.movePreBasesBackward(buf, start, end)
}

// moveRephaForward moves repha toward the end, before post-base glyphs.
// HarfBuzz equivalent: reorder_syllable_use() lines 397-421
func (s *Shaper) moveRephaForward(buf *Buffer, start, end int) {
	insertPos := end - 1
	for i := start + 1; i < end; i++ {
		cat := USECategory(buf.Info[i].USECategory)
		if isUSEPostBase(cat) || isUSEHalant(cat, &buf.Info[i]) {
			insertPos = i - 1
			break
		}
	}

	if insertPos <= start {
		return
	}

	buf.MergeClusters(start, insertPos+1)

	saved := buf.Info[start]
	copy(buf.Info[start:insertPos], buf.Info[start+1:insertPos+1])
	buf.Info[insertPos] = saved

	if len(buf.Pos) > insertPos {
		savedPos := buf.Pos[start]
		copy(buf.Pos[start:insertPos], buf.Pos[start+1:insertPos+1])
		buf.Pos[insertPos] = savedPos
	}
}

// movePreBasesBackward moves VPre and VMPre backward to after halant.
// HarfBuzz equivalent: reorder_syllable_use() lines 423-444
func (s *Shaper) movePreBasesBackward(buf *Buffer, start, end int) {
	j := start
	for i := start; i < end; i++ {
		cat := USECategory(buf.Info[i].USECategory)
		if isUSEHalant(cat, &buf.Info[i]) {
			j = i + 1
		} else if (cat == USE_VPre || cat == USE_VMPre) && buf.Info[i].GetLigComp() == 0 && j < i {
			buf.MergeClusters(j, i+1)

			saved := buf.Info[i]
			copy(buf.Info[j+1:i+1], buf.Info[j:i])
			buf.Info[j] = saved

			if len(buf.Pos) > i {
				savedPos := buf.Pos[i]
				copy(buf.Pos[j+1:i+1], buf.Pos[j:i])
				buf.Pos[j] = savedPos
			}
		}
	}
}

// setupTopographicalMasks sets up masks for isol/init/medi/fina features.
// HarfBuzz equivalent: setup_topographical_masks() in hb-ot-shaper-use.cc:231-310
var joiningFormToMask = [4]uint32{
	MaskIsol, // JoiningFormIsol
	MaskInit, // JoiningFormInit
	MaskMedi, // JoiningFormMedi
	MaskFina, // JoiningFormFina
}

func (s *Shaper) setupTopographicalMasks(buf *Buffer, found [4]bool) {
	// HarfBuzz uses plan->map.get_1_mask(); a feature the font does not
	// have gets mask 0. textshape assigns the topographical masks fixed
	// bits, found says which of the features the map has.
	var masks [4]uint32
	var allMasks uint32
	for i := 0; i < 4; i++ {
		if found[i] {
			masks[i] = joiningFormToMask[i]
		}
		allMasks |= masks[i]
	}
	if allMasks == 0 {
		return
	}
	otherMasks := ^allMasks

	info := buf.Info
	n := len(info)
	lastStart := 0
	lastForm := JoiningFormNone
	for start := 0; start < n; {
		end := start + 1
		for end < n && info[end].Syllable == info[start].Syllable {
			end++
		}

		syllableType := USESyllableType(info[start].Syllable & 0x0F)
		// Generic bases can take marks, but don't join neighbouring words.
		base := start
		if USECategory(info[base].USECategory) == USE_R || USECategory(info[base].USECategory) == USE_CS {
			base++
		}
		if base < end && USECategory(info[base].USECategory) == USE_GB {
			syllableType = USE_NonCluster
		}

		switch syllableType {
		case USE_HieroglyphCluster, USE_NonCluster, USE_SymbolCluster:
			// These don't join.
			if lastForm != JoiningFormNone {
				buf.unsafeToConcat(lastStart, end)
			}
			lastForm = JoiningFormNone

		case USE_ViramaTerminatedCluster, USE_SakotTerminatedCluster, USE_StandardCluster,
			USE_NumberJoinerTerminatedCluster, USE_NumeralCluster, USE_BrokenCluster:
			join := lastForm == JoiningFormFina || lastForm == JoiningFormIsol
			buf.unsafeToConcat(lastStart, end)

			if join {
				buf.unsafeToBreak(lastStart, end)
				// Fixup previous syllable's form.
				if lastForm == JoiningFormFina {
					lastForm = JoiningFormMedi
				} else {
					lastForm = JoiningFormInit
				}
				for i := lastStart; i < start; i++ {
					info[i].Mask = (info[i].Mask & otherMasks) | masks[lastForm]
				}
			}

			// Form for this syllable.
			if join {
				lastForm = JoiningFormFina
			} else {
				lastForm = JoiningFormIsol
			}
			for i := start; i < end; i++ {
				info[i].Mask = (info[i].Mask & otherMasks) | masks[lastForm]
			}
		}

		lastStart = start
		// ZWNJ can be retained inside the preceding syllable.
		for i := start; i < end; i++ {
			if USECategory(info[i].USECategory) == USE_ZWNJ {
				lastForm = JoiningFormNone
				break
			}
		}
		start = end
	}
}

// getUSEGPOSFeatures returns GPOS features for USE shaping.
// HarfBuzz: common_features[] + horizontal_features[] in hb-ot-shape.cc:295-318
func (s *Shaper) getUSEGPOSFeatures() []Feature {
	features := []Feature{
		{Tag: MakeTag('a', 'b', 'v', 'm'), Value: 1}, // Above-base Mark Positioning
		{Tag: MakeTag('b', 'l', 'w', 'm'), Value: 1}, // Below-base Mark Positioning
		{Tag: MakeTag('m', 'a', 'r', 'k'), Value: 1}, // Mark Positioning
		{Tag: MakeTag('m', 'k', 'm', 'k'), Value: 1}, // Mark-to-Mark Positioning
		{Tag: MakeTag('c', 'u', 'r', 's'), Value: 1}, // Cursive Positioning
		{Tag: MakeTag('d', 'i', 's', 't'), Value: 1}, // Distances
		{Tag: MakeTag('k', 'e', 'r', 'n'), Value: 1}, // Kerning
	}
	return features
}

// isUSEPostBase returns true if the category is a post-base element.
func isUSEPostBase(cat USECategory) bool {
	switch cat {
	case USE_FAbv, USE_FBlw, USE_FPst, USE_FMAbv, USE_FMBlw, USE_FMPst,
		USE_MAbv, USE_MBlw, USE_MPst, USE_MPre,
		USE_VAbv, USE_VBlw, USE_VPst, USE_VPre,
		USE_VMAbv, USE_VMBlw, USE_VMPst, USE_VMPre:
		return true
	}
	return false
}

// clearSubstitutionFlags clears the SUBSTITUTED flag on all glyphs.
// HarfBuzz equivalent: _hb_clear_substitution_flags() in hb-ot-layout.hh
// IMPORTANT: Only clears SUBSTITUTED, NOT LIGATED or MULTIPLIED.
// HarfBuzz: _hb_glyph_info_clear_substituted() only clears HB_OT_LAYOUT_GLYPH_PROPS_SUBSTITUTED.
// The LIGATED flag must be preserved for is_halant_use() checks during reordering.
func clearSubstitutionFlags(buf *Buffer) {
	for i := range buf.Info {
		buf.Info[i].GlyphProps &^= GlyphPropsSubstituted
	}
}

// composeUSE is the USE shaper's compose filter.
// HarfBuzz equivalent: compose_use() in hb-ot-shaper-use.cc:481-492
func composeUSE(a, _ Codepoint) bool {
	return !IsUnicodeMark(a)
}
