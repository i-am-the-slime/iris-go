//go:build !(goexperiment.simd && arm64)

package prim

import "strings"

// Without SIMD the code-unit walks skip no prefix, and a view widens its text
// a character at a time.

func wholeCharacterPrefix(s string, limit int) (offset int, units int) {
	return 0, 0
}

func wholeCodePointPrefix(s string, limit int) (offset int, points int) {
	return 0, 0
}

func wideCodeUnits(text string, length int) (units []uint16, starts []int32) {
	return scalarWideCodeUnits(text, length)
}

// indexByteAfterASCII is strings.IndexByte, which learns nothing of the text
// before the byte it finds.
func indexByteAfterASCII(s string, c byte) (index int, ascii int) {
	return strings.IndexByte(s, c), 0
}

func caseMappedASCIIPrefixSum(s string, first byte, last byte, shift int) (sum int, length int) {
	return 0, 0
}
