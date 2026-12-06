package pdfdisassembler

import "math"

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
	switch {
	case v >= math.MinInt32 && v <= math.MaxInt32:
		return int32(v), true
	case v > math.MaxInt32 && v <= math.MaxUint32:
		return int32(v - 1<<32), true // the same 32 bits, read as signed
	}
	return 0, false
}
