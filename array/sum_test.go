package array

import (
	"math"
	"testing"
)

func TestSumIntsAddsEveryElementWrapping(t *testing.T) {
	xs := make([]int, 70)
	for at := range xs {
		xs[at] = at*at - 1000
	}
	xs[33] = math.MaxInt
	for length := range len(xs) + 1 {
		want := 7
		for _, x := range xs[:length] {
			want += x
		}
		if got := SumInts(xs[:length], 7); got != want {
			t.Errorf("SumInts of %d elements = %d, want %d", length, got, want)
		}
	}
}
