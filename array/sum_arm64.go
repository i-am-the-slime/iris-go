//go:build arm64

package array

import "unsafe"

//go:noescape
func sumIntsAsm(ptr *int, n int) int

// SumInts is foldl (+) initial xs over Ints, which wrap: sixteen at a time
// in NEON registers.
func SumInts(xs []int, initial int) int {
	if len(xs) == 0 {
		return initial
	}
	return initial + sumIntsAsm(unsafe.SliceData(xs), len(xs))
}
