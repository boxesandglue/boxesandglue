package subset

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"sort"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// sidRemap handles SID remapping like HarfBuzz's remap_sid_t.
// Standard SIDs (0-390) are unchanged, custom SIDs are remapped to new consecutive values.
type sidRemap struct {
	mapping map[int]int // old custom SID index -> new custom SID index
	strings []string    // original strings in new order
	next    int         // next available custom SID index
	orig    []string    // custom strings of the original font, for addSID
}

const numStdStrings = 391

func newSIDRemap() *sidRemap {
	return &sidRemap{
		mapping: make(map[int]int),
		next:    0,
	}
}

// add adds a SID to the remap and returns the new SID.
// Standard SIDs (< 391) are returned unchanged.
func (r *sidRemap) add(sid int, origStrings []string) int {
	if sid < numStdStrings || sid == 0 {
		return sid
	}

	// Convert to string index (0-based index into custom strings)
	strIdx := sid - numStdStrings

	// Check if already mapped
	if newIdx, ok := r.mapping[strIdx]; ok {
		return newIdx + numStdStrings
	}

	// Add new mapping
	newIdx := r.next
	r.mapping[strIdx] = newIdx
	r.next++

	// Store the string
	if strIdx >= 0 && strIdx < len(origStrings) {
		r.strings = append(r.strings, origStrings[strIdx])
	} else {
		r.strings = append(r.strings, "")
	}

	return newIdx + numStdStrings
}

// addSID is add with the custom strings the map was created with.
func (r *sidRemap) addSID(sid int) int { return r.add(sid, r.orig) }

// get returns the remapped SID for an original SID.
func (r *sidRemap) get(sid int) int {
	if sid < numStdStrings || sid == 0 {
		return sid
	}

	strIdx := sid - numStdStrings
	if newIdx, ok := r.mapping[strIdx]; ok {
		return newIdx + numStdStrings
	}
	return sid // shouldn't happen if add was called first
}

// subrRemap handles subroutine remapping like HarfBuzz's subr_remap_t.
// Maps old subroutine numbers to new consecutive numbers.
type subrRemap struct {
	mapping map[int]int // old subr number -> new subr number
	count   int         // number of remapped subrs
	bias    int         // bias for new subr set
}

func newSubrRemap() *subrRemap {
	return &subrRemap{
		mapping: make(map[int]int),
	}
}

// create builds the remap from a closure set (like HarfBuzz).
func (r *subrRemap) create(closure map[int]bool) {
	if len(closure) == 0 {
		r.bias = 107
		return
	}

	// Sort the used subroutine numbers
	nums := make([]int, 0, len(closure))
	for n := range closure {
		nums = append(nums, n)
	}
	sort.Ints(nums)

	// Create consecutive mapping
	for newNum, oldNum := range nums {
		r.mapping[oldNum] = newNum
	}
	r.count = len(nums)

	// Calculate bias for new subr count
	if r.count < 1240 {
		r.bias = 107
	} else if r.count < 33900 {
		r.bias = 1131
	} else {
		r.bias = 32768
	}
}

// biasedNum returns the biased number for encoding in CharString.
func (r *subrRemap) biasedNum(oldNum int) int {
	if newNum, ok := r.mapping[oldNum]; ok {
		return newNum - r.bias
	}
	return 0
}

// has checks if a subroutine number is in the remap.
func (r *subrRemap) has(oldNum int) bool {
	_, ok := r.mapping[oldNum]
	return ok
}

// collectSubrClosure collects all subroutines used by the given CharStrings.
// This is like HarfBuzz's subr_subsetter_t::collect_subrs.
func collectSubrClosure(charStrings [][]byte, globalSubrs, localSubrs [][]byte) (globalClosure, localClosure map[int]bool) {
	globalClosure = make(map[int]bool)
	localClosure = make(map[int]bool)

	globalBias := calcSubrBias(len(globalSubrs))
	localBias := calcSubrBias(len(localSubrs))

	// Process each CharString
	for _, cs := range charStrings {
		hintCount := 0
		stack := make([]int, 0, 48)
		collectSubrsFromCharString(cs, globalSubrs, localSubrs, globalBias, localBias, globalClosure, localClosure, &hintCount, &stack, 0, nil, subrRef{}, nil)
	}

	return globalClosure, localClosure
}

// subrHintCounts records, per subroutine, the hint count of the calling
// charstring at the first hintmask or cntrmask inside the subroutine.
// The mask length depends on the stems the caller declared, so a
// subroutine cannot be re-encoded on its own. Like HarfBuzz, which
// parses a subroutine once in the context of its first caller, the
// first count wins.
// HarfBuzz equivalent: subr_subset_param_t and parsed_cs_str_t in
// hb-subset-cff-common.hh (hintmask_size of the calling env)
type subrHintCounts struct {
	global map[int]int
	local  map[int]int
}

// subrRef names the subroutine the closure walker is in.
type subrRef struct {
	local, global bool
	num           int
}

// maxSubrCallDepth bounds the closure walker against malformed fonts with
// circular subroutine calls (the CFF Type 2 spec forbids them, but we don't
// want to loop forever on bad input). 10 nested calls is the spec's
// well-formed limit; we allow a little slack.
const maxSubrCallDepth = 64

// collectSubrsFromCharString recursively collects subroutine calls from a CharString.
// hintCount tracks the cumulative number of stem hints (shared across subroutine calls)
// so that hintmask/cntrmask mask bytes can be properly skipped.
// stack is shared between caller and callee (CFF subroutines share the operand stack).
//
// IMPORTANT: subroutines must be re-walked on every call, not cached by a
// "visited" set. A subroutine called twice from the same charstring may see
// different caller-stack states, and its drawing ops consume args off the
// shared stack. Skipping the second walk leaves stale args on the stack,
// which then get miscounted as implicit vstem hints by the next hintmask —
// inflating the mask-byte skip and derailing the byte stream (observed:
// LibertinusSans-Regular.otf, glyph "m" missing subr 580 from its closure).
// Use the depth parameter to bound against malformed circular subroutines.
func collectSubrsFromCharString(data []byte, globalSubrs, localSubrs [][]byte,
	globalBias, localBias int, globalClosure, localClosure map[int]bool,
	hintCount *int, stack *[]int, depth int, hints *subrHintCounts, cur subrRef, vars *csVarState) {

	if depth > maxSubrCallDepth {
		return
	}

	pos := 0

	for pos < len(data) {
		b := data[pos]

		// Number encoding
		if b >= 32 && b <= 246 {
			*stack = append(*stack, int(b)-139)
			pos++
		} else if b >= 247 && b <= 250 {
			if pos+1 >= len(data) {
				break
			}
			*stack = append(*stack, (int(b)-247)*256+int(data[pos+1])+108)
			pos += 2
		} else if b >= 251 && b <= 254 {
			if pos+1 >= len(data) {
				break
			}
			*stack = append(*stack, -(int(b)-251)*256-int(data[pos+1])-108)
			pos += 2
		} else if b == 28 {
			if pos+2 >= len(data) {
				break
			}
			*stack = append(*stack, int(int16(binary.BigEndian.Uint16(data[pos+1:]))))
			pos += 3
		} else if b == 255 {
			// Fixed-point number (CFF2 / Type 2)
			if pos+4 >= len(data) {
				break
			}
			*stack = append(*stack, 0) // push placeholder for stack tracking
			pos += 5
		} else {
			// Operator
			op := int(b)
			pos++

			if b == 12 && pos < len(data) {
				op = 12<<8 | int(data[pos])
				pos++
			}

			switch op {
			case 1, 18: // hstem, hstemhm
				*hintCount += len(*stack) / 2
				*stack = (*stack)[:0]
			case 3, 23: // vstem, vstemhm
				*hintCount += len(*stack) / 2
				*stack = (*stack)[:0]
			case 19, 20: // hintmask, cntrmask
				// Any remaining pairs on the stack are implicit vstem hints
				*hintCount += len(*stack) / 2
				*stack = (*stack)[:0]
				if hints != nil && (cur.local || cur.global) {
					m := hints.global
					if cur.local {
						m = hints.local
					}
					if _, ok := m[cur.num]; !ok {
						m[cur.num] = *hintCount
					}
				}
				// Skip mask bytes (ceil(hintCount / 8))
				maskBytes := (*hintCount + 7) / 8
				pos += maskBytes
			case 10: // callsubr (local)
				if len(*stack) > 0 {
					biasedNum := (*stack)[len(*stack)-1]
					*stack = (*stack)[:len(*stack)-1]
					subrNum := biasedNum + localBias

					if subrNum >= 0 && subrNum < len(localSubrs) {
						localClosure[subrNum] = true
						collectSubrsFromCharString(localSubrs[subrNum], globalSubrs, localSubrs,
							globalBias, localBias, globalClosure, localClosure, hintCount, stack, depth+1,
							hints, subrRef{local: true, num: subrNum}, vars)
					}
				}
			case 29: // callgsubr (global)
				if len(*stack) > 0 {
					biasedNum := (*stack)[len(*stack)-1]
					*stack = (*stack)[:len(*stack)-1]
					subrNum := biasedNum + globalBias

					if subrNum >= 0 && subrNum < len(globalSubrs) {
						globalClosure[subrNum] = true
						collectSubrsFromCharString(globalSubrs[subrNum], globalSubrs, localSubrs,
							globalBias, localBias, globalClosure, localClosure, hintCount, stack, depth+1,
							hints, subrRef{global: true, num: subrNum}, vars)
					}
				}
			case 11: // return
				return
			case 14: // endchar
				return
			case 15, 16: // CFF2 vsindex, blend
				if vars != nil {
					vars.processOp(op, stack)
				} else {
					*stack = (*stack)[:0]
				}
			default:
				// Clear stack for drawing/other operators
				*stack = (*stack)[:0]
			}
		}
	}
}

// computeTotalHintCount computes the total number of stem hints in a charstring,
// recursively following subroutine calls with a shared stack (as CFF requires).
// vars is the variation state of a CFF2 CharString, nil for CFF1.
func computeTotalHintCount(data []byte, globalSubrs, localSubrs [][]byte, globalBias, localBias int, vars *csVarState) int {
	stack := make([]int, 0, 48)
	hintCount := 0
	computeHintsRecursive(data, globalSubrs, localSubrs, globalBias, localBias, &stack, &hintCount, vars)
	return hintCount
}

func computeHintsRecursive(data []byte, globalSubrs, localSubrs [][]byte,
	globalBias, localBias int, stack *[]int, hintCount *int, vars *csVarState) {
	pos := 0
	for pos < len(data) {
		b := data[pos]
		if b >= 32 && b <= 246 {
			*stack = append(*stack, int(b)-139)
			pos++
		} else if b >= 247 && b <= 250 {
			if pos+1 >= len(data) {
				break
			}
			*stack = append(*stack, (int(b)-247)*256+int(data[pos+1])+108)
			pos += 2
		} else if b >= 251 && b <= 254 {
			if pos+1 >= len(data) {
				break
			}
			*stack = append(*stack, -(int(b)-251)*256-int(data[pos+1])-108)
			pos += 2
		} else if b == 28 {
			if pos+2 >= len(data) {
				break
			}
			*stack = append(*stack, int(int16(binary.BigEndian.Uint16(data[pos+1:]))))
			pos += 3
		} else if b == 255 {
			if pos+4 >= len(data) {
				break
			}
			*stack = append(*stack, 0)
			pos += 5
		} else {
			op := int(b)
			pos++
			if b == 12 && pos < len(data) {
				op = 12<<8 | int(data[pos])
				pos++
			}
			switch op {
			case 1, 18: // hstem, hstemhm
				*hintCount += len(*stack) / 2
				*stack = (*stack)[:0]
			case 3, 23: // vstem, vstemhm
				*hintCount += len(*stack) / 2
				*stack = (*stack)[:0]
			case 19, 20: // hintmask, cntrmask
				*hintCount += len(*stack) / 2
				*stack = (*stack)[:0]
				pos += (*hintCount + 7) / 8
			case 10: // callsubr
				if len(*stack) > 0 {
					subrNum := (*stack)[len(*stack)-1] + localBias
					*stack = (*stack)[:len(*stack)-1]
					if subrNum >= 0 && subrNum < len(localSubrs) {
						computeHintsRecursive(localSubrs[subrNum], globalSubrs, localSubrs, globalBias, localBias, stack, hintCount, vars)
					}
				}
			case 29: // callgsubr
				if len(*stack) > 0 {
					subrNum := (*stack)[len(*stack)-1] + globalBias
					*stack = (*stack)[:len(*stack)-1]
					if subrNum >= 0 && subrNum < len(globalSubrs) {
						computeHintsRecursive(globalSubrs[subrNum], globalSubrs, localSubrs, globalBias, localBias, stack, hintCount, vars)
					}
				}
			case 11: // return
				return
			case 14: // endchar
				return
			case 15, 16: // CFF2 vsindex, blend
				if vars != nil {
					vars.processOp(op, stack)
				} else {
					*stack = (*stack)[:0]
				}
			default:
				*stack = (*stack)[:0]
			}
		}
	}
}

// remapCharStringSubrs rewrites a CharString with new subroutine numbers.
// hintCount is the pre-computed total number of stem hints for this charstring
// (including hints defined in subroutines), used for hintmask/cntrmask mask byte calculation.
func remapCharStringSubrs(data []byte, globalRemap, localRemap *subrRemap, oldGlobalBias, oldLocalBias int, hintCount int) []byte {
	var result bytes.Buffer
	pos := 0
	stack := make([]int, 0, 48)
	stackPositions := make([]int, 0, 48) // byte positions where each stack value started
	maskBytes := (hintCount + 7) / 8

	for pos < len(data) {
		startPos := pos
		b := data[pos]

		// Number encoding
		if b >= 32 && b <= 246 {
			stack = append(stack, int(b)-139)
			stackPositions = append(stackPositions, result.Len())
			result.WriteByte(b)
			pos++
		} else if b >= 247 && b <= 250 {
			if pos+1 >= len(data) {
				break
			}
			stack = append(stack, (int(b)-247)*256+int(data[pos+1])+108)
			stackPositions = append(stackPositions, result.Len())
			result.Write(data[pos : pos+2])
			pos += 2
		} else if b >= 251 && b <= 254 {
			if pos+1 >= len(data) {
				break
			}
			stack = append(stack, -(int(b)-251)*256-int(data[pos+1])-108)
			stackPositions = append(stackPositions, result.Len())
			result.Write(data[pos : pos+2])
			pos += 2
		} else if b == 28 {
			if pos+2 >= len(data) {
				break
			}
			stack = append(stack, int(int16(binary.BigEndian.Uint16(data[pos+1:]))))
			stackPositions = append(stackPositions, result.Len())
			result.Write(data[pos : pos+3])
			pos += 3
		} else if b == 255 {
			if pos+4 >= len(data) {
				break
			}
			result.Write(data[pos : pos+5])
			pos += 5
		} else {
			// Operator
			op := int(b)
			pos++

			if b == 12 && pos < len(data) {
				op = 12<<8 | int(data[pos])
				pos++
			}

			switch op {
			case 1, 18: // hstem, hstemhm
				result.Write(data[startPos:pos])
				stack = stack[:0]
				stackPositions = stackPositions[:0]
			case 3, 23: // vstem, vstemhm
				result.Write(data[startPos:pos])
				stack = stack[:0]
				stackPositions = stackPositions[:0]
			case 19, 20: // hintmask, cntrmask
				stack = stack[:0]
				stackPositions = stackPositions[:0]
				// Copy the operator byte(s)
				result.Write(data[startPos:pos])
				// Copy mask bytes using pre-computed total hint count
				if pos+maskBytes <= len(data) {
					result.Write(data[pos : pos+maskBytes])
				}
				pos += maskBytes

			case 10: // callsubr (local)
				if len(stack) > 0 && localRemap != nil {
					biasedNum := stack[len(stack)-1]
					oldSubrNum := biasedNum + oldLocalBias

					if localRemap.has(oldSubrNum) {
						// Rewrite the number with new bias
						newBiasedNum := localRemap.biasedNum(oldSubrNum)
						// Truncate result to before the last number
						result.Truncate(stackPositions[len(stackPositions)-1])
						// Write new number
						result.Write(encodeCharStringInt(newBiasedNum))
					}
					stack = stack[:len(stack)-1]
					stackPositions = stackPositions[:len(stackPositions)-1]
				}
				result.Write(data[startPos:pos])

			case 29: // callgsubr (global)
				if len(stack) > 0 && globalRemap != nil {
					biasedNum := stack[len(stack)-1]
					oldSubrNum := biasedNum + oldGlobalBias

					if globalRemap.has(oldSubrNum) {
						// Rewrite the number with new bias
						newBiasedNum := globalRemap.biasedNum(oldSubrNum)
						// Truncate result to before the last number
						result.Truncate(stackPositions[len(stackPositions)-1])
						// Write new number
						result.Write(encodeCharStringInt(newBiasedNum))
					}
					stack = stack[:len(stack)-1]
					stackPositions = stackPositions[:len(stackPositions)-1]
				}
				result.Write(data[startPos:pos])

			default:
				// Copy operator as-is
				result.Write(data[startPos:pos])
				stack = stack[:0]
				stackPositions = stackPositions[:0]
			}
		}
	}

	return result.Bytes()
}

// encodeCharStringInt encodes an integer for CharString format.
func encodeCharStringInt(v int) []byte {
	if v >= -107 && v <= 107 {
		return []byte{byte(v + 139)}
	}
	if v >= 108 && v <= 1131 {
		v -= 108
		return []byte{byte(v/256 + 247), byte(v % 256)}
	}
	if v >= -1131 && v <= -108 {
		v = -v - 108
		return []byte{byte(v/256 + 251), byte(v % 256)}
	}
	// Use 3-byte encoding for larger numbers
	return []byte{28, byte(v >> 8), byte(v)}
}

// subsetCFF creates a subsetted CFF table.
// This implementation follows HarfBuzz's approach:
// - SIDs are remapped so only used strings are included
// - Only used subroutines are kept (like HarfBuzz's subr_subsetter_t)
// - CharStrings are rewritten with new subroutine numbers
func (p *Plan) subsetCFF() ([]byte, error) {
	cff := p.cff
	if cff == nil {
		return nil, nil
	}

	// HarfBuzz equivalent: cff1_subset_plan::create in hb-subset-cff1.cc
	pl := &cff1Plan{sidmap: newSIDRemap()}
	pl.sidmap.orig = cff.Strings

	// oldGID returns the source glyph of new glyph gid. A padding slot of
	// FlagRetainGIDs stands for the old glyph with its number.
	oldGID := func(gid int) ot.GlyphID {
		if old, ok := p.reverseMap[ot.GlyphID(gid)]; ok {
			return old
		}
		return ot.GlyphID(gid)
	}

	// 1. Font DICTs: a CID-keyed font keeps the ones its glyphs use
	// (HarfBuzz: hb_plan_subset_cff_fdselect), a name-keyed font has one
	// made from its top-level Private DICT.
	var fdmap []int // new FD index -> old FD index
	if cff.IsCID {
		var err error
		if pl.fdSelect, fdmap, err = planCFF1FDSelect(cff, p.numOutputGlyphs, oldGID); err != nil {
			return nil, err
		}
		for _, old := range fdmap {
			fd := &cff.FDArray[old]
			pl.fds = append(pl.fds, cff1FD{fontDict: fd, private: fd.PrivateDict.Ops})
		}
	} else {
		fdmap = []int{0}
		pl.fds = []cff1FD{{private: cff.PrivateDict.Ops}}
	}

	// 2. SIDs of the name strings in the DICTs come before the glyph
	// names (HarfBuzz: collect_sids_in_dicts)
	pl.collectSIDs(&cff.TopDict)

	// 3. The charset is subset unless the font uses a predefined one and
	// no glyph is renumbered (HarfBuzz: subset_charset). A CID-keyed font
	// keeps the CIDs, or gets CID = new GID with FlagCFFIdentityCharset;
	// a name-keyed one gets remapped SIDs.
	identityCharset := cff.IsCID && p.input.Flags&FlagCFFIdentityCharset != 0
	subsetCharset := cff.TopDict.Charset > 2 || identityCharset
	for newGID, old := range p.reverseMap {
		if newGID != old {
			subsetCharset = true
			break
		}
	}
	if subsetCharset {
		// HarfBuzz: plan_subset_charset
		sids := make([]int, 0, p.numOutputGlyphs)
		for newGID := 1; newGID < p.numOutputGlyphs; newGID++ {
			var sid int
			switch {
			case identityCharset:
				sid = newGID
			case cff.IsCID:
				sid = cffGlyphSID(cff, oldGID(newGID))
			default:
				sid = pl.sidmap.addSID(cffGlyphSID(cff, oldGID(newGID)))
			}
			sids = append(sids, sid)
		}
		pl.charset = buildCFF1Charset(sids)
	}

	// The local subrs of a Font DICT and their bias.
	localSubrs := func(fd int) [][]byte {
		if cff.IsCID {
			return cff.FDArray[fd].LocalSubrs
		}
		return cff.LocalSubrs
	}
	globalBias := calcSubrBias(len(cff.GlobalSubrs))

	// 4. Collect CharStrings for kept glyphs and the subroutine closures,
	// the local ones per Font DICT. Like HarfBuzz, only glyphs in
	// glyphSet get their original CharString, all other slots (padding
	// for FlagRetainGIDs) get just endchar.
	// HarfBuzz equivalent: subr_subsetter_t::subset in hb-subset-cff-common.hh
	usedCharStrings := make([][]byte, p.numOutputGlyphs)
	glyphFD := make([]int, p.numOutputGlyphs) // old FD of each kept glyph
	globalClosure := make(map[int]bool)
	localClosures := make([]map[int]bool, max(len(cff.FDArray), 1))
	globalHints := make(map[int]int)
	localHints := make([]map[int]int, len(localClosures))
	for i := range localClosures {
		localClosures[i] = make(map[int]bool)
		localHints[i] = make(map[int]int)
	}
	for newGID := 0; newGID < p.numOutputGlyphs; newGID++ {
		old := oldGID(newGID)
		if !p.glyphSet[old] || int(old) >= len(cff.CharStrings) {
			usedCharStrings[newGID] = []byte{14} // endchar
			glyphFD[newGID] = -1
			continue
		}
		fd := cff.FDIndex(old)
		if cff.IsCID && fd >= len(cff.FDArray) {
			return nil, fmt.Errorf("CFF: glyph %d has Font DICT %d of %d", old, fd, len(cff.FDArray))
		}
		cs := cff.CharStrings[old]
		usedCharStrings[newGID] = cs
		glyphFD[newGID] = fd
		subrs := localSubrs(fd)
		hintCount := 0
		stack := make([]int, 0, 48)
		collectSubrsFromCharString(cs, cff.GlobalSubrs, subrs, globalBias, calcSubrBias(len(subrs)),
			globalClosure, localClosures[fd], &hintCount, &stack, 0,
			&subrHintCounts{global: globalHints, local: localHints[fd]}, subrRef{}, nil)
	}

	// 5. Create subroutine remaps (like HarfBuzz's subr_remaps_t)
	globalRemap := newSubrRemap()
	globalRemap.create(globalClosure)
	localRemaps := make([]*subrRemap, len(localClosures))
	for fd := range localClosures {
		localRemaps[fd] = newSubrRemap()
		localRemaps[fd].create(localClosures[fd])
	}

	// 6. Remap CharStrings with new subroutine numbers. The total hint
	// count (including subroutines) is needed to skip hintmask bytes.
	// HarfBuzz equivalent: subr_subsetter_t::encode_charstrings
	for i, fd := range glyphFD {
		if fd < 0 {
			continue
		}
		subrs := localSubrs(fd)
		localBias := calcSubrBias(len(subrs))
		hc := computeTotalHintCount(usedCharStrings[i], cff.GlobalSubrs, subrs, globalBias, localBias, nil)
		usedCharStrings[i] = remapCharStringSubrs(usedCharStrings[i], globalRemap, localRemaps[fd], globalBias, localBias, hc)
	}
	// Without FlagNotdefOutline the .notdef CharString keeps only its
	// width. Its subroutines stay in the closure above, as in HarfBuzz.
	// HarfBuzz equivalent: subr_subsetter_t::encode_charstrings in
	// hb-subset-cff-common.hh:1057-1073 (HarfBuzz 8f643f1bd)
	if p.input.Flags&FlagNotdefOutline == 0 && len(glyphFD) > 0 && glyphFD[0] >= 0 {
		var b []byte
		if w, ok := cff.CharStringWidth(oldGID(0)); ok {
			b = appendCSNumber(b, w)
		}
		usedCharStrings[0] = append(b, 14) // endchar
	}
	pl.charStrings = usedCharStrings

	// 7. Build new subroutine arrays (only used ones, in order). Like
	// HarfBuzz' encode_globalsubrs, a local call inside a global subr is
	// remapped with the local subrs of Font DICT 0.
	pl.globalSubrs = extractUsedSubrs(cff.GlobalSubrs, globalClosure, globalHints, globalRemap, localRemaps[0],
		cff.GlobalSubrs, localSubrs(0), globalBias, calcSubrBias(len(localSubrs(0))), nil)
	for i, old := range fdmap {
		subrs := localSubrs(old)
		pl.fds[i].localSubrs = extractUsedSubrs(subrs, localClosures[old], localHints[old], globalRemap, localRemaps[old],
			cff.GlobalSubrs, subrs, globalBias, calcSubrBias(len(subrs)), nil)
	}

	// 8. Serialize
	return serializeCFF1(cff, pl), nil
}

// extractUsedSubrs extracts and remaps subroutines that are in the closure.
// newVars returns a fresh CFF2 variation state for a subroutine without a
// recorded hint count, nil for CFF1. A subroutine that cannot be
// re-encoded (an old number beyond the INDEX) becomes return, or empty
// for CFF2, which has no return operator.
func extractUsedSubrs(subrs [][]byte, closure map[int]bool, hints map[int]int, globalRemap, localRemap *subrRemap,
	globalSubrs, localSubrs [][]byte, oldGlobalBias, oldLocalBias int, newVars func() *csVarState) [][]byte {
	if len(closure) == 0 {
		return nil
	}

	// Sort by old number to get new consecutive order
	nums := make([]int, 0, len(closure))
	for n := range closure {
		nums = append(nums, n)
	}
	sort.Ints(nums)

	// Extract and remap subroutines
	result := make([][]byte, len(nums))
	for newNum, oldNum := range nums {
		if oldNum >= 0 && oldNum < len(subrs) {
			// The hint count of the first caller at the subroutine's
			// hintmask; a subroutine without one does not need it.
			hc, ok := hints[oldNum]
			if !ok {
				var vars *csVarState
				if newVars != nil {
					vars = newVars()
				}
				hc = computeTotalHintCount(subrs[oldNum], globalSubrs, localSubrs, oldGlobalBias, oldLocalBias, vars)
			}
			result[newNum] = remapCharStringSubrs(subrs[oldNum], globalRemap, localRemap, oldGlobalBias, oldLocalBias, hc)
		} else if newVars == nil {
			result[newNum] = []byte{11} // return
		} else {
			result[newNum] = []byte{}
		}
	}
	return result
}

// buildSubrMap creates a mapping from old subroutine numbers to new (consecutive) numbers.
func buildSubrMap(used map[int]bool) map[int]int {
	if len(used) == 0 {
		return nil
	}

	// Sort used subroutine numbers
	nums := make([]int, 0, len(used))
	for n := range used {
		nums = append(nums, n)
	}
	sort.Ints(nums)

	// Create consecutive mapping
	m := make(map[int]int, len(nums))
	for i, n := range nums {
		m[n] = i
	}
	return m
}

// subsetSubrs extracts and remaps used subroutines.
// subrMap is the mapping for THIS type of subroutine.
// globalMap/localMap are for remapping calls WITHIN the subroutines.
func subsetSubrs(subrs [][]byte, subrMap map[int]int,
	globalMap, localMap map[int]int,
	oldGlobalBias, oldLocalBias, newGlobalBias, newLocalBias int) [][]byte {
	if len(subrMap) == 0 {
		return nil
	}

	// Sort by new index
	type entry struct {
		oldNum int
		newNum int
	}
	entries := make([]entry, 0, len(subrMap))
	for old, new := range subrMap {
		entries = append(entries, entry{old, new})
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].newNum < entries[j].newNum
	})

	result := make([][]byte, len(entries))
	for _, e := range entries {
		if e.oldNum >= 0 && e.oldNum < len(subrs) {
			// Remap subroutine calls within the subroutine
			// RemapCharString expects (globalMap, localMap) order
			remapped := ot.RemapCharString(subrs[e.oldNum], globalMap, localMap,
				oldGlobalBias, oldLocalBias, newGlobalBias, newLocalBias)
			result[e.newNum] = remapped
		} else {
			result[e.newNum] = []byte{11} // return
		}
	}
	return result
}

// charsetRange represents a range in Format 1/2 charset.
type charsetRange struct {
	first int // first SID in range
	nLeft int // number of remaining SIDs (count - 1)
}

// buildCharsetFormat0 builds a Format 0 charset (array of SIDs).
func buildCharsetFormat0(sids []int) []byte {
	buf := make([]byte, 1+len(sids)*2)
	buf[0] = 0 // Format 0
	for i, sid := range sids {
		binary.BigEndian.PutUint16(buf[1+i*2:], uint16(sid))
	}
	return buf
}

// buildCharsetFormat1 builds a Format 1 charset (ranges with 1-byte nLeft).
func buildCharsetFormat1(ranges []charsetRange) []byte {
	buf := make([]byte, 1+len(ranges)*3)
	buf[0] = 1 // Format 1
	for i, r := range ranges {
		binary.BigEndian.PutUint16(buf[1+i*3:], uint16(r.first))
		buf[1+i*3+2] = byte(r.nLeft)
	}
	return buf
}

// buildCharsetFormat2 builds a Format 2 charset (ranges with 2-byte nLeft).
func buildCharsetFormat2(ranges []charsetRange) []byte {
	buf := make([]byte, 1+len(ranges)*4)
	buf[0] = 2 // Format 2
	for i, r := range ranges {
		binary.BigEndian.PutUint16(buf[1+i*4:], uint16(r.first))
		binary.BigEndian.PutUint16(buf[1+i*4+2:], uint16(r.nLeft))
	}
	return buf
}

// buildINDEX creates a CFF INDEX structure.
func buildINDEX(data [][]byte) []byte { return buildINDEXCount(data, 2) }

// buildINDEXCount creates an INDEX whose count has countSize bytes: 2 for
// CFF, 4 for CFF2. An empty INDEX is just the count.
// HarfBuzz equivalent: CFFIndex<COUNT>::serialize in hb-open-type.hh:1255
func buildINDEXCount(data [][]byte, countSize int) []byte {
	count := len(data)

	if count == 0 {
		return make([]byte, countSize)
	}

	// Calculate total data size
	totalSize := 0
	for _, d := range data {
		totalSize += len(d)
	}

	// Determine offset size
	offSize := 1
	if totalSize+1 > 255 {
		offSize = 2
	}
	if totalSize+1 > 65535 {
		offSize = 3
	}
	if totalSize+1 > 16777215 {
		offSize = 4
	}

	// Build INDEX
	// count + offSize(1) + offsets((count+1)*offSize) + data
	indexSize := countSize + 1 + (count+1)*offSize + totalSize
	buf := make([]byte, indexSize)

	// Count
	if countSize == 4 {
		binary.BigEndian.PutUint32(buf[0:], uint32(count))
	} else {
		binary.BigEndian.PutUint16(buf[0:], uint16(count))
	}
	// OffSize
	buf[countSize] = byte(offSize)

	// Offsets (1-based)
	offset := 1
	for i := 0; i <= count; i++ {
		writeOffset(buf[countSize+1+i*offSize:], offset, offSize)
		if i < count {
			offset += len(data[i])
		}
	}

	// Data
	dataStart := countSize + 1 + (count+1)*offSize
	pos := dataStart
	for _, d := range data {
		copy(buf[pos:], d)
		pos += len(d)
	}

	return buf
}

func writeOffset(buf []byte, offset, size int) {
	switch size {
	case 1:
		buf[0] = byte(offset)
	case 2:
		binary.BigEndian.PutUint16(buf, uint16(offset))
	case 3:
		buf[0] = byte(offset >> 16)
		buf[1] = byte(offset >> 8)
		buf[2] = byte(offset)
	case 4:
		binary.BigEndian.PutUint32(buf, uint32(offset))
	}
}

// calcSubrBias calculates subroutine bias based on count.
func calcSubrBias(count int) int {
	if count < 1240 {
		return 107
	}
	if count < 33900 {
		return 1131
	}
	return 32768
}
