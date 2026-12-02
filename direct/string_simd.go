//go:build goexperiment.simd && arm64

package direct

import (
	"simd/archsimd"
	"unicode/utf8"
	"unsafe"
)

// scalarValueSum adds up points, four at a time in two vectors, and tells
// whether every one is a Unicode scalar value: no surrogate, nothing negative
// and nothing above utf8.MaxRune. Taking the first surrogate from a point
// leaves a surrogate below their number, and anything negative is as large
// as an unsigned lane gets.
func scalarValueSum(points []int) (total int, scalar bool) {
	words := unsafe.Slice((*uint64)(unsafe.Pointer(unsafe.SliceData(points))), len(points))
	firstSurrogate := archsimd.BroadcastUint64x2(0xD800)
	surrogates := archsimd.BroadcastUint64x2(0x800)
	maxRune := archsimd.BroadcastUint64x2(utf8.MaxRune)
	var sums, otherSums, invalid archsimd.Uint64x2
	quarters := len(words) &^ 3
	for at := 0; at < quarters; at += 4 {
		four := words[at : at+4 : at+4]
		two, other := archsimd.LoadUint64x2(four[:2]), archsimd.LoadUint64x2(four[2:])
		sums, otherSums = sums.Add(two), otherSums.Add(other)
		outside := two.Sub(firstSurrogate).Less(surrogates).Or(two.Greater(maxRune)).
			Or(other.Sub(firstSurrogate).Less(surrogates).Or(other.Greater(maxRune)))
		invalid = invalid.Or(outside.ToInt64x2().ToBits())
	}
	sums = sums.Add(otherSums)
	total = int(sums.GetElem(0) + sums.GetElem(1))
	rest, restScalar := scalarScalarValueSum(points[quarters:])
	return total + rest, restScalar && invalid.GetElem(0)|invalid.GetElem(1) == 0
}
