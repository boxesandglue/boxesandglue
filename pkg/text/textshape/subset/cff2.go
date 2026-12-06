package subset

import (
	"encoding/binary"
	"fmt"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// CFF2 DICT operators the subsetter rewrites.
// https://learn.microsoft.com/en-us/typography/opentype/spec/cff2#table-9-top-dict-operator-entries
const (
	cff2OpCharStrings = 17
	cff2OpPrivate     = 18
	cff2OpSubrs       = 19
	cff2OpVstore      = 24
	cff2OpFDArray     = 12<<8 | 36
	cff2OpFDSelect    = 12<<8 | 37
)

// csVarState is the variation state of a CFF2 CharString for the
// subroutine walkers: blend consumes n*k+1 operands and leaves the n
// default values on the stack, vsindex selects the VarData of the
// following blends. The walkers take nil for CFF1.
// HarfBuzz equivalent: the ivs and region count of cff2_cs_interp_env_t
// in hb-cff2-interp-cs.hh:150-183 and cff2_cs_opset_t::process_blend at
// :290-314 (blend_arg_t keeps the n values on the stack)
type csVarState struct {
	vs  *ot.ItemVariationStore
	ivs int
}

// processOp applies vsindex (15) or blend (16) to the walker's stack.
func (v *csVarState) processOp(op int, stack *[]int) {
	s := *stack
	if len(s) == 0 {
		return
	}
	top := s[len(s)-1]
	s = s[:len(s)-1]
	switch op {
	case 15: // vsindex
		if top >= 0 {
			v.ivs = top
		}
		s = s[:0]
	case 16: // blend
		k := 0
		if v.vs != nil {
			k = v.vs.RegionIndexCount(v.ivs)
		}
		if drop := top * k; top < 0 || drop > len(s) {
			s = s[:0]
		} else {
			s = s[:len(s)-drop]
		}
	}
	*stack = s
}

// subsetCFF2 creates the subset CFF2 table. Without instancing the
// CharStrings keep their blends, the subroutines are subset and
// renumbered like in CFF1, the Font DICTs the retained glyphs use are
// kept, and the ItemVariationStore is copied unchanged; FlagNoHinting and
// desubroutinizing are not supported then, like for CFF1. A full
// instance is written by instanceCFF2.
// HarfBuzz equivalent: cff2_subset_plan::create and
// OT::cff2::accelerator_subset_t::serialize in hb-subset-cff2.cc:1091-1312
// and :1790-1926 (the branch without instancing)
func (p *Plan) subsetCFF2() ([]byte, error) {
	c := p.cff2

	// Make sure notdef is first.
	if old, ok := p.reverseMap[0]; ok && old != 0 {
		return nil, fmt.Errorf("CFF2: glyph 0 of the subset is glyph %d", old)
	}
	oldGID := func(gid int) ot.GlyphID {
		if old, ok := p.reverseMap[ot.GlyphID(gid)]; ok {
			return old
		}
		return ot.GlyphID(gid)
	}

	// 1. FDSelect and the Font DICTs it keeps. Without an FDSelect every
	// glyph uses Font DICT 0.
	// HarfBuzz equivalent: hb_plan_subset_cff_fdselect in
	// hb-subset-cff-common.cc:48-150
	var fdSelect []byte
	fdmap := []int{0} // new FD index -> old FD index
	if c.FDSelect != nil {
		var err error
		if fdSelect, fdmap, err = planCFF2FDSelect(c, p.numOutputGlyphs, oldGID); err != nil {
			return nil, err
		}
	}
	if len(c.FDArray) == 0 {
		return nil, fmt.Errorf("CFF2: empty FDArray")
	}
	// HarfBuzz equivalent: hb-subset-cff2.cc:1213-1214 (pinned)
	if p.IsInstanced() && p.allAxesPinned {
		return p.instanceCFF2(oldGID, fdmap, fdSelect, nil)
	}
	// Partial instances: some axes pinned or limited, others kept.
	// Without a variation store the CharStrings are only flattened.
	// HarfBuzz equivalent: hb-subset-cff2.cc:1221-1226
	if p.IsInstanced() {
		var inst *cff2InstancingPlan
		if c.VarStore != nil {
			var err error
			if inst, err = newCFF2InstancingPlan(c, p); err != nil {
				return nil, err
			}
		}
		return p.instanceCFF2(oldGID, fdmap, fdSelect, inst)
	}

	newVars := func(fd int) *csVarState {
		return &csVarState{vs: c.VarStore, ivs: c.FDArray[fd].IVS}
	}
	globalBias := calcSubrBias(len(c.GlobalSubrs))

	// 2. CharStrings of the retained glyphs and the subroutine closures,
	// the local ones per Font DICT. The padding slots of FlagRetainGIDs
	// get an empty CharString: CFF2 has no endchar.
	// HarfBuzz equivalent: subr_subsetter_t::subset in
	// hb-subset-cff-common.hh:770-875 (endchar_op OpCode_Invalid)
	charStrings := make([][]byte, p.numOutputGlyphs)
	glyphFD := make([]int, p.numOutputGlyphs)
	globalClosure := make(map[int]bool)
	localClosures := make([]map[int]bool, len(c.FDArray))
	globalHints := make(map[int]int)
	localHints := make([]map[int]int, len(c.FDArray))
	for i := range localClosures {
		localClosures[i] = make(map[int]bool)
		localHints[i] = make(map[int]int)
	}
	for newGID := 0; newGID < p.numOutputGlyphs; newGID++ {
		old := oldGID(newGID)
		if !p.glyphSet[old] || int(old) >= len(c.CharStrings) {
			charStrings[newGID] = []byte{}
			glyphFD[newGID] = -1
			continue
		}
		fd := c.FDIndex(old)
		if fd >= len(c.FDArray) {
			return nil, fmt.Errorf("CFF2: glyph %d has Font DICT %d of %d", old, fd, len(c.FDArray))
		}
		cs := c.CharStrings[old]
		charStrings[newGID] = cs
		glyphFD[newGID] = fd
		subrs := c.FDArray[fd].LocalSubrs
		hintCount := 0
		stack := make([]int, 0, 48)
		collectSubrsFromCharString(cs, c.GlobalSubrs, subrs, globalBias, calcSubrBias(len(subrs)),
			globalClosure, localClosures[fd], &hintCount, &stack, 0,
			&subrHintCounts{global: globalHints, local: localHints[fd]}, subrRef{}, newVars(fd))
	}

	// 3. Renumber the subroutines and re-encode the CharStrings.
	// HarfBuzz equivalent: subr_subsetter_t::encode_charstrings
	globalRemap := newSubrRemap()
	globalRemap.create(globalClosure)
	localRemaps := make([]*subrRemap, len(localClosures))
	for fd := range localClosures {
		localRemaps[fd] = newSubrRemap()
		localRemaps[fd].create(localClosures[fd])
	}
	for i, fd := range glyphFD {
		if fd < 0 {
			continue
		}
		subrs := c.FDArray[fd].LocalSubrs
		localBias := calcSubrBias(len(subrs))
		hc := computeTotalHintCount(charStrings[i], c.GlobalSubrs, subrs, globalBias, localBias, newVars(fd))
		charStrings[i] = remapCharStringSubrs(charStrings[i], globalRemap, localRemaps[fd], globalBias, localBias, hc)
	}
	// Without FlagNotdefOutline the .notdef CharString is empty (CFF2
	// has no width and no endchar); its subroutines stay in the closure.
	// HarfBuzz equivalent: subr_subsetter_t::encode_charstrings in
	// hb-subset-cff-common.hh:1057-1073 (HarfBuzz 8f643f1bd)
	if p.input.Flags&FlagNotdefOutline == 0 && len(glyphFD) > 0 && glyphFD[0] >= 0 {
		charStrings[0] = []byte{}
	}

	// 4. The retained subroutines. A local call inside a global subr is
	// remapped with the local subrs of Font DICT 0.
	// HarfBuzz equivalent: subr_subsetter_t::encode_globalsubrs and
	// encode_localsubrs
	subrs0 := c.FDArray[0].LocalSubrs
	globalSubrs := extractUsedSubrs(c.GlobalSubrs, globalClosure, globalHints, globalRemap, localRemaps[0],
		c.GlobalSubrs, subrs0, globalBias, calcSubrBias(len(subrs0)), func() *csVarState { return newVars(0) })
	localSubrs := make([][][]byte, len(fdmap))
	for i, old := range fdmap {
		subrs := c.FDArray[old].LocalSubrs
		localSubrs[i] = extractUsedSubrs(subrs, localClosures[old], localHints[old], globalRemap, localRemaps[old],
			c.GlobalSubrs, subrs, globalBias, calcSubrBias(len(subrs)), func() *csVarState { return newVars(old) })
	}

	privateDicts := make([][]byte, len(fdmap))
	for i, old := range fdmap {
		privateDicts[i] = cff2PrivateDictBytes(c.FDArray[old].PrivateOps, len(localSubrs[i]) > 0)
	}
	var varStore []byte
	if c.VarStore != nil {
		varStore = binary.BigEndian.AppendUint16(nil, uint16(len(c.VarStoreData)))
		varStore = append(varStore, c.VarStoreData...)
	}
	return serializeCFF2(c, fdmap, fdSelect, charStrings, globalSubrs, localSubrs, privateDicts, varStore), nil
}

// planCFF2FDSelect returns the FDSelect of the subset, format 3 or, with
// more than 255 Font DICTs, format 4, and the old index of each Font DICT
// it keeps in ascending order. A padding slot of FlagRetainGIDs keeps the
// Font DICT of the old glyph with its number, like fontTools does.
// HarfBuzz equivalent: hb_plan_subset_cff_fdselect and
// hb_serialize_cff_fdselect in hb-subset-cff-common.cc:48-227
// (CFF_SERIALIZE_FDSELECT_0 is not set)
func planCFF2FDSelect(c *ot.CFF2, numGlyphs int, oldGID func(int) ot.GlyphID) ([]byte, []int, error) {
	type fdRange struct{ first, fd int }
	var ranges []fdRange
	used := make(map[int]bool)
	for gid := 0; gid < numGlyphs; gid++ {
		fd := c.FDIndex(oldGID(gid))
		if len(ranges) == 0 || ranges[len(ranges)-1].fd != fd {
			ranges = append(ranges, fdRange{gid, fd})
			used[fd] = true
		}
	}
	fdmap := make([]int, 0, len(used))
	for fd := range used {
		if fd >= len(c.FDArray) {
			return nil, nil, fmt.Errorf("CFF2: Font DICT %d of %d", fd, len(c.FDArray))
		}
		fdmap = append(fdmap, fd)
	}
	sort.Ints(fdmap)
	newFD := make(map[int]int, len(fdmap))
	for i, fd := range fdmap {
		newFD[fd] = i
	}

	var b []byte
	if len(fdmap) > 0xff {
		b = binary.BigEndian.AppendUint32(append(b, 4), uint32(len(ranges)))
		for _, r := range ranges {
			b = binary.BigEndian.AppendUint32(b, uint32(r.first))
			b = binary.BigEndian.AppendUint16(b, uint16(newFD[r.fd]))
		}
		b = binary.BigEndian.AppendUint32(b, uint32(numGlyphs))
	} else {
		b = binary.BigEndian.AppendUint16(append(b, 3), uint16(len(ranges)))
		for _, r := range ranges {
			b = binary.BigEndian.AppendUint16(b, uint16(r.first))
			b = append(b, byte(newFD[r.fd]))
		}
		b = binary.BigEndian.AppendUint16(b, uint16(numGlyphs))
	}
	return b, fdmap, nil
}

// cff2PrivateDictBytes writes a Private DICT of the subset: every
// operator is copied, the blends included, and Subrs points to the local
// subrs that follow the DICT, or is dropped when there are none.
// HarfBuzz equivalent: cff2_private_dict_op_serializer_t::serialize in
// hb-subset-cff2.cc:1050-1081 (not pinned, no instancer)
func cff2PrivateDictBytes(ops []ot.DictOp, hasSubrs bool) []byte {
	size := 0
	for _, op := range ops {
		if op.Op == cff2OpSubrs {
			if hasSubrs {
				size += 4 // 28 hi lo 19
			}
			continue
		}
		size += len(op.Data)
	}
	b := make([]byte, 0, size)
	for _, op := range ops {
		if op.Op == cff2OpSubrs {
			if hasSubrs {
				b = appendCFFOp(appendCFFInt2(b, size), op.Op)
			}
			continue
		}
		b = append(b, op.Data...)
	}
	return b
}

// serializeCFF2 writes the subset CFF2 table. The objects are laid out as
// HarfBuzz' serializer packs them: header, Top DICT, Global Subrs,
// ItemVariationStore, FDArray, FDSelect, the Private DICT of each Font
// DICT followed by its local subrs, CharStrings. privateDicts holds the
// Private DICT of each new Font DICT; without keepVarStore the
// ItemVariationStore and the vstore operator are dropped (instancing).
// Like the serializer, which shares identical objects, Font DICTs whose
// Private DICTs are equal and have no local subrs point to one Private
// DICT. Offsets in
// DICTs have fixed widths, so the DICT sizes do not depend on them.
// HarfBuzz equivalent: OT::cff2::accelerator_subset_t::serialize in
// hb-subset-cff2.cc:1790-1926
func serializeCFF2(c *ot.CFF2, fdmap []int, fdSelect []byte, charStrings, globalSubrs [][]byte, localSubrs [][][]byte, privateDicts [][]byte, varStore []byte) []byte {
	charStringsINDEX := buildINDEXCount(charStrings, 4)
	globalSubrsINDEX := buildINDEXCount(globalSubrs, 4)

	// The Private DICTs and their local subrs, deduplicated in packing
	// order (the last Font DICT first). An empty Private DICT is no
	// object: the serializer does not pack objects of length 0, the Font
	// DICT gets offset 0 (objOf -1).
	type privObj struct {
		dict, subrs []byte
	}
	var objs []privObj // in packing order
	objOf := make([]int, len(fdmap))
	shared := make(map[string]int)
	for i := len(fdmap) - 1; i >= 0; i-- {
		hasSubrs := len(localSubrs[i]) > 0
		dict := privateDicts[i]
		if len(dict) == 0 {
			objOf[i] = -1
			continue
		}
		if !hasSubrs {
			if j, ok := shared[string(dict)]; ok {
				objOf[i] = j
				continue
			}
			shared[string(dict)] = len(objs)
		}
		o := privObj{dict: dict}
		if hasSubrs {
			o.subrs = buildINDEXCount(localSubrs[i], 4)
		}
		objOf[i] = len(objs)
		objs = append(objs, o)
	}

	// Font DICTs, with the Private operator written as a 2-byte size and
	// a 4-byte offset (HarfBuzz: cff_font_dict_op_serializer_t).
	fontDicts := func(privOff []int) [][]byte {
		dicts := make([][]byte, len(fdmap))
		for i, old := range fdmap {
			size, off := 0, 0
			if j := objOf[i]; j >= 0 {
				size, off = len(objs[j].dict), privOff[j]
			}
			var b []byte
			for _, op := range c.FDArray[old].Ops {
				if op.Op == cff2OpPrivate {
					b = appendCFFOp(appendCFFInt4(appendCFFInt2(b, size), off), op.Op)
					continue
				}
				b = append(b, op.Data...)
			}
			dicts[i] = b
		}
		return dicts
	}

	// Top DICT (HarfBuzz: cff2_top_dict_op_serializer_t). vstore is
	// dropped with the store.
	type links struct{ charStrings, fdArray, fdSelect, varStore int }
	topDict := func(l links) []byte {
		var b []byte
		for _, op := range c.TopDictOps {
			switch op.Op {
			case cff2OpCharStrings:
				b = appendCFFOp(appendCFFInt4(b, l.charStrings), op.Op)
			case cff2OpFDArray:
				b = appendCFFOp(appendCFFInt4(b, l.fdArray), op.Op)
			case cff2OpFDSelect:
				b = appendCFFOp(appendCFFInt4(b, l.fdSelect), op.Op)
			case cff2OpVstore:
				if varStore != nil {
					b = appendCFFOp(appendCFFInt4(b, l.varStore), op.Op)
				}
			default:
				b = append(b, op.Data...)
			}
		}
		return b
	}

	// The sizes do not depend on the offsets.
	privOff := make([]int, len(objs))
	fdArrayINDEX := buildINDEXCount(fontDicts(privOff), 4)
	topSize := len(topDict(links{}))

	var l links
	off := 5 + topSize + len(globalSubrsINDEX)
	if varStore != nil {
		l.varStore = off
		off += len(varStore)
	}
	l.fdArray = off
	off += len(fdArrayINDEX)
	if fdSelect != nil {
		l.fdSelect = off
		off += len(fdSelect)
	}
	for j := len(objs) - 1; j >= 0; j-- {
		privOff[j] = off
		off += len(objs[j].dict) + len(objs[j].subrs)
	}
	l.charStrings = off

	b := make([]byte, 0, off+len(charStringsINDEX))
	b = append(b, 2, 0, 5) // version 2.0, headerSize 5
	b = binary.BigEndian.AppendUint16(b, uint16(topSize))
	b = append(b, topDict(l)...)
	b = append(b, globalSubrsINDEX...)
	b = append(b, varStore...)
	b = append(b, buildINDEXCount(fontDicts(privOff), 4)...)
	b = append(b, fdSelect...)
	for j := len(objs) - 1; j >= 0; j-- {
		b = append(b, objs[j].dict...)
		b = append(b, objs[j].subrs...)
	}
	b = append(b, charStringsINDEX...)
	return b
}
