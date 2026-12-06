package subset

import (
	"math"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// DICT operators the downgrade writes.
const (
	cffOpFontBBox      = 5
	cffOpDefaultWidthX = 20
	cffOpNominalWidthX = 21
)

// cff1DefaultFontName is the font name of a downgraded CFF2 font.
// HarfBuzz equivalent: CFF1_DEFAULT_FONT_NAME in hb-subset-cff2-to-cff1.hh:45
const cff1DefaultFontName = "CFF1Font"

// csCommand is a CharString operator with its operands and, for hintmask
// and cntrmask, the mask bytes.
// HarfBuzz equivalent: cs_command_t in hb-subset-cff-common.hh:324-333
type csCommand struct {
	op   int
	args []float64
	mask []byte
}

// downgradeCFF2 reports whether the CFF2 table of the subset is written
// as CFF: FlagDowngradeCFF2 is set and all axes are pinned.
// HarfBuzz equivalent: OT::cff2::accelerator_subset_t::subset in
// hb-subset-cff2.cc:1935-1936 (cff2_plan.pinned)
func (p *Plan) downgradeCFF2() bool {
	return p.input.Flags&FlagDowngradeCFF2 != 0 && p.cff2 != nil && p.IsInstanced() && p.allAxesPinned
}

// cffWidthDeltaCost is the size in bytes of a width delta in a
// CharString.
// HarfBuzz equivalent: width_delta_cost in hb-cff-width-optimizer.hh:33-40
func cffWidthDeltaCost(delta int) uint32 {
	if delta < 0 {
		delta = -delta
	}
	switch {
	case delta <= 107:
		return 1
	case delta <= 1131:
		return 2
	}
	return 5
}

// optimizeCFFWidths chooses defaultWidthX and nominalWidthX so that the
// widths in the CharStrings take the fewest bytes. The costs are
// unsigned 32-bit values like in HarfBuzz, differences included.
// HarfBuzz equivalent: optimize_widths in hb-cff-width-optimizer.hh:112-203
// (from fontTools.cffLib.width)
func optimizeCFFWidths(widthList []uint32) (defaultWidth, nominalWidth uint32) {
	if len(widthList) == 0 {
		return 0, 0
	}
	freq := make(map[uint32]uint32)
	minW, maxW := widthList[0], widthList[0]
	for _, w := range widthList {
		freq[w]++
		minW = min(minW, w)
		maxW = max(maxW, w)
	}

	n := int(maxW-minW) + 1
	cumFrqU := make([]uint32, n)
	cumMaxU := make([]uint32, n)
	cumFrqD := make([]uint32, n)
	cumMaxD := make([]uint32, n)
	var v, m uint32
	for x := minW; x <= maxW; x++ {
		v += freq[x]
		m = max(m, freq[x])
		cumFrqU[x-minW], cumMaxU[x-minW] = v, m
	}
	v, m = 0, 0
	for x := int(maxW); x >= int(minW); x-- {
		v += freq[uint32(x)]
		m = max(m, freq[uint32(x)])
		cumFrqD[x-int(minW)], cumMaxD[x-int(minW)] = v, m
	}
	get := func(vec []uint32, x int) uint32 {
		if x < int(minW) || x > int(maxW) {
			return 0
		}
		return vec[x-int(minW)]
	}

	// Cost per nominal choice, without the default.
	nomnCost := func(x int) uint32 {
		return get(cumFrqU, x) + get(cumFrqU, x-108) + get(cumFrqU, x-1132)*3 +
			get(cumFrqD, x) + get(cumFrqD, x+108) + get(cumFrqD, x+1132)*3 -
			freq[uint32(x)]
	}
	// Saving per nominal choice by the best default.
	dfltCost := func(x int) uint32 {
		u := max(get(cumMaxU, x), get(cumMaxU, x-108)*2, get(cumMaxU, x-1132)*5)
		d := max(get(cumMaxD, x), get(cumMaxD, x+108)*2, get(cumMaxD, x+1132)*5)
		return max(u, d)
	}

	bestNominal := minW
	bestCost := nomnCost(int(minW)) - dfltCost(int(minW))
	for x := minW + 1; x <= maxW; x++ {
		if cost := nomnCost(int(x)) - dfltCost(int(x)); cost < bestCost {
			bestCost, bestNominal = cost, x
		}
	}

	bestDefault := bestNominal
	bestDefaultCost := uint32(math.MaxUint32)
	nom := int(bestNominal)
	for _, cand := range []int{nom, nom - 108, nom - 1132, nom + 108, nom + 1132} {
		if cand < int(minW) || cand > int(maxW) {
			continue
		}
		var cost uint32
		for w, f := range freq {
			if int(w) == cand {
				continue
			}
			cost += f * cffWidthDeltaCost(int(w)-nom)
		}
		if cost < bestDefaultCost {
			bestDefaultCost, bestDefault = cost, uint32(cand)
		}
	}
	return bestDefault, bestNominal
}

// cffIsZero reports whether a number is 0. HarfBuzz b45e6c7 truncated
// to int here, which turned fractional displacements into zeros; this is
// the corrected version from HarfBuzz main (117264edd, #6347).
// HarfBuzz equivalent: is_zero in hb-cff-specializer.hh:21-26 (main
// d7964c5c1)
func cffIsZero(v float64) bool {
	return v == 0
}

// generalizeCSCommands rewrites the moveto and lineto operators as
// rmoveto and rlineto and splits rlineto and rrcurveto into single
// segments.
// HarfBuzz equivalent: generalize_commands in hb-cff-specializer.hh:28-140
// (from fontTools.cffLib.specializer.generalizeCommands)
func generalizeCSCommands(commands []csCommand) []csCommand {
	result := make([]csCommand, 0, len(commands)*2)
	for _, cmd := range commands {
		switch cmd.op {
		case csOpHmoveto, csOpVmoveto:
			gen := csCommand{op: csOpRmoveto, args: make([]float64, 0, 2)}
			if len(cmd.args) >= 1 {
				if cmd.op == csOpHmoveto {
					gen.args = append(gen.args, cmd.args[0], 0)
				} else {
					gen.args = append(gen.args, 0, cmd.args[0])
				}
			}
			result = append(result, gen)
		case csOpHlineto, csOpVlineto:
			isH := cmd.op == csOpHlineto
			for j, a := range cmd.args {
				horizontal := j%2 == 1
				if isH {
					horizontal = j%2 == 0
				}
				if horizontal {
					result = append(result, csCommand{op: csOpRlineto, args: []float64{a, 0}})
				} else {
					result = append(result, csCommand{op: csOpRlineto, args: []float64{0, a}})
				}
			}
		case csOpRlineto:
			for j := 0; j+1 < len(cmd.args); j += 2 {
				result = append(result, csCommand{op: csOpRlineto, args: []float64{cmd.args[j], cmd.args[j+1]}})
			}
		case csOpRrcurveto:
			for j := 0; j+5 < len(cmd.args); j += 6 {
				result = append(result, csCommand{op: csOpRrcurveto, args: append([]float64(nil), cmd.args[j:j+6]...)})
			}
		default:
			result = append(result, cmd)
		}
	}
	return result
}

// combineCSCommands merges each command into the one before it wherever
// canCombine allows, from the last command to the first; a command that
// absorbed its successor is compared with the next one again.
// HarfBuzz equivalent: combine_commands in hb-cff-specializer.hh:142-171
// (main d7964c5c1)
func combineCSCommands(commands []csCommand, canCombine func(prev, cmd *csCommand) bool) []csCommand {
	count := len(commands)
	done := count // finished commands are in [done, count)
	for i := count - 1; i >= 0; i-- {
		prev := commands[i]
		for done < count && canCombine(&prev, &commands[done]) {
			prev.args = append(prev.args, commands[done].args...)
			done++
		}
		done--
		commands[done] = prev
	}
	return commands[done:]
}

// specializeCSCommands turns rmoveto and rlineto with a zero coordinate
// into their h and v forms and merges adjacent lineto and rrcurveto
// operators while the operands stay below maxstack. HarfBuzz b45e6c7
// merged hlineto and vlineto without looking at the number of their
// operands, which can turn a vertical line into a horizontal one (63 of
// the first 3000 glyphs of NotoSansCJKjp-VF at wght=700); the merge
// conditions are the corrected ones from HarfBuzz main (be6a74f30,
// #6346).
// HarfBuzz equivalent: specialize_commands in hb-cff-specializer.hh:183-247
// (main d7964c5c1)
func specializeCSCommands(commands []csCommand, maxstack int) []csCommand {
	if len(commands) == 0 {
		return commands
	}
	commands = generalizeCSCommands(commands)

	// Pass 1: h and v variants.
	for i := range commands {
		cmd := &commands[i]
		if (cmd.op == csOpRmoveto || cmd.op == csOpRlineto) && len(cmd.args) == 2 {
			dxZero, dyZero := cffIsZero(cmd.args[0]), cffIsZero(cmd.args[1])
			switch {
			case dxZero && !dyZero:
				if cmd.op == csOpRmoveto {
					cmd.op = csOpVmoveto
				} else {
					cmd.op = csOpVlineto
				}
				cmd.args[0] = cmd.args[1]
				cmd.args = cmd.args[:1]
			case !dxZero && dyZero:
				if cmd.op == csOpRmoveto {
					cmd.op = csOpHmoveto
				} else {
					cmd.op = csOpHlineto
				}
				cmd.args = cmd.args[:1]
			}
		}
	}

	// Pass 2: hlineto followed by vlineto and the reverse, possible only
	// after an odd number of alternating operands.
	commands = combineCSCommands(commands, func(prev, cmd *csCommand) bool {
		return ((prev.op == csOpHlineto && cmd.op == csOpVlineto) ||
			(prev.op == csOpVlineto && cmd.op == csOpHlineto)) &&
			len(prev.args)&1 == 1 &&
			len(prev.args)+len(cmd.args) < maxstack
	})
	// Pass 3: identical operators; hlineto and vlineto only after an even
	// number of operands.
	commands = combineCSCommands(commands, func(prev, cmd *csCommand) bool {
		if prev.op != cmd.op || len(prev.args)+len(cmd.args) >= maxstack {
			return false
		}
		switch cmd.op {
		case csOpRlineto, csOpRrcurveto:
			return true
		case csOpHlineto, csOpVlineto:
			return len(prev.args)&1 == 0
		}
		return false
	})
	return commands
}

// encodeCSCommands appends the commands as a CharString.
// HarfBuzz equivalent: encode_commands in hb-cff-specializer.hh:250-271
// (main d7964c5c1)
func encodeCSCommands(b []byte, commands []csCommand) []byte {
	for _, cmd := range commands {
		for _, a := range cmd.args {
			b = appendCSNumber(b, a)
		}
		if cmd.op != csOpInvalid {
			b = appendCFFOp(b, cmd.op)
		}
		if cmd.op == csOpHintmask || cmd.op == csOpCntrmask {
			b = append(b, cmd.mask...)
		}
	}
	return b
}

// serializeCFF2ToCFF1 writes the instanced CFF2 font as a CID-keyed CFF
// table. The objects are laid out as HarfBuzz' serializer packs them:
// header, Name INDEX, Top DICT INDEX, String INDEX ("Adobe",
// "Identity"), an empty Global Subrs INDEX, an identity charset in
// format 2, FDSelect, FDArray, the Private DICTs (equal ones shared),
// CharStrings. charStrings are the flattened CharStrings, commands the
// operators captured while flattening, which are specialized; a glyph
// without commands keeps its flattened CharString.
// HarfBuzz equivalent: serialize_cff2_to_cff1, _serialize_cff1_charstrings
// and _serialize_cff1_charset in hb-subset-cff2.cc:1313-1777,
// cff1_from_cff2_top_dict_op_serializer_t in hb-subset-cff2-to-cff1.hh
func (p *Plan) serializeCFF2ToCFF1(fdmap []int, fdSelect []byte, charStrings [][]byte, commands [][]csCommand, privateDicts [][]byte) []byte {
	c := p.cff2
	numGlyphs := p.numOutputGlyphs
	head := headMaxpInfo{xMin: 0x7FFF, xMax: -0x7FFF, yMin: 0x7FFF, yMax: -0x7FFF}
	width := func(gid int) uint32 { return 0 }
	if m := p.instMetrics; m != nil {
		head = m.head
		width = func(gid int) uint32 {
			return uint32(m.hmtxMap[ot.GlyphID(gid)].advance)
		}
	}

	// 0. defaultWidthX and nominalWidthX.
	widths := make([]uint32, numGlyphs)
	for gid := range widths {
		widths[gid] = width(gid)
	}
	defaultWidth, nominalWidth := optimizeCFFWidths(widths)

	// 1. CharStrings: the width when it differs from defaultWidthX (an
	// encoded delta is clamped to -32768..32767 like in HarfBuzz), the
	// specialized commands, endchar.
	cff1CharStrings := make([][]byte, numGlyphs)
	for gid := range cff1CharStrings {
		var b []byte
		if w := widths[gid]; w != defaultWidth {
			b = appendCFFIntCS(b, int(w)-int(nominalWidth))
		}
		if gid < len(commands) && len(commands[gid]) > 0 {
			b = encodeCSCommands(b, specializeCSCommands(commands[gid], 48))
		} else {
			b = append(b, charStrings[gid]...)
		}
		// HarfBuzz appends endchar unless the last byte is 0x0e or 0x0b,
		// which also skips it after a number or a mask byte ending in
		// one of them, such as the width -375 (252 11) of an empty glyph,
		// and leaves a CharString without endchar (HarfBuzz main
		// d7964c5c1 too). The flattened CharStrings and the commands never
		// hold endchar or return, so endchar is always appended; the
		// bytes only differ where HarfBuzz writes an invalid CharString.
		cff1CharStrings[gid] = append(b, csOpEndchar)
	}
	charStringsINDEX := buildINDEX(cff1CharStrings)

	// 2. Private DICTs with defaultWidthX and nominalWidthX, packed from
	// the last Font DICT on; equal ones are shared.
	var widthOps []byte
	widthOps = appendCFFOp(appendCFFIntCS(widthOps, int(defaultWidth)), cffOpDefaultWidthX)
	widthOps = appendCFFOp(appendCFFIntCS(widthOps, int(nominalWidth)), cffOpNominalWidthX)
	var privObjs [][]byte // in packing order
	objOf := make([]int, len(fdmap))
	shared := make(map[string]int)
	for i := len(fdmap) - 1; i >= 0; i-- {
		dict := append(append([]byte(nil), privateDicts[i]...), widthOps...)
		if j, ok := shared[string(dict)]; ok {
			objOf[i] = j
			continue
		}
		shared[string(dict)] = len(privObjs)
		objOf[i] = len(privObjs)
		privObjs = append(privObjs, dict)
	}

	// 3. FDArray: the Font DICTs with the Private operator as a 2-byte
	// size and a 4-byte offset.
	// HarfBuzz equivalent: cff_font_dict_op_serializer_t in
	// hb-subset-cff-common.hh:297-322
	fdArray := func(privOff []int) []byte {
		dicts := make([][]byte, len(fdmap))
		for i, old := range fdmap {
			j := objOf[i]
			var b []byte
			for _, op := range c.FDArray[old].Ops {
				if op.Op == cffOpPrivate {
					b = appendCFFOp(appendCFFInt4(appendCFFInt2(b, len(privObjs[j])), privOff[j]), op.Op)
					continue
				}
				b = append(b, op.Data...)
			}
			dicts[i] = b
		}
		return buildINDEX(dicts)
	}

	// 4. FDSelect; without one in the font a format 3 FDSelect maps all
	// glyphs to Font DICT 0.
	if fdSelect == nil {
		fdSelect = []byte{3, 0, 1, 0, 0, 0, byte(numGlyphs >> 8), byte(numGlyphs)}
	}

	// 5. Charset: CID = glyph ID, one format 2 range.
	charset := []byte{2}
	if numGlyphs > 1 {
		charset = append(charset, 0, 1, byte((numGlyphs-2)>>8), byte(numGlyphs-2))
	}

	// 6. and 7. Global Subrs (none, the CharStrings are flat) and the
	// strings of ROS.
	globalSubrsINDEX := buildINDEX(nil)
	stringINDEX := buildINDEX([][]byte{[]byte("Adobe"), []byte("Identity")})

	// 9. Name INDEX.
	nameINDEX := buildINDEX([][]byte{[]byte(cff1DefaultFontName)})

	// 10. Top DICT: ROS (the strings get SIDs 391 and 392, the first after
	// the standard strings), FontBBox, charset, FDSelect, FDArray, then
	// the operators of the CFF2 Top DICT without vstore.
	type links struct{ charset, fdSelect, fdArray, charStrings int }
	topDict := func(l links) []byte {
		var b []byte
		b = appendCFFIntCS(b, 391)
		b = appendCFFIntCS(b, 392)
		b = appendCFFIntCS(b, 0)
		b = appendCFFOp(b, cffOpROS)
		b = appendCFFIntCS(b, head.xMin)
		b = appendCFFIntCS(b, head.yMin)
		b = appendCFFIntCS(b, head.xMax)
		b = appendCFFIntCS(b, head.yMax)
		b = appendCFFOp(b, cffOpFontBBox)
		b = appendCFFOp(appendCFFInt4(b, l.charset), cffOpCharset)
		b = appendCFFOp(appendCFFInt4(b, l.fdSelect), cffOpFDSelect)
		b = appendCFFOp(appendCFFInt4(b, l.fdArray), cffOpFDArray)
		for _, op := range c.TopDictOps {
			switch op.Op {
			case cff2OpVstore, cff2OpFDArray, cff2OpFDSelect:
			case cff2OpCharStrings:
				b = appendCFFOp(appendCFFInt4(b, l.charStrings), op.Op)
			default:
				b = append(b, op.Data...)
			}
		}
		return b
	}

	// The sizes do not depend on the offsets.
	privOff := make([]int, len(privObjs))
	topDictINDEX := buildINDEX([][]byte{topDict(links{})})
	fdArrayINDEX := fdArray(privOff)

	var l links
	off := 4 + len(nameINDEX) + len(topDictINDEX) + len(stringINDEX) + len(globalSubrsINDEX)
	l.charset = off
	off += len(charset)
	l.fdSelect = off
	off += len(fdSelect)
	l.fdArray = off
	off += len(fdArrayINDEX)
	for j := len(privObjs) - 1; j >= 0; j-- {
		privOff[j] = off
		off += len(privObjs[j])
	}
	l.charStrings = off

	b := make([]byte, 0, off+len(charStringsINDEX))
	b = append(b, 1, 0, 4, 4) // version 1.0, hdrSize 4, offSize 4 (like HarfBuzz)
	b = append(b, nameINDEX...)
	b = append(b, buildINDEX([][]byte{topDict(l)})...)
	b = append(b, stringINDEX...)
	b = append(b, globalSubrsINDEX...)
	b = append(b, charset...)
	b = append(b, fdSelect...)
	b = append(b, fdArray(privOff)...)
	for j := len(privObjs) - 1; j >= 0; j-- {
		b = append(b, privObjs[j]...)
	}
	b = append(b, charStringsINDEX...)
	return b
}
