package pdfdisassembler

import (
	"encoding/binary"
	"math"
)

// toInt converts a number read from a file to an int. A value that does not
// fit (on a 32-bit platform) saturates, so that the range checks of the
// caller refuse it; it never wraps to a small or negative one.
func toInt(v int64) int {
	switch {
	case v > math.MaxInt:
		return math.MaxInt
	case v < math.MinInt:
		return math.MinInt
	}
	return int(v)
}

// permissions returns the /P entry of an encryption dictionary: a 32-bit
// field that writers give as a signed or as an unsigned number. A value of
// more than 32 bits is refused.
func permissions(v int64) (int32, bool) {
	if v < math.MinInt32 || v > math.MaxUint32 {
		return 0, false
	}
	// the low 32 bits of the number, read as signed
	var b [8]byte
	binary.BigEndian.PutUint64(b[:], uint64(v))
	return int32(binary.BigEndian.Uint32(b[4:])), true
}
