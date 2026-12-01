package array

import "testing"

func TestEqualBitsComparesElementsAndLengths(t *testing.T) {
	cases := []struct {
		xs, ys []int
		equal  bool
	}{
		{[]int{1, 2, 3}, []int{1, 2, 3}, true},
		{[]int{1, 2, 3}, []int{1, 2, 4}, false},
		{[]int{1, 2}, []int{1, 2, 3}, false},
		{[]int{}, []int{}, true},
		{nil, []int{}, true},
		{[]int{-1}, []int{1<<63 - 1}, false},
	}
	for _, c := range cases {
		if got := EqualBits(c.xs, c.ys); got != c.equal {
			t.Fatalf("EqualBits(%v, %v) = %v", c.xs, c.ys, got)
		}
	}
	if !EqualBits([]bool{true, false}, []bool{true, false}) || EqualBits([]rune("ab"), []rune("ac")) {
		t.Fatal("EqualBits on Booleans or Chars")
	}
}
