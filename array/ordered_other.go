//go:build !arm64

package array

// anyRise is whether some element is less than the one after it.
func anyRise(xs []int) bool {
	for at := 1; at < len(xs); at++ {
		if xs[at-1] < xs[at] {
			return true
		}
	}
	return false
}

// anyFall is whether some element is greater than the one after it.
func anyFall(xs []int) bool {
	for at := 1; at < len(xs); at++ {
		if xs[at-1] > xs[at] {
			return true
		}
	}
	return false
}
