// Package array provides typed, generic Go implementations of the PureScript
// Data.Array foreign primitives. A monomorphic call such as `reverse xs` over an
// `Array Int` lowers to `array.Reverse[int](xs)` — a direct typed call on a
// `[]int`, with no boxing through `any` and no reflective dispatch.
package array

import (
	"cmp"
	"slices"
)

// Reverse implements Data.Array.reverse.
func Reverse[T any](xs []T) []T {
	n := len(xs)
	out := make([]T, n)
	for i, x := range xs {
		out[n-1-i] = x
	}
	return out
}

// Replicate constructs an array containing n copies of value.
func Replicate[T any](n int, value T) []T {
	if n <= 0 {
		return []T{}
	}
	out := make([]T, n)
	out[0] = value
	for filled := 1; filled < len(out); filled *= 2 {
		copy(out[filled:], out[:filled])
	}
	return out
}

// Range implements Data.Array.rangeImpl: every Int from start to end
// inclusive, counting down when start exceeds end.
func Range(start int, end int) []int {
	step, count := RangeSteps(start, end)
	out := make([]int, count)
	value := start
	for index := range out {
		out[index] = value
		value += step
	}
	return out
}

// Snoc returns a new array with value appended, preserving PureScript array
// immutability even when xs has spare capacity.
func Snoc[T any](xs []T, value T) []T {
	out := make([]T, len(xs)+1)
	copy(out, xs)
	out[len(xs)] = value
	return out
}

// Map implements Data.Functor.arrayMap — `map` at the Array instance.
func Map[A, B any](f func(A) B, xs []A) []B {
	out := make([]B, len(xs))
	for i, x := range xs {
		out[i] = f(x)
	}
	return out
}

// Filter implements Data.Array.filterImpl.
func Filter[T any](p func(T) bool, xs []T) []T {
	// Grown on demand: reserving len(xs) up front costs a full copy's worth of
	// memory for every filter that keeps little.
	var out []T
	for _, x := range xs {
		if p(x) {
			out = append(out, x)
		}
	}
	if out == nil {
		return []T{}
	}
	return out
}

// Any reports whether at least one element satisfies the predicate.
func Any[T any](p func(T) bool, xs []T) bool {
	for _, x := range xs {
		if p(x) {
			return true
		}
	}
	return false
}

// ZipWith implements Data.Array.zipWithImpl.
func ZipWith[A, B, C any](f func(A, B) C, xs []A, ys []B) []C {
	n := len(xs)
	if len(ys) < n {
		n = len(ys)
	}
	out := make([]C, n)
	for i := 0; i < n; i++ {
		out[i] = f(xs[i], ys[i])
	}
	return out
}

// Uncons implements Data.Array.uncons for a caller-provided result type.
func Uncons[A, B any](none B, some func(A, []A) B, xs []A) B {
	if len(xs) == 0 {
		return none
	}
	return some(xs[0], xs[1:len(xs):len(xs)])
}

// MapWithIndex implements Data.FunctorWithIndex.mapWithIndexArray.
func MapWithIndex[A, B any](f func(int, A) B, xs []A) []B {
	out := make([]B, len(xs))
	for i, x := range xs {
		out[i] = f(i, x)
	}
	return out
}

// Bind implements Control.Bind.arrayBind — `bind` at the Array instance.
func Bind[A, B any](xs []A, f func(A) []B) []B {
	out := []B{}
	for _, x := range xs {
		out = append(out, f(x)...)
	}
	return out
}

// Concat implements Data.Array.concat (flatten one level).
func Concat[T any](xss [][]T) []T {
	total := 0
	for _, xs := range xss {
		total += len(xs)
	}
	out := make([]T, 0, total)
	for _, xs := range xss {
		out = append(out, xs...)
	}
	return out
}

// NubComparable implements Data.Array.nub at an element type whose Ord
// instance agrees with Go's ==: the first occurrence of each element, in the
// order of xs, as purescript-arrays' sort-based nub keeps them, found with a
// set in linear time instead.
func NubComparable[T comparable](xs []T) []T {
	if ints, isInts := any(xs).([]int); isInts {
		if dense, isDense := nubDenseInts(ints); isDense {
			return any(dense).([]T)
		}
	}
	seen := make(map[T]struct{}, min(len(xs), nubSetHint))
	out := []T{}
	for _, x := range xs {
		if _, found := seen[x]; !found {
			seen[x] = struct{}{}
			out = append(out, x)
		}
	}
	return out
}

// GroupBy implements Data.Array.groupBy: the runs of consecutive elements
// that are equal by the predicate to the run's first element. Each run is a
// view of xs, capped at its length like Slice's.
func GroupBy[T any](equal func(T, T) bool, xs []T) [][]T {
	groups := [][]T{}
	for start := 0; start < len(xs); {
		end := start + 1
		for end < len(xs) && equal(xs[start], xs[end]) {
			end++
		}
		groups = append(groups, xs[start:end:end])
		start = end
	}
	return groups
}

// Append implements Data.Semigroup.concatArray — the `<>` on arrays, which
// `cons` (`[x] <> xs`) also lowers to.
func Append[T any](xs []T, ys []T) []T {
	out := make([]T, 0, len(xs)+len(ys))
	out = append(out, xs...)
	out = append(out, ys...)
	return out
}

// Eq implements Data.Eq.eqArrayImpl from an already-resolved element equality.
func Eq[T any](eq func(T, T) bool, xs []T, ys []T) bool {
	if len(xs) != len(ys) {
		return false
	}
	for i, x := range xs {
		if !eq(x, ys[i]) {
			return false
		}
	}
	return true
}

// Elem implements Data.Array.elem for comparable element types whose Eq
// dictionary resolves to native equality.
func Elem[T comparable](x T, xs []T) bool {
	for _, y := range xs {
		if x == y {
			return true
		}
	}
	return false
}

// SortOrdered implements Data.Array.sort/sortBy for native ordered element
// types. It copies before sorting, matching PureScript array immutability.
func SortOrdered[T cmp.Ordered](xs []T) []T {
	out := make([]T, len(xs))
	copy(out, xs)
	slices.Sort(out)
	return out
}

// SortBy implements Data.Array.sortBy from an already-resolved comparator.
func SortBy[T, O any](xs []T, comp func(T, T) O, isLess func(O) bool) []T {
	out := make([]T, len(xs))
	copy(out, xs)
	slices.SortFunc(out, func(a T, b T) int {
		if isLess(comp(a, b)) {
			return -1
		}
		if isLess(comp(b, a)) {
			return 1
		}
		return 0
	})
	return out
}

// InsertAt implements Data.Array._insertAt: a copy of xs with value at index,
// found when index is within [0, len(xs)].
func InsertAt[A any](index int, value A, xs []A) ([]A, bool) {
	at := int(index)
	if at < 0 || at > len(xs) {
		return nil, false
	}
	result := make([]A, len(xs)+1)
	copy(result, xs[:at])
	result[at] = value
	copy(result[at+1:], xs[at:])
	return result, true
}

// The Data.Array.ST primitives. An `STArray h a` is a *[]A — push must mutate
// through the pointer so every alias observes the append. Each STFn impl
// performs its ST action when called, as generated code performs an effect.

// Thaw implements Data.Array.ST.thawImpl — a mutable copy of the array.
func Thaw[A any](xs []A) *[]A {
	out := make([]A, len(xs))
	copy(out, xs)
	return &out
}

// UnsafeFreeze implements Data.Array.ST.unsafeFreezeImpl — the mutable array
// reused directly as the immutable result, its spare capacity cut off.
func UnsafeFreeze[A any](arr *[]A) []A {
	return (*arr)[:len(*arr):len(*arr)]
}

// Push implements Data.Array.ST.pushImpl — append, yielding the new length.
func Push[A any](x A, arr *[]A) int {
	*arr = append(*arr, x)
	return int(len(*arr))
}

// Slice implements Data.Array.sliceImpl start end xs, which is
// Array.prototype.slice: a negative index counts from the end. The elements
// [start, end) are shared with xs rather than copied, so take, drop, init and
// the like take constant time. The view's capacity ends where it does, so an
// append to it copies instead of writing into xs.
func Slice[T any](start int, end int, xs []T) []T {
	from, to := sliceIndex(start, len(xs)), sliceIndex(end, len(xs))
	if from >= to {
		return []T{}
	}
	return xs[from:to:to]
}

// Tail is Slice(1, len(xs), xs) for an xs that is not empty, the tail uncons
// gives: shared, capped at its length, without Slice's clamps.
func Tail[T any](xs []T) []T {
	return xs[1:len(xs):len(xs)]
}

// sliceIndex resolves an Array.prototype.slice index against a length.
func sliceIndex(index int, length int) int {
	if index < 0 {
		return max(length+int(index), 0)
	}
	return min(int(index), length)
}

// Foldl implements Data.Foldable.foldlArray.
func Foldl[A, B any](f func(B, A) B, init B, xs []A) B {
	acc := init
	for _, x := range xs {
		acc = f(acc, x)
	}
	return acc
}

// Traverse implements Data.Traversable.traverseArrayImpl at ONE applicative.
// The PureScript foreign is rank-2 — its `m` is a type constructor used at
// several payload types in one body, which Go type parameters cannot spell —
// so every m-value crosses as the single boxed family struct M and the
// payloads inside it cross as any (parametric positions, never inspected
// here). The result array is built as a real []B, so the caller's typed
// unbox of the final payload holds.
func Traverse[M, A, B any](
	apply func(M) func(M) M,
	mapF func(func(any) any) func(M) M,
	pure func(any) M,
	f func(A) M,
	xs []A,
) M {
	acc := pure([]B{})
	for _, x := range xs {
		snoc := func(bsBoxed any) any {
			bs := bsBoxed.([]B)
			return func(bBoxed any) any {
				out := make([]B, len(bs), len(bs)+1)
				copy(out, bs)
				return append(out, bBoxed.(B))
			}
		}
		acc = apply(mapF(snoc)(acc))(f(x))
	}
	return acc
}

// Appender returns a traversal's typed snoc. It appends in place only to the
// slice it returned last (same backing array, length and capacity) and copies
// any other, so an applicative that combines one accumulator more than once
// never sees its arrays alias, while a sequential traversal appends in
// amortized constant time.
func Appender[B any]() func([]B, B) []B {
	var last []B
	return func(bs []B, b B) []B {
		if len(bs) != len(last) || cap(bs) != cap(last) || (len(bs) > 0 && &bs[0] != &last[0]) {
			bs = bs[:len(bs):len(bs)]
		}
		last = append(bs, b)
		return last
	}
}

// TraverseEffect is the typed traversal of an array in the Effect applicative
// (Effect a == func() a). Unlike Traverse over a boxed ADT family, Effect needs
// no boxing: run each effect in order and collect the typed results, returning
// the Effect of the result array (func() []B). Fully concrete — no any.
func TraverseEffect[A, B any](f func(A) func() B, xs []A) func() []B {
	return func() []B {
		out := make([]B, 0, len(xs))
		for _, x := range xs {
			out = append(out, f(x)())
		}
		return out
	}
}

// Foldr implements Data.Foldable.foldrArray.
func Foldr[A, B any](f func(A, B) B, init B, xs []A) B {
	acc := init
	for i := len(xs) - 1; i >= 0; i-- {
		acc = f(xs[i], acc)
	}
	return acc
}

// Unfoldr repeatedly expands a seed until the producer returns Nothing.
// The representation and projections stay caller-supplied so monomorphized
// Maybe/Tuple structs remain concrete without reflection.
func Unfoldr[M, T, A, B any](
	isNothing func(M) bool,
	fromJust func(M) T,
	fst func(T) A,
	snd func(T) B,
	produce func(B) M,
	seed B,
) []A {
	out := []A{}
	for {
		next := produce(seed)
		if isNothing(next) {
			return out
		}
		pair := fromJust(next)
		out = append(out, fst(pair))
		seed = snd(pair)
	}
}

// FindIndex implements Data.Array.findIndexImpl: the first matching index.
func FindIndex[A any](predicate func(A) bool, xs []A) (int, bool) {
	for i, x := range xs {
		if predicate(x) {
			return int(i), true
		}
	}
	return 0, false
}

// Find returns the first matching value.
func Find[A any](predicate func(A) bool, xs []A) (A, bool) {
	for _, x := range xs {
		if predicate(x) {
			return x, true
		}
	}
	var zero A
	return zero, false
}

// FindLastIndex implements Data.Array.findLastIndexImpl: the last matching
// index.
func FindLastIndex[A any](predicate func(A) bool, xs []A) (int, bool) {
	for i := len(xs) - 1; i >= 0; i-- {
		if predicate(xs[i]) {
			return int(i), true
		}
	}
	return 0, false
}

// Partition implements Data.Array.partitionImpl. The `{ yes, no }` record is
// the closed-shape struct the generated code uses for it.
func Partition[A any](predicate func(A) bool, xs []A) struct {
	No  []A
	Yes []A
} {
	yes := []A{}
	no := []A{}
	for _, x := range xs {
		if predicate(x) {
			yes = append(yes, x)
		} else {
			no = append(no, x)
		}
	}
	return struct {
		No  []A
		Yes []A
	}{No: no, Yes: yes}
}

// Scanl implements Data.Array.scanlImpl: every intermediate left fold
// accumulator, excluding the seed.
func Scanl[A, B any](f func(B, A) B, init B, xs []A) []B {
	out := make([]B, len(xs))
	acc := init
	for i, x := range xs {
		acc = f(acc, x)
		out[i] = acc
	}
	return out
}

// Scanr implements Data.Array.scanrImpl: every intermediate right fold
// accumulator, excluding the seed, in source order.
func Scanr[A, B any](f func(A, B) B, init B, xs []A) []B {
	out := make([]B, len(xs))
	acc := init
	for i := len(xs) - 1; i >= 0; i-- {
		acc = f(xs[i], acc)
		out[i] = acc
	}
	return out
}

// Foldr1 implements Data.Array.NonEmpty.Internal.foldr1Impl over the
// non-empty array's underlying slice, seeding with the last element.
func Foldr1[A any](f func(A, A) A, xs []A) A {
	acc := xs[len(xs)-1]
	for i := len(xs) - 2; i >= 0; i-- {
		acc = f(xs[i], acc)
	}
	return acc
}

// Foldl1 implements Data.Array.NonEmpty.Internal.foldl1Impl over the
// non-empty array's underlying slice, seeding with the first element.
func Foldl1[A any](f func(A, A) A, xs []A) A {
	acc := xs[0]
	for _, x := range xs[1:] {
		acc = f(acc, x)
	}
	return acc
}

// Traverse1 implements Data.Array.NonEmpty.Internal.traverse1Impl at ONE
// Apply, boxed exactly like Traverse. An Apply has no `pure`, so — like the
// JS implementation — the traversal seeds from the last element and conses
// the earlier ones on from right to left.
func Traverse1[M, A, B any](
	apply func(M) func(M) M,
	mapF func(func(any) any) func(M) M,
	f func(A) M,
	xs []A,
) M {
	singleton := func(bBoxed any) any { return []B{bBoxed.(B)} }
	cons := func(bBoxed any) any {
		return func(bsBoxed any) any {
			bs := bsBoxed.([]B)
			out := make([]B, 0, len(bs)+1)
			out = append(out, bBoxed.(B))
			return append(out, bs...)
		}
	}
	acc := mapF(singleton)(f(xs[len(xs)-1]))
	for i := len(xs) - 2; i >= 0; i-- {
		acc = apply(mapF(cons)(f(xs[i])))(acc)
	}
	return acc
}

// Extend implements Control.Extend.arrayExtend: f applied to every suffix of
// xs. The suffixes share xs's elements and cannot grow into each other.
func Extend[A, B any](f func([]A) B, xs []A) []B {
	out := make([]B, len(xs))
	for i := range xs {
		out[i] = f(xs[i:len(xs):len(xs)])
	}
	return out
}

// nubSetHint caps the room NubComparable's set starts with, so that a long
// array of few distinct elements does not reserve a set its length.
const nubSetHint = 4096

// nubDenseInts is NubComparable for Ints that lie within a span not much
// wider than the array is long, marked in a bitset instead of a hash set.
func nubDenseInts(xs []int) ([]int, bool) {
	if len(xs) == 0 {
		return []int{}, true
	}
	low, high := slices.Min(xs), slices.Max(xs)
	span := uint(high) - uint(low)
	if span >= uint(8*len(xs)+512) {
		return nil, false
	}
	seen := make([]uint64, span/64+1)
	out := make([]int, 0, min(len(xs), int(span)+1))
	for _, x := range xs {
		offset := uint(x) - uint(low)
		word, bit := offset/64, uint64(1)<<(offset%64)
		if seen[word]&bit == 0 {
			seen[word] |= bit
			out = append(out, x)
		}
	}
	return out, true
}

// SortInts sorts xs in place, ascending. Many Ints that span a range no wider
// than a few times their count, as small keys and counts do, are counted
// instead of compared: one pass to count each value and one to write them back.
func SortInts(xs []int) {
	if len(xs) < 64 {
		slices.Sort(xs)
		return
	}
	lowest, highest := xs[0], xs[0]
	for _, x := range xs {
		lowest = min(lowest, x)
		highest = max(highest, x)
	}
	span := uint(highest) - uint(lowest)
	if span >= uint(4*len(xs)) {
		slices.Sort(xs)
		return
	}
	counts := make([]int32, span+1)
	for _, x := range xs {
		counts[uint(x)-uint(lowest)]++
	}
	at := 0
	for offset, count := range counts {
		value := lowest + offset
		for range count {
			xs[at] = value
			at++
		}
	}
}

// SortedSteps is Data.Array.sort of Ints for a loop that only reads the
// sorted elements, the element at position i being
// sorted[first+i*step]. Elements already in order are read where they
// are, those in descending order are read backwards, and only others are
// copied and sorted.
func SortedSteps(xs []int) (sorted []int, first int, step int) {
	if len(xs) < 2 || xs[0] <= xs[1] {
		if nonDecreasing(xs) {
			return xs, 0, 1
		}
	} else if nonIncreasing(xs) {
		return xs, len(xs) - 1, -1
	}
	sorted = slices.Clone(xs)
	SortInts(sorted)
	return sorted, 0, 1
}

func nonDecreasing(xs []int) bool {
	at := 1
	for ; at+8 <= len(xs); at += 8 {
		w := xs[at-1 : at+8]
		if w[1] < w[0] || w[2] < w[1] || w[3] < w[2] || w[4] < w[3] ||
			w[5] < w[4] || w[6] < w[5] || w[7] < w[6] || w[8] < w[7] {
			return false
		}
	}
	for ; at < len(xs); at++ {
		if xs[at] < xs[at-1] {
			return false
		}
	}
	return true
}

func nonIncreasing(xs []int) bool {
	at := 1
	for ; at+8 <= len(xs); at += 8 {
		w := xs[at-1 : at+8]
		if w[0] < w[1] || w[1] < w[2] || w[2] < w[3] || w[3] < w[4] ||
			w[4] < w[5] || w[5] < w[6] || w[6] < w[7] || w[7] < w[8] {
			return false
		}
	}
	for ; at < len(xs); at++ {
		if xs[at-1] < xs[at] {
			return false
		}
	}
	return true
}
