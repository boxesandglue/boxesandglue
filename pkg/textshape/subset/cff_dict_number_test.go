package subset

import (
	"bytes"
	"testing"
)

// TestAppendDictNumber checks the DICT number encoding with the cases of
// HarfBuzz: integers in the int16 range as integers, other int32
// integers as longintdict, everything else in BCD.
// HarfBuzz equivalent: test_roundtrip_parse_encode_num_tp in
// src/test-cff.cc (HarfBuzz main d7964c5c1)
func TestAppendDictNumber(t *testing.T) {
	for _, tc := range []struct {
		in   float64
		want []byte
	}{
		{-9.399999999999999, []byte{30, 0xE9, 0xA4, 0xFF}},            // -9.4
		{9.399999999999999999, []byte{30, 0x9A, 0x4F}},                // 9.4
		{456.8, []byte{30, 0x45, 0x6A, 0x8F}},                         // 456.8
		{98765.37e2, []byte{29, 0x00, 0x96, 0xB4, 0x39}},              // 9876537
		{1234567890.0, []byte{29, 0x49, 0x96, 0x02, 0xD2}},            // 1234567900
		{1234567900.0, []byte{29, 0x49, 0x96, 0x02, 0xDC}},            // 1234567900
		{9.876537e-4, []byte{30, 0x98, 0x76, 0x53, 0x7C, 0x10, 0xFF}}, // 9876537E-10
		{9.876537e4, []byte{30, 0x98, 0x76, 0x5A, 0x37, 0xFF}},        // 98765.37
		{1e8, []byte{29, 0x05, 0xF5, 0xE1, 0x00}},                     // 100000000
		{1e-5, []byte{30, 0x1C, 0x5F}},                                // 1E-5
		{1.2e8, []byte{29, 0x07, 0x27, 0x0E, 0x00}},                   // 120000000
		{1.2345e-5, []byte{30, 0x12, 0x34, 0x5C, 0x9F}},               // 12345E-9
		{9.0987654e8, []byte{29, 0x36, 0x3B, 0x9D, 0x3C}},             // 909876540
		{0.1, []byte{30, 0xA1, 0xFF}},                                 // .1
		{-0.1, []byte{30, 0xEA, 0x1F}},                                // -.1
		{0.01, []byte{30, 0x1C, 0x2F}},                                // 1E-2
		{-0.01, []byte{30, 0xE1, 0xC2, 0xFF}},                         // -1E-2
		{0.0123, []byte{30, 0x12, 0x3C, 0x4F}},                        // 123E-4
		{-0.0123, []byte{30, 0xE1, 0x23, 0xC4, 0xFF}},                 // -123E-4
		{0.0012, []byte{30, 0x12, 0xC4, 0xFF}},                        // 12E-4
		{1.23e-5, []byte{30, 0x12, 0x3C, 0x7F}},                       // 123E-7
		{123456780.0, []byte{29, 0x07, 0x5B, 0xCD, 0x0C}},             // 123456780
		{0.000123, []byte{30, 0x12, 0x3C, 0x6F}},                      // 123E-6
		{-0.000123, []byte{30, 0xE1, 0x23, 0xC6, 0xFF}},               // -123E-6
		{123000.00001, []byte{30, 0x12, 0x3B, 0x3F}},
		{12340000.0, []byte{29, 0x00, 0xBC, 0x4B, 0x20}}, // 12340000
		{1000000.0, []byte{29, 0x00, 0x0F, 0x42, 0x40}},  // 1000000
		{5000.0, []byte{28, 0x13, 0x88}},                 // 5000
		{0.0, []byte{0x8B}},
		{-0.0, []byte{0x8B}},
		{107.0, []byte{0xF6}},  // max positive one-byte
		{-107.0, []byte{0x20}}, // min negative one-byte
		{-2000.0, []byte{28, 0xF8, 0x30}},
		{-32767.0, []byte{28, 0x80, 0x01}},
		{-2147483647.0, []byte{29, 0x80, 0x00, 0x00, 0x01}},
		{108.0, []byte{247, 0x00}},  // min two-byte negative
		{364.0, []byte{248, 0x00}},  // 364 (first Int1)
		{620.0, []byte{249, 0x00}},  // 620 (first Int2)
		{876.0, []byte{250, 0x00}},  // 876 (first Int3)
		{1131.0, []byte{250, 0xFF}}, // 1131 (max)
		{-108.0, []byte{251, 0x00}},
		{-364.0, []byte{252, 0x00}},
		{-620.0, []byte{253, 0x00}},
		{-876.0, []byte{254, 0x00}},
		{-1131.0, []byte{254, 0xFF}},
		{1132.0, []byte{28, 0x04, 0x6C}},                    // 1132 = 0x046C
		{-1132.0, []byte{28, 0xFB, 0x94}},                   // -1132 = 0xFB94
		{32767.0, []byte{28, 0x7F, 0xFF}},                   // INT16_MAX
		{-32768.0, []byte{28, 0x80, 0x00}},                  // INT16_MIN
		{32768.0, []byte{29, 0x00, 0x00, 0x80, 0x00}},       // INT16_MAX + 1
		{100000.0, []byte{29, 0x00, 0x01, 0x86, 0xA0}},      // spec Table 4
		{-100000.0, []byte{29, 0xFF, 0xFE, 0x79, 0x60}},     // spec Table 4
		{2147483647.0, []byte{29, 0x7F, 0xFF, 0xFF, 0xFF}},  // INT32_MAX
		{-2147483648.0, []byte{29, 0x80, 0x00, 0x00, 0x00}}, // INT32_MIN
		{-4.9406565e-324, []byte{30, 0xE4, 0x94, 0x06, 0x56, 0x5C, 0x33, 0x1F}},
		{1.7976931348623157e308, []byte{30, 0x17, 0x97, 0x69, 0x31, 0xB3, 0x01, 0xFF}},  // DBL_MAX
		{-1.7976931348623157e308, []byte{30, 0xE1, 0x79, 0x76, 0x93, 0x1B, 0x30, 0x1F}}, // -DBL_MAX
		{2.2250738585072014e-308, []byte{30, 0x22, 0x25, 0x07, 0x39, 0xC3, 0x15, 0xFF}}, // DBL_MIN
		{4.9406564584124654e-324, []byte{30, 0x49, 0x40, 0x65, 0x65, 0xC3, 0x31, 0xFF}}, // DBL_TRUE_MIN positive
		{1e200, []byte{30, 0x1B, 0x20, 0x0F}},                                           // 1E+200
		{1e-200, []byte{30, 0x1C, 0x20, 0x0F}},                                          // 1E-200
		{1e300, []byte{30, 0x1B, 0x30, 0x0F}},                                           // 1E+300
		{1e-300, []byte{30, 0x1C, 0x30, 0x0F}},                                          // 1E-300
		{1e-320, []byte{30, 0x99, 0x99, 0x88, 0x87, 0xC3, 0x28, 0xFF}},                  // 9.9998887E-321
	} {
		if got := appendDictNumber(nil, tc.in); !bytes.Equal(got, tc.want) {
			t.Errorf("%v: got % x, want % x", tc.in, got, tc.want)
		}
	}
}
