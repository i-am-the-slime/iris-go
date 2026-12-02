//go:build arm64

package array

import "unsafe"

//go:noescape
func anyRiseAsm(ptr *int, rounds int) bool

//go:noescape
func anyFallAsm(ptr *int, rounds int) bool

// anyRise is whether some element is less than the one after it: sixty-four pairs at a time in
// NEON registers.
func anyRise(xs []int) bool {
	rounds := max(len(xs)-2, 0) >> 6
	if rounds > 0 && anyRiseAsm(unsafe.SliceData(xs), rounds) {
		return true
	}
	for at := rounds << 6; at+1 < len(xs); at++ {
		if xs[at] < xs[at+1] {
			return true
		}
	}
	return false
}

// anyFall is whether some element is greater than the one after it: sixty-four pairs at a time
// in NEON registers.
func anyFall(xs []int) bool {
	rounds := max(len(xs)-2, 0) >> 6
	if rounds > 0 && anyFallAsm(unsafe.SliceData(xs), rounds) {
		return true
	}
	for at := rounds << 6; at+1 < len(xs); at++ {
		if xs[at] > xs[at+1] {
			return true
		}
	}
	return false
}
