package array

import (
	"slices"
	"testing"
)

func TestSieveIndivisibleRangeKeepsWhatFilteringKeeps(t *testing.T) {
	for lower := -5; lower <= 40; lower++ {
		for upper := lower - 3; upper <= 130; upper++ {
			var want []int
			if upper >= lower {
				want = SieveIndivisible(Range(lower, upper))
			}
			got := SieveIndivisibleRange(lower, upper)
			if !slices.Equal(got, want) {
				t.Fatalf("SieveIndivisibleRange(%d, %d) = %v, want %v", lower, upper, got, want)
			}
		}
	}
}

func TestSieveIndivisibleOfZeroKeepsNothingAfterIt(t *testing.T) {
	got := SieveIndivisible([]int{0, 3, 5, 9, 7})
	if !slices.Equal(got, []int{0}) {
		t.Fatalf("got %v", got)
	}
}

func TestSieveKeepsInOrder(t *testing.T) {
	got := Sieve(func(s, x int) bool { return x > s }, []int{5, 3, 8, 6, 9, 9})
	if !slices.Equal(got, []int{5, 8, 9}) {
		t.Fatalf("got %v", got)
	}
}
