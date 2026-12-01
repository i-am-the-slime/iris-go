//go:build !arm64

package array

// SumInts is foldl (+) initial xs over Ints, which wrap.
func SumInts(xs []int, initial int) int {
	sum := initial
	for _, x := range xs {
		sum += x
	}
	return sum
}
