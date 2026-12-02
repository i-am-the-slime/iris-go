package array

import (
	"math"
	"reflect"
	"slices"
	"testing"
)

func TestInsertAt(t *testing.T) {
	original := []int{1, 3}
	inserted, found := InsertAt(1, 2, original)

	if !found || !reflect.DeepEqual(inserted, []int{1, 2, 3}) {
		t.Fatalf("InsertAt returned %#v, %v", inserted, found)
	}
	if !reflect.DeepEqual(original, []int{1, 3}) {
		t.Fatalf("InsertAt mutated its input: %v", original)
	}
}

func TestInsertAtBounds(t *testing.T) {
	for _, index := range []int{-1, 3} {
		if result, found := InsertAt(index, 9, []int{1, 2}); found {
			t.Fatalf("InsertAt(%d) unexpectedly succeeded: %#v", index, result)
		}
	}
}

func TestFindAndFindIndex(t *testing.T) {
	isEven := func(value int) bool { return value%2 == 0 }
	values := []int{1, 4, 6}

	if value, found := Find(isEven, values); !found || value != 4 {
		t.Fatalf("Find returned %d, %v", value, found)
	}
	if index, found := FindIndex(isEven, values); !found || index != 1 {
		t.Fatalf("FindIndex returned %d, %v", index, found)
	}
	if missing, found := Find(isEven, []int{1, 3}); found {
		t.Fatalf("Find unexpectedly succeeded: %d", missing)
	}
}

func TestRangeCountsInclusivelyInEitherDirection(t *testing.T) {
	for _, c := range []struct {
		start, end int
		want       []int
	}{
		{1, 4, []int{1, 2, 3, 4}},
		{3, 1, []int{3, 2, 1}},
		{5, 5, []int{5}},
	} {
		if got := Range(c.start, c.end); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Range(%d, %d) = %v, want %v", c.start, c.end, got, c.want)
		}
	}
}

func TestSliceCountsNegativeIndicesFromTheEnd(t *testing.T) {
	xs := []int{3, 1, 2}
	cases := []struct {
		start, end int
		want       []int
	}{
		{-2, 1, []int{}},
		{0, -2, []int{3}},
		{-2, 7, []int{1, 2}},
		{1, -1, []int{1}},
		{-5, -1, []int{3, 1}},
		{-1, -2, []int{}},
		{1, 100, []int{1, 2}},
	}
	for _, c := range cases {
		if got := Slice(c.start, c.end, xs); !slices.Equal(got, c.want) {
			t.Errorf("Slice(%d, %d, %v) = %v, want %v", c.start, c.end, xs, got, c.want)
		}
	}
}

func TestTailIsSliceFromOneAndAppendsWithoutWritingIntoTheArray(t *testing.T) {
	for _, xs := range [][]int{{7}, {7, 8}, {3, 1, 2}} {
		tail := Tail(xs)
		if !slices.Equal(tail, Slice(1, int(len(xs)), xs)) || cap(tail) != len(tail) {
			t.Errorf("Tail(%v) = %v with capacity %d", xs, tail, cap(tail))
		}
		_ = append(tail, 9)
		if xs[len(xs)-1] == 9 {
			t.Errorf("appending to Tail(%v) wrote into it", xs)
		}
	}
}

func TestSliceSharesElementsInConstantTime(t *testing.T) {
	xs := []int{1, 2, 3, 4, 5}
	middle := Slice(1, 4, xs)
	if &middle[0] != &xs[1] {
		t.Fatal("Slice copied the elements")
	}
	if cap(middle) != len(middle) {
		t.Fatalf("Slice keeps capacity %d past its length %d", cap(middle), len(middle))
	}
}

func TestAppendingToASliceLeavesTheArrayItCameFrom(t *testing.T) {
	xs := []int{1, 2, 3, 4, 5}
	front := Slice(0, 2, xs)
	grown := append(front, 9)
	extended := Snoc(Slice(1, 3, xs), 8)
	if !slices.Equal(xs, []int{1, 2, 3, 4, 5}) {
		t.Fatalf("xs=%v", xs)
	}
	if !slices.Equal(grown, []int{1, 2, 9}) || !slices.Equal(extended, []int{2, 3, 8}) {
		t.Fatalf("grown=%v extended=%v", grown, extended)
	}
}

func TestAppendingInPlaceToAnArrayLeavesItsSlices(t *testing.T) {
	xs := make([]int, 3, 8)
	copy(xs, []int{1, 2, 3})
	front, back := Slice(0, 3, xs), Slice(1, 3, xs)
	xs = append(xs, 4)
	front = append(front, 7)
	if !slices.Equal(xs, []int{1, 2, 3, 4}) || !slices.Equal(front, []int{1, 2, 3, 7}) {
		t.Fatalf("xs=%v front=%v", xs, front)
	}
	if !slices.Equal(back, []int{2, 3}) {
		t.Fatalf("back=%v", back)
	}
}

func TestUnconsSharesTheTailWithoutItsCapacity(t *testing.T) {
	xs := make([]int, 3, 8)
	copy(xs, []int{1, 2, 3})
	tail := Uncons(nil, func(_ int, rest []int) []int { return rest }, xs)
	if &tail[0] != &xs[1] || cap(tail) != len(tail) {
		t.Fatalf("tail=%v cap=%d", tail, cap(tail))
	}
	_ = append(tail, 9)
	if xs[:4][3] != 0 {
		t.Fatalf("an append to the tail wrote into xs: %v", xs[:4])
	}
}

func TestSliceAtTheEdges(t *testing.T) {
	empty := []int{}
	for _, c := range []struct {
		start, end int
		xs, want   []int
	}{
		{0, 0, empty, []int{}},
		{0, 3, empty, []int{}},
		{-1, 1, empty, []int{}},
		{3, 3, []int{1, 2, 3}, []int{}},
		{0, 3, []int{1, 2, 3}, []int{1, 2, 3}},
		{2, 1, []int{1, 2, 3}, []int{}},
		{-2147483648, 2147483647, []int{1, 2, 3}, []int{1, 2, 3}},
	} {
		got := Slice(c.start, c.end, c.xs)
		if got == nil || !slices.Equal(got, c.want) {
			t.Errorf("Slice(%d, %d, %v) = %#v, want %v", c.start, c.end, c.xs, got, c.want)
		}
	}
}

func TestConcatMakesOneArrayOfEveryElement(t *testing.T) {
	got := Concat([][]int{{1, 2}, {}, {3}, {4, 5, 6}})
	if !slices.Equal(got, []int{1, 2, 3, 4, 5, 6}) || cap(got) != len(got) {
		t.Fatalf("Concat = %v with capacity %d", got, cap(got))
	}
	if empty := Concat([][]int{}); empty == nil || len(empty) != 0 {
		t.Fatalf("Concat of nothing = %#v", empty)
	}
}

func TestNubComparableKeepsFirstOccurrencesInOrder(t *testing.T) {
	if got := NubComparable([]int{3, 1, 3, 2, 1, 4, 2}); !slices.Equal(got, []int{3, 1, 2, 4}) {
		t.Fatalf("NubComparable = %v", got)
	}
	if got := NubComparable([]string{"b", "a", "b", ""}); !slices.Equal(got, []string{"b", "a", ""}) {
		t.Fatalf("NubComparable = %v", got)
	}
	if got := NubComparable([]bool{}); got == nil || len(got) != 0 {
		t.Fatalf("NubComparable of nothing = %#v", got)
	}
}

func TestGroupByComparesWithTheFirstOfEachRun(t *testing.T) {
	xs := []int{1, 2, 3, 7, 8, 1, 1}
	within := func(first int, x int) bool { return x >= first && x-first < 3 }
	groups := GroupBy(within, xs)
	want := [][]int{{1, 2, 3}, {7, 8}, {1, 1}}
	if !reflect.DeepEqual(groups, want) {
		t.Fatalf("GroupBy = %v, want %v", groups, want)
	}
	for _, group := range groups {
		if cap(group) != len(group) {
			t.Fatalf("group %v keeps capacity %d", group, cap(group))
		}
	}
	if grown := append(groups[0], 9); xs[3] != 7 || !slices.Equal(grown, []int{1, 2, 3, 9}) {
		t.Fatalf("an append to a group wrote into xs: %v", xs)
	}
	if empty := GroupBy(within, []int{}); empty == nil || len(empty) != 0 {
		t.Fatalf("GroupBy of nothing = %#v", empty)
	}
}

func TestNubComparableOfWidelySpreadIntsKeepsFirstOccurrencesInOrder(t *testing.T) {
	spread := []int{math.MaxInt, 5, math.MinInt, 5, math.MaxInt, -7}
	if got := NubComparable(spread); !slices.Equal(got, []int{math.MaxInt, 5, math.MinInt, -7}) {
		t.Fatalf("NubComparable = %v", got)
	}
	dense := []int{-3, 70, -3, 0, 70, 129, 0}
	if got := NubComparable(dense); !slices.Equal(got, []int{-3, 70, 0, 129}) {
		t.Fatalf("NubComparable = %v", got)
	}
	if got := NubComparable([]int{}); got == nil || len(got) != 0 {
		t.Fatalf("NubComparable = %#v", got)
	}
}

func TestSortIntsCountsNarrowRangesAndComparesWideOnes(t *testing.T) {
	for _, xs := range [][]int{
		{3, 1, 2},
		func() []int {
			xs := make([]int, 2000)
			for k := range xs {
				xs[k] = (k*73+19)%199 - 50
			}
			return xs
		}(),
		func() []int {
			xs := make([]int, 300)
			for k := range xs {
				xs[k] = (k * 7919) % 1000003 * (1 - 2*(k%2))
			}
			return xs
		}(),
		{math.MaxInt, math.MinInt, 0, 5, -5, 1, 2, 3, 4, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29, 30, 31, 32, 33, 34, 35, 36, 37, 38, 39, 40, 41, 42, 43, 44, 45, 46, 47, 48, 49, 50, 51, 52, 53, 54, 55, 56, 57, 58, 59, 60, 61, 62, 63, 64, 65},
	} {
		want := slices.Clone(xs)
		slices.Sort(want)
		SortInts(xs)
		if !slices.Equal(xs, want) {
			t.Fatalf("SortInts = %v, want %v", xs, want)
		}
	}
}

func TestSortedStepsReadsTheSortedElements(t *testing.T) {
	inputs := [][]int{
		{}, {5}, {1, 2}, {2, 1}, {3, 3, 3},
		{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12},
		{12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 1},
		{9, 9, 8, 8, 7, 7, 6, 6, 5, 5, 4, 4, 3},
		{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 0, 12},
		{12, 11, 10, 9, 8, 7, 6, 5, 4, 3, 2, 13},
		{3, 1, 2},
	}
	for _, input := range inputs {
		original := slices.Clone(input)
		sorted, first, step := SortedSteps(input)
		read := make([]int, len(sorted))
		for at := range read {
			read[at] = sorted[first+at*step]
		}
		want := slices.Clone(original)
		slices.Sort(want)
		if !slices.Equal(read, want) || !slices.Equal(input, original) {
			t.Errorf("SortedSteps(%v) reads %v, want %v", original, read, want)
		}
	}
}

func TestSortedStepsSeesOneElementOutOfOrderAnywhere(t *testing.T) {
	for length := 2; length < 140; length++ {
		for out := range length {
			ascending := make([]int, length)
			descending := make([]int, length)
			for at := range length {
				ascending[at] = at * 2
				descending[at] = (length - at) * 2
			}
			ascending[out] = -1 + 3*length*(out%2)
			descending[out] = 3*length - (3*length+1)*(out%2)
			for _, input := range [][]int{ascending, descending} {
				original := slices.Clone(input)
				sorted, first, step := SortedSteps(input)
				read := make([]int, len(sorted))
				for at := range read {
					read[at] = sorted[first+at*step]
				}
				want := slices.Clone(original)
				slices.Sort(want)
				if !slices.Equal(read, want) {
					t.Fatalf("SortedSteps(%v) reads %v, want %v", original, read, want)
				}
			}
		}
	}
}
