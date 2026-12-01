package array

import (
	"bytes"
	"unsafe"
)

// EqualBits implements Data.Eq.eqArrayImpl for elements whose equality is
// equality of their bits, as Ints, Chars and Booleans have: the two arrays
// compared as bytes, which Go does many at a time.
func EqualBits[T ~int | ~int32 | ~bool](xs []T, ys []T) bool {
	if len(xs) != len(ys) {
		return false
	}
	return bytes.Equal(bitsOf(xs), bitsOf(ys))
}

func bitsOf[T ~int | ~int32 | ~bool](xs []T) []byte {
	if len(xs) == 0 {
		return nil
	}
	size := int(unsafe.Sizeof(xs[0]))
	return unsafe.Slice((*byte)(unsafe.Pointer(unsafe.SliceData(xs))), len(xs)*size)
}
