package subset

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/dihedron/galley/pkg/text/textshape/ot"
)

// Full instancing of CFF2: every axis is pinned, the CharStrings are
// desubroutinized and their blends resolved at the instance, the Private
// DICTs get the blended values, the ItemVariationStore is dropped.

// CharString operators the flattener handles.
// https://learn.microsoft.com/en-us/typography/opentype/spec/cff2charstr#appendix-a-cff2-charstring-command-codes
const (
	csOpHstem      = 1
	csOpVstem      = 3
	csOpVmoveto    = 4
	csOpRlineto    = 5
	csOpHlineto    = 6
	csOpVlineto    = 7
	csOpRrcurveto  = 8
	csOpCallsubr   = 10
	csOpReturn     = 11
	csOpEndchar    = 14
	csOpVsindex    = 15
	csOpBlend      = 16
	csOpHstemhm    = 18
	csOpHintmask   = 19
	csOpCntrmask   = 20
	csOpRmoveto    = 21
	csOpHmoveto    = 22
	csOpVstemhm    = 23
	csOpRcurveline = 24
	csOpRlinecurve = 25
	csOpVvcurveto  = 26
	csOpHhcurveto  = 27
	csOpShortint   = 28
	csOpCallgsubr  = 29
	csOpVhcurveto  = 30
	csOpHvcurveto  = 31
	csOpFixed      = 255
	csOpHflex      = 12<<8 | 34
	csOpFlex       = 12<<8 | 35
	csOpHflex1     = 12<<8 | 36
	csOpFlex1      = 12<<8 | 37
	csOpInvalid    = 0xFFFF
)

// cffMaxArgs is the size of the argument stack, cffMaxCallDepth the
// depth of nested subroutine calls.
// HarfBuzz equivalent: arg_stack_t in hb-cff-interp-common.hh:443 and
// kMaxCallLimit in hb-cff-interp-cs-common.hh:59
const (
	cffMaxArgs      = 513
	cffMaxCallDepth = 10
	cffMaxOps       = 200000 // HB_CFF_MAX_OPS in hb-limits.hh
)

var errCFF2Flatten = errors.New("CFF2: invalid CharString")

// appendCFFIntCS appends an integer operand of a CharString or a DICT;
// values outside -32768..32767 are clamped.
// HarfBuzz equivalent: str_encoder_t::encode_int in
// hb-subset-cff-common.hh:53-82
func appendCFFIntCS(b []byte, v int) []byte {
	if -1131 <= v && v <= 1131 {
		switch {
		case -107 <= v && v <= 107:
			return append(b, byte(v+139))
		case v > 0:
			v -= 108
			return append(b, byte((v>>8)+247), byte(v&0xFF))
		default:
			v = -v - 108
			return append(b, byte((v>>8)+251), byte(v&0xFF))
		}
	}
	v = max(-32768, min(32767, v))
	return append(b, csOpShortint, byte(v>>8), byte(v))
}

// cffInIntRange reports whether v is an integer in the int16 range.
// HarfBuzz equivalent: number_t::in_int_range in hb-cff-interp-common.hh:247-248
func cffInIntRange(v float64) bool {
	return v >= math.MinInt16 && v <= math.MaxInt16 && float64(int16(v)) == v
}

// appendCSNumber appends a CharString operand: an integer when it is
// one, a 16.16 fixed number otherwise.
// HarfBuzz equivalent: str_encoder_t::encode_num_cs in
// hb-subset-cff-common.hh:85-100, number_t::to_fixed in
// hb-cff-interp-common.hh:241-242
func appendCSNumber(b []byte, v float64) []byte {
	if cffInIntRange(v) {
		return appendCFFIntCS(b, int(v))
	}
	f := int32(math.Max(math.MinInt32, math.Min(math.MaxInt32, v*65536)))
	return binary.BigEndian.AppendUint32(append(b, csOpFixed), uint32(f))
}

// appendDictNumber appends a Top or Private DICT operand: an integer when
// it is one in the int16 range, a longint for other int32 integers, a
// real number in BCD otherwise. The real is formatted with %.8G and
// rewritten like HarfBuzz does, which works on a C string; the buffer
// below mirrors it, NUL bytes included.
// HarfBuzz equivalent: str_encoder_t::encode_num_tp in
// hb-subset-cff-common.hh:116-252
func appendDictNumber(b []byte, v float64) []byte {
	if cffInIntRange(v) {
		return appendCFFIntCS(b, int(v))
	}
	// HarfBuzz: number_t::in_int32_range, OpCode_longintdict (HarfBuzz
	// 2f489784c)
	if v >= math.MinInt32 && v <= math.MaxInt32 && float64(int32(v)) == v {
		return binary.BigEndian.AppendUint32(append(b, 29), uint32(int32(v)))
	}
	b = append(b, 30)

	var buf [16]byte
	copy(buf[:], formatPercentG8(v))
	cstr := func(i int) string { // the C string at buf[i:]
		j := i
		for j < len(buf) && buf[j] != 0 {
			j++
		}
		return string(buf[i:j])
	}
	sprintfAt := func(i int, str string) { // snprintf into buf[i:]
		n := copy(buf[i:len(buf)-1], str)
		buf[i+n] = 0
	}

	s := 0
	if buf[s] == '0' && buf[s+1] == '.' {
		s++
	} else if buf[s] == '-' && buf[s+1] == '0' && buf[s+2] == '.' {
		buf[s+1] = '-'
		s++
	} else if l := len(cstr(s)); l > 3 && cstr(s)[l-3:] == "000" {
		// Count the trailing zeros from the end (HarfBuzz e1db1b215);
		// buf[s] is not '0' here.
		exponent := 0
		s2 := s + l - 1
		for buf[s2] == '0' {
			s2--
			exponent++
		}
		sprintfAt(s2+1, "E"+strconv.Itoa(exponent))
	} else {
		str := cstr(s)
		dot, e := -1, -1
		for i := 0; i < len(str); i++ {
			if str[i] == '.' && dot < 0 {
				dot = s + i
			}
			if str[i] == 'E' && e < 0 {
				e = s + i
			}
		}
		if dot >= 0 && e >= 0 {
			copy(buf[dot:], buf[dot+1:e])
			exponent, _ := strconv.Atoi(cstr(e + 1))
			newExponent := exponent - (e - (dot + 1))
			if newExponent == 1 {
				buf[e-1] = '0'
				buf[e] = 0
			} else {
				sprintfAt(e-1, "E"+strconv.Itoa(newExponent))
			}
		}
	}
	if (buf[s] == '.' && buf[s+1] == '0') || (buf[s] == '-' && buf[s+1] == '.' && buf[s+2] == '0') {
		sign := 0
		if buf[s] == '-' {
			sign = 1
		}
		s2 := s + sign + 1
		for buf[s2] == '0' {
			s2++
		}
		l := len(cstr(s2))
		copy(buf[s+sign:], buf[s2:s2+l])
		sprintfAt(s+sign+l, "E-"+strconv.Itoa(len(cstr(s+sign))-1))
	}

	var nibbles []byte
	str := cstr(s)
	for i := 0; i < len(str); i++ {
		switch c := str[i]; c {
		case 'E':
			if i+1 < len(str) && str[i+1] == '-' {
				i++
				nibbles = append(nibbles, 0x0C) // E-
			} else {
				if i+1 < len(str) && str[i+1] == '+' {
					i++
				}
				nibbles = append(nibbles, 0x0B) // E
			}
			if i+1 < len(str) && str[i+1] == '0' {
				i++
			}
		case '.':
			nibbles = append(nibbles, 0x0A)
		case '-':
			nibbles = append(nibbles, 0x0E)
		default:
			nibbles = append(nibbles, c-'0')
		}
	}
	nibbles = append(nibbles, 0x0F)
	if len(nibbles)%2 != 0 {
		nibbles = append(nibbles, 0x0F)
	}
	for i := 0; i < len(nibbles); i += 2 {
		b = append(b, nibbles[i]<<4|nibbles[i+1])
	}
	return b
}

// formatPercentG8 formats v like C's printf("%.8G"): 8 significant
// digits, trailing zeros removed, exponent form when the exponent is
// below -4 or at least 8, with a sign and at least two exponent digits.
func formatPercentG8(v float64) string {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return map[bool]string{true: "INF", false: "-INF"}[v > 0]
	}
	e := strconv.FormatFloat(v, 'E', 7, 64) // d.dddddddE±dd
	ePos := 0
	for i := len(e) - 1; i >= 0; i-- {
		if e[i] == 'E' {
			ePos = i
			break
		}
	}
	exp, _ := strconv.Atoi(e[ePos+1:])
	if exp < -4 || exp >= 8 {
		mant := trimFractionZeros(e[:ePos])
		sign := "+"
		if exp < 0 {
			sign, exp = "-", -exp
		}
		es := strconv.Itoa(exp)
		if len(es) < 2 {
			es = "0" + es
		}
		return mant + "E" + sign + es
	}
	return trimFractionZeros(strconv.FormatFloat(v, 'f', 7-exp, 64))
}

// trimFractionZeros removes the trailing zeros of a fraction and a
// trailing decimal point.
func trimFractionZeros(s string) string {
	dot := -1
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			dot = i
		}
	}
	if dot < 0 {
		return s
	}
	i := len(s)
	for i > dot+1 && s[i-1] == '0' {
		i--
	}
	if i == dot+1 {
		i = dot
	}
	return s[:i]
}

// parseDictNumber reads the DICT operand at the start of data and returns
// its value and length; false when data does not start with an operand.
// HarfBuzz equivalent: dict_opset_t::process_op and parse_bcd in
// hb-cff-interp-dict-common.hh:63-126, opset_t::process_op in
// hb-cff-interp-common.hh:620-651
func parseDictNumber(data []byte) (float64, int, bool) {
	b0 := data[0]
	switch {
	case b0 == 28:
		if len(data) < 3 {
			return 0, 0, false
		}
		return float64(int16(binary.BigEndian.Uint16(data[1:]))), 3, true
	case b0 == 29:
		if len(data) < 5 {
			return 0, 0, false
		}
		return float64(int32(binary.BigEndian.Uint32(data[1:]))), 5, true
	case b0 == 30:
		var buf []byte
		for i := 1; i < len(data); i++ {
			for _, nibble := range [2]byte{data[i] >> 4, data[i] & 0x0F} {
				switch nibble {
				case 0x0D: // reserved
					return 0, 0, false
				case 0x0F:
					v, err := strconv.ParseFloat(string(buf), 64)
					if err != nil {
						return 0, 0, false
					}
					return v, i + 1, true
				}
				buf = append(buf, "0123456789.EE?-?"[nibble])
				if nibble == 0x0C {
					buf = append(buf, '-')
				}
			}
		}
		return 0, 0, false
	case b0 >= 32 && b0 <= 246:
		return float64(int(b0) - 139), 1, true
	case b0 >= 247 && b0 <= 250:
		if len(data) < 2 {
			return 0, 0, false
		}
		return float64((int(b0)-247)*256 + int(data[1]) + 108), 2, true
	case b0 >= 251 && b0 <= 254:
		if len(data) < 2 {
			return 0, 0, false
		}
		return float64(-(int(b0)-251)*256 - int(data[1]) - 108), 2, true
	}
	return 0, 0, false
}

// isCFFHintDictOp reports whether a Private DICT operator is a hinting
// operator, dropped with FlagNoHinting.
// HarfBuzz equivalent: dict_opset_t::is_hint_op in
// hb-cff-interp-dict-common.hh:128-150
func isCFFHintDictOp(op int) bool {
	switch op {
	case 6, 7, 8, 9, 12<<8 | 12, 12<<8 | 13, 10, 11, 12<<8 | 9, 12<<8 | 10, 12<<8 | 11,
		12<<8 | 14, 12<<8 | 17, 12<<8 | 18:
		// BlueValues OtherBlues FamilyBlues FamilyOtherBlues StemSnapH
		// StemSnapV StdHW StdVW BlueScale BlueShift BlueFuzz ForceBold
		// LanguageGroup ExpansionFactor
		return true
	}
	return false
}

// cff2PrivateOpStrs groups the operators of a Private DICT like
// HarfBuzz' subset accelerator does: a blend belongs to the operator that
// follows it.
// HarfBuzz equivalent: cff2_private_dict_opset_subset_t::process_op in
// hb-ot-cff2-table.hh:319-367 (OpCode_blenddict returns before add_op)
func cff2PrivateOpStrs(ops []ot.DictOp) []ot.DictOp {
	var out []ot.DictOp
	var pending []byte
	for _, op := range ops {
		if op.Op == cff2OpBlend {
			pending = append(pending, op.Data...)
			continue
		}
		if pending != nil {
			op = ot.DictOp{Op: op.Op, Data: append(pending, op.Data...)}
			pending = nil
		}
		out = append(out, op)
	}
	return out
}

// cff2OpBlend and cff2OpVsindex are the Private DICT operators blend and
// vsindex.
const (
	cff2OpBlend   = 23
	cff2OpVsindex = 22
)

// instanceCFF2PrivateDict re-encodes a Private DICT for an instance.
// Subrs is dropped (the CharStrings are desubroutinized), vsindex too,
// the blends are replaced by the rounded values at the instance and
// every operand is re-encoded. With dropHints the hinting operators go.
// For a partial instance (inst set) vsindex is remapped and the blends
// are rewritten against the instanced store: the defaults take the
// folded contribution, error-compensated across the operator, because
// most blended values (BlueValues, StemSnap*, ...) are delta-encoded.
// HarfBuzz equivalent: cff2_private_dict_op_serializer_t::serialize in
// hb-subset-cff2.cc:1159-1188, cff2_private_dict_blend_opset_t at
// :939-1146 and cff2_private_blend_encoder_param_t at :879-937
func instanceCFF2PrivateDict(ops []ot.DictOp, vs *ot.ItemVariationStore, coords []int, dropHints bool, inst *cff2InstancingPlan) ([]byte, error) {
	var out []byte
	// The blend state persists across the operators of the DICT.
	ivs := 0
	seenBlend := false
	var scalars []float32
	regionCount := 0
	// fold state, reset after every written operator
	var foldExact, foldEmitted float64

	blendDeltas := func(blends []float64) float64 {
		var d float64
		if len(scalars) == len(blends) {
			for j, s := range scalars {
				d += float64(s) * blends[j]
			}
		}
		return d
	}
	// HarfBuzz: cff2_private_dict_blend_opset_t::fold
	fold := func(blends []float64) float64 {
		f := blendDeltas(blends)
		emit := math.Round(foldExact+f) - foldEmitted
		foldExact += f
		foldEmitted += emit
		return emit
	}

	for _, opstr := range cff2PrivateOpStrs(ops) {
		if dropHints && isCFFHintDictOp(opstr.Op) {
			continue
		}
		if opstr.Op == cff2OpSubrs {
			continue
		}
		var stack []float64
		seenVsindex := false
		data := opstr.Data
		for pos := 0; pos < len(data); {
			if v, n, ok := parseDictNumber(data[pos:]); ok {
				if len(stack) >= cffMaxArgs {
					return nil, errCFF2Flatten
				}
				stack = append(stack, v)
				pos += n
				continue
			}
			op := int(data[pos])
			pos++
			if op == 12 {
				if pos >= len(data) {
					break
				}
				op = 12<<8 | int(data[pos])
				pos++
			}
			switch op {
			case 10, 11, 12<<8 | 9, 12<<8 | 10, 12<<8 | 11, 12<<8 | 18, 12<<8 | 17,
				6, 7, 8, 9, 12<<8 | 12, 12<<8 | 13:
				// StdHW StdVW BlueScale BlueShift BlueFuzz ExpansionFactor
				// LanguageGroup BlueValues OtherBlues FamilyBlues
				// FamilyOtherBlues StemSnapH StemSnapV: written below
			case cff2OpVsindex:
				// HarfBuzz: cff2_priv_dict_interp_env_t::process_vsindex
				// in hb-ot-cff2-table.hh:255-262
				if !seenVsindex {
					if len(stack) == 0 || stack[len(stack)-1] < 0 {
						return nil, errCFF2Flatten
					}
					ivs = int(stack[len(stack)-1])
				}
				seenVsindex = true
				// Partial instances: written again with the remapped
				// vsindex; 0 is the default.
				if inst != nil {
					if newIVS := inst.remapIVS(ivs); newIVS != 0 {
						out = appendCFFOp(appendCFFIntCS(out, newIVS), cff2OpVsindex)
					}
				}
				stack = stack[:0]
				continue
			case cff2OpBlend:
				// HarfBuzz: cff2_private_dict_blend_opset_t::process_blend
				// and cff2_private_blend_encoder_param_t::process_blend
				if !seenBlend {
					regionCount = 0
					if vs != nil {
						regionCount = vs.RegionIndexCount(ivs)
						scalars = vs.RegionScalars(ivs, coords, regionCount)
					}
					seenBlend = true
				}
				k := regionCount
				if len(stack) == 0 || stack[len(stack)-1] < 0 {
					return nil, errCFF2Flatten
				}
				n := int(stack[len(stack)-1])
				stack = stack[:len(stack)-1]
				total := (k + 1) * n
				if total > len(stack) {
					return nil, errCFF2Flatten
				}
				start := len(stack) - total
				if inst != nil && k > 0 {
					var err error
					if out, err = rewriteCFF2PrivateBlends(out, stack, start, n, k, inst.transform(ivs), fold); err != nil {
						return nil, err
					}
					stack = stack[:0]
					continue
				}
				for i := 0; i < n; i++ {
					blends := stack[start+n+i*k : start+n+i*k+k]
					stack[start+i] = float64(clampToInt(math.Round(stack[start+i] + blendDeltas(blends))))
				}
				stack = stack[:len(stack)-k*n]
				continue
			default:
				// An unknown operator clears the operands and is
				// written alone.
				stack = stack[:0]
			}
			for _, v := range stack {
				out = appendDictNumber(out, v)
			}
			out = appendCFFOp(out, op)
			stack = stack[:0]
			foldExact, foldEmitted = 0, 0
		}
	}
	return out, nil
}

// rewriteCFF2PrivateBlends writes the operands before a blend group and
// the group rewritten against the instanced store; a VarData that died
// (or that no retained CharString uses) becomes static values.
// HarfBuzz equivalent: cff2_private_dict_blend_opset_t::rewrite_blends
// in hb-subset-cff2.cc:964-1036
func rewriteCFF2PrivateBlends(out []byte, stack []float64, start, n, k int, t *cff2VarDataTransform, fold func([]float64) float64) ([]byte, error) {
	if t == nil || len(t.gains) != k {
		return nil, errCFF2Flatten
	}
	for _, v := range stack[:start] {
		out = appendDictNumber(out, v)
	}
	blends := func(j int) []float64 { return stack[start+n+j*k : start+n+j*k+k] }
	kNew := 0
	if t.alive {
		kNew = len(t.matrix)
	}
	if kNew == 0 {
		for j := 0; j < n; j++ {
			out = appendDictNumber(out, stack[start+j]+fold(blends(j)))
		}
		return out, nil
	}
	for done := 0; done < n; {
		avail := 0
		if 512 > start+done {
			avail = 512 - (start + done)
		}
		chunk := min(avail/(kNew+1), n-done)
		if chunk <= 0 {
			return nil, errCFF2Flatten
		}
		for j := done; j < done+chunk; j++ {
			out = appendDictNumber(out, stack[start+j]+fold(blends(j)))
		}
		for j := done; j < done+chunk; j++ {
			for r := 0; r < kNew; r++ {
				out = appendDictNumber(out, float64(clampToInt(math.Round(t.transformDelta(r, blends(j))))))
			}
		}
		out = appendCFFOp(appendCFFIntCS(out, chunk), cff2OpBlend)
		done += chunk
	}
	return out, nil
}

// noteCFF2PrivateDictUse records the VarData the blends of a Private
// DICT use (hint operators not counted with dropHints).
// HarfBuzz equivalent: cff2_private_dict_usage_opset_t in
// hb-subset-cff2.cc:391-412, the Private DICT loop of
// cff2_subset_plan::create at :1269-1287
func noteCFF2PrivateDictUse(ops []ot.DictOp, inst *cff2InstancingPlan, dropHints bool) error {
	ivs := 0
	for _, opstr := range cff2PrivateOpStrs(ops) {
		if dropHints && isCFFHintDictOp(opstr.Op) {
			continue
		}
		var stack []float64
		seenVsindex := false
		data := opstr.Data
		for pos := 0; pos < len(data); {
			if v, n, ok := parseDictNumber(data[pos:]); ok {
				stack = append(stack, v)
				pos += n
				continue
			}
			op := int(data[pos])
			pos++
			if op == 12 {
				if pos >= len(data) {
					break
				}
				op = 12<<8 | int(data[pos])
				pos++
			}
			switch op {
			case cff2OpVsindex:
				if !seenVsindex {
					if len(stack) == 0 || stack[len(stack)-1] < 0 {
						return errCFF2Flatten
					}
					ivs = int(stack[len(stack)-1])
				}
				seenVsindex = true
			case cff2OpBlend:
				inst.noteUse(ivs)
			}
			stack = stack[:0]
		}
	}
	return nil
}

// cff2Flattener inlines the subroutines of a CFF2 CharString and resolves
// its blends at the instance. A CharString with blends (and without
// flex1) keeps the blended values unrounded and rounds the absolute
// coordinates instead, see cff2Rounding.
// HarfBuzz equivalent: cff2_cs_opset_flatten_t in hb-subset-cff2.cc:455-760
// with the full-instance branch of cff2_subset_plan::create at
// :1238-1330 (coords set, blends resolved), cs_opset_t and
// cs_interp_env_t in hb-cff-interp-cs-common.hh, cff2_cs_opset_t and
// cff2_cs_interp_env_t in hb-cff2-interp-cs.hh
type cff2Flattener struct {
	c         *ot.CFF2
	coords    []int
	dropHints bool

	out   []byte
	stack []float64
	// blend parallels stack: the blend a value results from, if any
	// (HarfBuzz: blend_arg_t, blending () = deltas of a non-empty region
	// list). Without coordinates (usage pass, partial instances) the
	// deltas are kept.
	blend []cff2BlendArg

	// usage runs the usage pass: nothing is written, hasBlend and
	// hasFlex1 are collected, and for partial instances the VarData the
	// blends use.
	// HarfBuzz equivalent: cff2_cs_opset_usage_t and cff2_usage_param_t
	// in hb-subset-cff2.cc:336-395
	usage              bool
	hasBlend, hasFlex1 bool
	// rounding is set while flattening a CharString that rounds its
	// absolute coordinates; blends then stay unrounded.
	// HarfBuzz equivalent: flatten_param_t::rounding and
	// cff2_cs_interp_env_t::round_blends
	rounding *cff2Rounding
	// inst is the instancing plan of a partial instance: the blends are
	// kept and rewritten against the instanced store.
	// HarfBuzz equivalent: flatten_param_t::instancer,
	// cff2_usage_param_t::instancing, env.preserve_blends
	inst *cff2InstancingPlan
	// emittedBlend: a blend operator was written (partial instances).
	emittedBlend bool

	hstemCount, vstemCount int
	hintmaskSize           int
	seenHintmask           bool

	ivs, origIVS          int
	seenVsindex, seenBlnd bool
	regionCount           int
	scalars               []float32

	// capture records the flushed operators with their operands in
	// commands, for the specializer of FlagDowngradeCFF2.
	capture  bool
	commands []csCommand
}

// cff2BlendArg is the blend of a value on the operand stack: its
// deltas, the number of values of the blend and its index among them.
// HarfBuzz equivalent: blend_arg_t in hb-cff2-interp-cs.hh:36-64
type cff2BlendArg struct {
	numValues, valueIndex int
	deltas                []float64
}

func (b *cff2BlendArg) blending() bool { return len(b.deltas) > 0 }

// usagePass runs the usage pass of glyph gid and reports whether the
// glyph rounds absolute coordinates: it does when one of its flushed
// operators (hints not counted with dropHints) has a blended operand and
// it has no flex1, whose implicit direction can vary.
// HarfBuzz equivalent: cff2_subset_plan::create in hb-subset-cff2.cc:1238-1268
// (round_charstrings = has_blend && !has_flex1)
func (f *cff2Flattener) usagePass(gid ot.GlyphID) (bool, error) {
	f.usage, f.hasBlend, f.hasFlex1, f.rounding = true, false, false, nil
	_, err := f.interpret(gid)
	f.usage = false
	if err != nil {
		return false, err
	}
	return f.hasBlend && !f.hasFlex1, nil
}

// flattenGlyph returns the CharString of glyph gid with its subroutines
// inlined and its blends resolved (full instances) or rewritten (partial
// instances), rounding absolute coordinates when round is set.
// HarfBuzz equivalent: cff2_subset_plan::create in hb-subset-cff2.cc:1292-1330
func (f *cff2Flattener) flattenGlyph(gid ot.GlyphID, round bool) ([]byte, error) {
	f.rounding = nil
	if round {
		f.rounding = &cff2Rounding{}
	}
	return f.interpret(gid)
}

// flatten runs the usage pass and flattens glyph gid (full instances).
func (f *cff2Flattener) flatten(gid ot.GlyphID) ([]byte, error) {
	round, err := f.usagePass(gid)
	if err != nil {
		return nil, err
	}
	return f.flattenGlyph(gid, round)
}

// setStackLen truncates the operand stack to n values.
func (f *cff2Flattener) setStackLen(n int) {
	f.stack = f.stack[:n]
	f.blend = f.blend[:n]
}

// interpret runs the CharString of glyph gid, for the usage pass or to
// flatten it.
func (f *cff2Flattener) interpret(gid ot.GlyphID) ([]byte, error) {
	c := f.c
	fd := c.FDArray[c.FDIndex(gid)]
	f.out = nil
	f.setStackLen(0)
	f.hstemCount, f.vstemCount, f.hintmaskSize, f.seenHintmask = 0, 0, 0, false
	f.ivs, f.origIVS, f.seenVsindex, f.seenBlnd, f.regionCount, f.scalars = fd.IVS, fd.IVS, false, false, 0, nil
	f.commands = nil
	f.emittedBlend = false

	type frame struct {
		str []byte
		pos int
	}
	cur := frame{str: c.CharStrings[gid]}
	var callStack []frame
	globalBias := calcSubrBias(len(c.GlobalSubrs))
	localBias := calcSubrBias(len(fd.LocalSubrs))

	push := func(v float64) error {
		if len(f.stack) >= cffMaxArgs {
			return errCFF2Flatten
		}
		f.stack = append(f.stack, v)
		f.blend = append(f.blend, cff2BlendArg{})
		return nil
	}
	callSubr := func(subrs [][]byte, bias int) error {
		if len(f.stack) == 0 {
			return errCFF2Flatten
		}
		n := int(f.stack[len(f.stack)-1]) + bias
		f.setStackLen(len(f.stack) - 1)
		if n < 0 || n >= len(subrs) || len(callStack) >= cffMaxCallDepth {
			return errCFF2Flatten
		}
		callStack = append(callStack, cur)
		cur = frame{str: subrs[n]}
		return nil
	}

	for ops := 0; ; ops++ {
		if ops >= cffMaxOps {
			return nil, errCFF2Flatten
		}
		// HarfBuzz: cff2_cs_interp_env_t::fetch_op in
		// hb-cff2-interp-cs.hh:120-130, interp_env_t::fetch_op in
		// hb-cff-interp-common.hh:586-600
		var op int
		if cur.pos < len(cur.str) {
			op = int(cur.str[cur.pos])
			cur.pos++
			if op == 12 {
				if cur.pos < len(cur.str) {
					op = 12<<8 | int(cur.str[cur.pos])
					cur.pos++
				} else {
					op = csOpInvalid
				}
			}
		} else if len(callStack) == 0 {
			op = csOpEndchar
		} else {
			op = csOpReturn
		}

		switch {
		case op == csOpReturn:
			if len(callStack) == 0 {
				return nil, errCFF2Flatten
			}
			cur = callStack[len(callStack)-1]
			callStack = callStack[:len(callStack)-1]
		case op == csOpEndchar:
			// A dummy operator in CFF2: the operands are dropped.
			if f.inst != nil && !f.usage {
				f.emitVsindexPrefix()
			}
			return f.out, nil
		case op == csOpFixed:
			if cur.pos+4 > len(cur.str) {
				return nil, errCFF2Flatten
			}
			v := int32(binary.BigEndian.Uint32(cur.str[cur.pos:]))
			cur.pos += 4
			if err := push(float64(v) / 65536); err != nil {
				return nil, err
			}
		case op == csOpCallsubr:
			if err := callSubr(fd.LocalSubrs, localBias); err != nil {
				return nil, err
			}
		case op == csOpCallgsubr:
			if err := callSubr(c.GlobalSubrs, globalBias); err != nil {
				return nil, err
			}
		case op == csOpHstem || op == csOpHstemhm:
			f.hstemCount += len(f.stack) / 2
			if err := f.flushArgsAndOp(op); err != nil {
				return nil, err
			}
		case op == csOpVstem || op == csOpVstemhm:
			f.vstemCount += len(f.stack) / 2
			if err := f.flushArgsAndOp(op); err != nil {
				return nil, err
			}
		case op == csOpHintmask || op == csOpCntrmask:
			// HarfBuzz: cs_opset_t::process_hintmask and
			// cs_interp_env_t::determine_hintmask_size
			if !f.seenHintmask {
				f.vstemCount += len(f.stack) / 2
				f.hintmaskSize = (f.hstemCount + f.vstemCount + 7) >> 3
				f.seenHintmask = true
			}
			if cur.pos+f.hintmaskSize <= len(cur.str) {
				if err := f.flushArgsAndOp(op); err != nil {
					return nil, err
				}
				mask := cur.str[cur.pos : cur.pos+f.hintmaskSize]
				// HarfBuzz: cff2_cs_opset_flatten_t::flush_hintmask in
				// hb-subset-cff2.cc:678-701 keeps the mask with the
				// captured command.
				if f.capture && !f.dropHints && len(f.commands) > 0 {
					if cmd := &f.commands[len(f.commands)-1]; cmd.op == op {
						cmd.mask = append([]byte(nil), mask...)
					}
				}
				if !f.dropHints && !f.usage {
					f.out = append(f.out, mask...)
				}
				cur.pos += f.hintmaskSize
			}
		case op == csOpRmoveto || op == csOpHmoveto || op == csOpVmoveto,
			op == csOpRlineto || op == csOpHlineto || op == csOpVlineto,
			op == csOpRrcurveto || op == csOpRcurveline || op == csOpRlinecurve,
			op == csOpVvcurveto || op == csOpHhcurveto,
			op == csOpVhcurveto || op == csOpHvcurveto,
			op == csOpHflex || op == csOpFlex || op == csOpHflex1 || op == csOpFlex1:
			if err := f.flushArgsAndOp(op); err != nil {
				return nil, err
			}
		case op == csOpBlend:
			if err := f.processBlend(); err != nil {
				return nil, err
			}
		case op == csOpVsindex:
			// HarfBuzz: cff2_cs_interp_env_t::process_vsindex in
			// hb-cff2-interp-cs.hh:171-183
			if len(f.stack) == 0 || f.stack[len(f.stack)-1] < 0 {
				return nil, errCFF2Flatten
			}
			index := int(f.stack[len(f.stack)-1])
			if f.seenVsindex || f.seenBlnd {
				return nil, errCFF2Flatten
			}
			f.ivs = index
			f.seenVsindex = true
			f.setStackLen(0)
		case op == csOpShortint:
			if cur.pos+2 > len(cur.str) {
				return nil, errCFF2Flatten
			}
			if err := push(float64(int16(binary.BigEndian.Uint16(cur.str[cur.pos:])))); err != nil {
				return nil, err
			}
			cur.pos += 2
		case op >= 247 && op <= 250:
			if cur.pos >= len(cur.str) {
				return nil, errCFF2Flatten
			}
			if err := push(float64((op-247)*256 + int(cur.str[cur.pos]) + 108)); err != nil {
				return nil, err
			}
			cur.pos++
		case op >= 251 && op <= 254:
			if cur.pos >= len(cur.str) {
				return nil, errCFF2Flatten
			}
			if err := push(float64(-(op-251)*256 - int(cur.str[cur.pos]) - 108)); err != nil {
				return nil, err
			}
			cur.pos++
		case op >= 32 && op <= 246:
			if err := push(float64(op - 139)); err != nil {
				return nil, err
			}
		default:
			// An invalid or unknown operator clears the operands.
			f.setStackLen(0)
		}
	}
}

// flushArgsAndOp writes the operands and the operator, and with capture
// records them as a command; with dropHints the hint operators are
// dropped with their operands. A rounding CharString rounds the
// operands first. In the usage pass it only notes blends and flex1, and
// for partial instances the VarData of the blends.
// HarfBuzz equivalent: cff2_cs_opset_flatten_t::flush_args_and_op,
// flush_args, round_args and flush_op in hb-subset-cff2.cc:459-589,
// cff2_cs_opset_usage_t::flush_args_and_op at :354-389
func (f *cff2Flattener) flushArgsAndOp(op int) error {
	isHint := false
	switch op {
	case csOpHstem, csOpHstemhm, csOpVstem, csOpVstemhm, csOpHintmask, csOpCntrmask:
		isHint = true
	}
	if f.usage {
		f.hasFlex1 = f.hasFlex1 || op == csOpFlex1
		if !isHint || !f.dropHints {
			for i := range f.blend {
				if f.blend[i].blending() {
					f.hasBlend = true
					if f.inst != nil {
						f.inst.noteUse(f.ivs)
					}
					break
				}
			}
		}
		f.setStackLen(0)
		return nil
	}
	if isHint && f.dropHints {
		f.setStackLen(0)
		return nil
	}
	if f.rounding != nil {
		k, err := f.roundArgsPrepare()
		if err != nil {
			return err
		}
		if !f.rounding.round(op, f.stack, f.blend, k) {
			return errCFF2Flatten
		}
	}
	if f.capture {
		f.commands = append(f.commands, csCommand{op: op, args: append([]float64(nil), f.stack...)})
	}
	if err := f.flushArgs(); err != nil {
		return err
	}
	f.setStackLen(0)
	f.out = appendCFFOp(f.out, op)
	return nil
}

// roundArgsPrepare maps the blended operands of a partial instance onto
// the instanced regions before rounding: the default takes the folded
// contribution, the deltas become the k new ones (unrounded). It returns
// k, 0 for full instances.
// HarfBuzz equivalent: cff2_cs_opset_flatten_t::round_args in
// hb-subset-cff2.cc:562-589 (without the budget)
func (f *cff2Flattener) roundArgsPrepare() (int, error) {
	if f.inst == nil {
		return 0, nil
	}
	t := f.inst.transform(f.ivs)
	k := 0
	if t != nil && t.alive {
		k = len(t.matrix)
	}
	for i := range f.stack {
		b := &f.blend[i]
		if !b.blending() {
			continue
		}
		if t == nil || len(b.deltas) != len(t.gains) {
			return 0, errCFF2Flatten
		}
		f.stack[i] += f.inst.foldDeltas(f.ivs, b.deltas)
		deltas := b.deltas
		b.deltas = make([]float64, k)
		for r := 0; r < k; r++ {
			b.deltas[r] = t.transformDelta(r, deltas)
		}
	}
	return k, nil
}

// flushArgs writes the operands. Rounded operands that still vary are
// written as blends of consecutive operands with the same number of
// deltas; without rounding the blends of a partial instance are
// rewritten group by group.
// HarfBuzz equivalent: cff2_cs_opset_flatten_t::flush_args and
// encode_rounded_args in hb-subset-cff2.cc:534-623
func (f *cff2Flattener) flushArgs() error {
	count := len(f.stack)
	if f.rounding != nil {
		for i := 0; i < count; {
			if !f.blend[i].blending() {
				f.out = appendCSNumber(f.out, f.stack[i])
				i++
				continue
			}
			k := len(f.blend[i].deltas)
			n := 1
			for i+n < count && len(f.blend[i+n].deltas) == k {
				n++
			}
			// Previously emitted operands remain on the stack during
			// each blend.
			chunk := min(n, (512-i)/(k+1))
			if chunk <= 0 {
				return errCFF2Flatten
			}
			for j := 0; j < chunk; j++ {
				f.out = appendCSNumber(f.out, f.stack[i+j])
			}
			for j := 0; j < chunk; j++ {
				for _, d := range f.blend[i+j].deltas {
					f.out = appendCSNumber(f.out, d)
				}
			}
			f.out = appendCFFIntCS(f.out, chunk)
			f.out = appendCFFOp(f.out, csOpBlend)
			f.emittedBlend = true
			i += chunk
		}
		return nil
	}
	for i := 0; i < count; {
		b := &f.blend[i]
		if b.blending() {
			if b.numValues <= 0 || count < b.numValues {
				return errCFF2Flatten
			}
			if f.inst == nil {
				// Only the desubroutinizing subsetter without
				// instancing keeps blends here (flatten_blends), and
				// textshape has none.
				return errCFF2Flatten
			}
			if err := f.rewriteBlends(i); err != nil {
				return err
			}
			i += b.numValues
			continue
		}
		f.out = appendCSNumber(f.out, f.stack[i])
		i++
	}
	return nil
}

// rewriteBlends writes the blend group starting at operand i against the
// instanced store: each default takes the rounded folded contribution,
// the deltas are mapped onto the new regions and rounded. A group whose
// VarData died becomes static values. The output is chunked to stay
// within the operand stack limit.
// HarfBuzz equivalent: cff2_cs_opset_flatten_t::rewrite_blends in
// hb-subset-cff2.cc:653-737 (without the budget)
func (f *cff2Flattener) rewriteBlends(i int) error {
	t := f.inst.transform(f.ivs)
	if t == nil {
		return errCFF2Flatten
	}
	n := f.blend[i].numValues
	for j := 0; j < n; j++ {
		if i+j >= len(f.stack) {
			return errCFF2Flatten
		}
		b := &f.blend[i+j]
		if !(b.blending() && b.numValues == n && b.valueIndex == j &&
			len(b.deltas) == f.regionCount && len(b.deltas) == len(t.gains)) {
			return errCFF2Flatten
		}
	}
	value := func(j int) float64 {
		return f.stack[j] + math.Round(f.inst.foldDeltas(f.ivs, f.blend[j].deltas))
	}
	kNew := 0
	if t.alive {
		kNew = len(t.matrix)
	}
	if kNew == 0 {
		// Every region of this VarData died; the blends become static.
		for j := 0; j < n; j++ {
			f.out = appendCSNumber(f.out, value(i+j))
		}
		return nil
	}
	for done := 0; done < n; {
		avail := 0
		if 512 > i+done {
			avail = 512 - (i + done)
		}
		chunk := min(avail/(kNew+1), n-done)
		if chunk <= 0 {
			return errCFF2Flatten
		}
		for j := done; j < done+chunk; j++ {
			f.out = appendCSNumber(f.out, value(i+j))
		}
		for j := done; j < done+chunk; j++ {
			for r := 0; r < kNew; r++ {
				f.out = appendCSNumber(f.out, float64(clampToInt(math.Round(t.transformDelta(r, f.blend[i+j].deltas)))))
			}
		}
		f.out = appendCFFIntCS(f.out, chunk)
		f.out = appendCFFOp(f.out, csOpBlend)
		done += chunk
	}
	f.emittedBlend = true
	return nil
}

// clampToInt is hb_clamp_to<int>.
func clampToInt(v float64) int {
	if v >= math.MaxInt32 {
		return math.MaxInt32
	}
	if v <= math.MinInt32 {
		return math.MinInt32
	}
	return int(v)
}

// emitVsindexPrefix prepends a vsindex operator when the CharString's
// remapped VarData differs from that of its Font DICT's Private DICT.
// HarfBuzz equivalent: cff2_cs_opset_flatten_t::emit_vsindex_prefix in
// hb-subset-cff2.cc:739-764
func (f *cff2Flattener) emitVsindexPrefix() {
	if !f.emittedBlend {
		return
	}
	newIVS := f.inst.remapIVS(f.ivs)
	if newIVS == f.inst.remapIVS(f.origIVS) {
		return
	}
	prefix := appendCFFOp(appendCFFIntCS(nil, newIVS), csOpVsindex)
	f.out = append(prefix, f.out...)
}

// processBlend replaces the n default values and their n*k deltas by the
// n values at the instance, rounded unless the CharString rounds its
// absolute coordinates. Without coordinates (the usage pass and partial
// instances) the values keep their deltas; a blend result used as an
// operand of a later blend accumulates the deltas.
// HarfBuzz equivalent: cff2_cs_opset_t::process_blend and
// process_arg_blend (blend_arg_t) in hb-cff2-interp-cs.hh:272-345,
// cff2_cs_interp_env_t::process_blend and blend_deltas
func (f *cff2Flattener) processBlend() error {
	resolve := !f.usage && f.inst == nil
	if !f.seenBlnd {
		vs := f.c.VarStore
		f.regionCount = 0
		if vs != nil {
			f.regionCount = vs.RegionIndexCount(f.ivs)
			if resolve && len(f.coords) > 0 {
				f.scalars = vs.RegionScalars(f.ivs, f.coords, f.regionCount)
			}
		}
		f.seenBlnd = true
	}
	k := f.regionCount
	if len(f.stack) == 0 || f.stack[len(f.stack)-1] < 0 {
		return errCFF2Flatten
	}
	n := int(f.stack[len(f.stack)-1])
	f.setStackLen(len(f.stack) - 1)
	total := (k + 1) * n
	if total > len(f.stack) {
		return errCFF2Flatten
	}
	start := len(f.stack) - total
	for i := 0; i < n; i++ {
		lo := start + n + i*k
		blends := f.stack[lo : lo+k]
		if resolve {
			var d float64
			if f.c.VarStore != nil && len(f.coords) > 0 && len(f.scalars) == len(blends) {
				for j, s := range f.scalars {
					d += float64(s) * blends[j]
				}
			}
			v := f.stack[start+i] + d
			if f.rounding == nil {
				v = math.Round(v)
			}
			f.stack[start+i] = v
			f.blend[start+i] = cff2BlendArg{}
			continue
		}
		// Without coordinates the flat delta vector cannot represent a
		// product of region scalars (partial instances).
		if f.inst != nil {
			for j := lo; j < lo+k; j++ {
				if f.blend[j].blending() {
					return errCFF2Flatten
				}
			}
		}
		b := &f.blend[start+i]
		inner := b.deltas
		*b = cff2BlendArg{numValues: n, valueIndex: i, deltas: append([]float64(nil), blends...)}
		if len(inner) > 0 {
			if len(inner) != len(b.deltas) {
				return errCFF2Flatten
			}
			for j := range inner {
				b.deltas[j] += inner[j]
			}
		}
	}
	f.setStackLen(len(f.stack) - k*n)
	return nil
}

// instanceCFF2 creates the CFF2 table of an instanced font: a full
// instance (with FlagDowngradeCFF2 a CID-keyed CFF table instead) or a
// partial one, whose blends are rewritten against the instanced
// ItemVariationStore (inst set).
// HarfBuzz equivalent: cff2_subset_plan::create and
// OT::cff2::accelerator_subset_t::serialize in hb-subset-cff2.cc:1199-1351
// and :1911-2048 (instancing requested: desubroutinize, usage pass,
// flatten), OT::cff2::accelerator_subset_t::subset at :2050-2095
func (p *Plan) instanceCFF2(oldGID func(int) ot.GlyphID, fdmap []int, fdSelect []byte, inst *cff2InstancingPlan) ([]byte, error) {
	c := p.cff2
	dropHints := p.input.Flags&FlagNoHinting != 0
	downgrade := inst == nil && p.downgradeCFF2()
	coords := p.normalizedCoords
	if inst != nil {
		coords = nil
	}
	f := &cff2Flattener{c: c, coords: coords, dropHints: dropHints, capture: downgrade, inst: inst}

	// Usage pass: which glyphs round absolute coordinates, and for
	// partial instances the VarData their blends and the Private DICTs
	// of their Font DICTs use.
	round := make([]bool, p.numOutputGlyphs)
	usedFDs := make(map[int]bool)
	for newGID := 0; newGID < p.numOutputGlyphs; newGID++ {
		old := oldGID(newGID)
		if !p.glyphSet[old] || int(old) >= len(c.CharStrings) {
			continue
		}
		fd := c.FDIndex(old)
		if fd >= len(c.FDArray) {
			return nil, fmt.Errorf("CFF2: glyph %d has Font DICT %d of %d", old, fd, len(c.FDArray))
		}
		usedFDs[fd] = true
		r, err := f.usagePass(old)
		if err != nil {
			return nil, fmt.Errorf("glyph %d: %w", old, err)
		}
		round[newGID] = r
	}
	if inst != nil {
		for fd := range usedFDs {
			if err := noteCFF2PrivateDictUse(c.FDArray[fd].PrivateOps, inst, dropHints); err != nil {
				return nil, fmt.Errorf("Private DICT %d: %w", fd, err)
			}
		}
		inst.finalize()
	}

	charStrings := make([][]byte, p.numOutputGlyphs)
	var commands [][]csCommand
	if downgrade {
		commands = make([][]csCommand, p.numOutputGlyphs)
	}
	for newGID := 0; newGID < p.numOutputGlyphs; newGID++ {
		old := oldGID(newGID)
		if !p.glyphSet[old] || int(old) >= len(c.CharStrings) {
			charStrings[newGID] = []byte{}
			continue
		}
		cs, err := f.flattenGlyph(old, round[newGID])
		if err != nil {
			return nil, fmt.Errorf("glyph %d: %w", old, err)
		}
		charStrings[newGID] = cs
		if downgrade {
			commands[newGID] = f.commands
		}
		// Without FlagNotdefOutline the .notdef outline is dropped,
		// together with the commands captured for the downgrade.
		// HarfBuzz equivalent: cff2_cs_opset_flatten_t::drop_glyph_outline
		// in hb-subset-cff2.cc:451-457, called from cff2_subset_plan::create
		// at :1328-1329 (HarfBuzz 8f643f1bd)
		if newGID == 0 && p.input.Flags&FlagNotdefOutline == 0 {
			charStrings[0] = []byte{}
			if downgrade {
				commands[0] = nil
			}
		}
	}

	privateDicts := make([][]byte, len(fdmap))
	for i, old := range fdmap {
		d, err := instanceCFF2PrivateDict(c.FDArray[old].PrivateOps, c.VarStore, p.normalizedCoords, dropHints, inst)
		if err != nil {
			return nil, fmt.Errorf("Private DICT %d: %w", old, err)
		}
		privateDicts[i] = d
	}
	if downgrade {
		return p.serializeCFF2ToCFF1(fdmap, fdSelect, charStrings, commands, privateDicts), nil
	}
	// The instanced store; without surviving variations the vstore
	// operator goes with it.
	var varStore []byte
	if inst != nil && inst.hasVariations() {
		var err error
		if varStore, err = inst.serializeVarStore(p.axisTags); err != nil {
			return nil, err
		}
	}
	return serializeCFF2(c, fdmap, fdSelect, charStrings, nil, make([][][]byte, len(fdmap)), privateDicts, varStore), nil
}
