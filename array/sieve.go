package array

import "math"

// Sieve keeps each element of xs that keeps(s, x) admits for every element s kept before it:
// what `sieve (x : xs) = x : sieve (filter (keeps x) xs)` leaves of a list, without the
// filtered copies.
func Sieve[T any](keeps func(T, T) bool, xs []T) []T {
	var kept []T
	for _, x := range xs {
		admitted := true
		for _, s := range kept {
			if !keeps(s, x) {
				admitted = false
				break
			}
		}
		if admitted {
			kept = append(kept, x)
		}
	}
	return kept
}

// SieveIndivisibleRange is Sieve over Range(lower, upper) of the test `x mod s /= 0`: the
// Ints from lower to upper that no Int kept before them divides. From lower 2 on these are
// the primes, which are marked off in a table of the range instead of tested by division.
//
// The marking follows gopurs's fused range sieve (MIT, see THIRD_PARTY_NOTICES).
func SieveIndivisibleRange(lower int, upper int) []int {
	if upper < lower {
		return []int{}
	}
	if lower < 2 || upper > 1<<40 || upper-lower >= 1<<24 {
		return Sieve(indivisible, Range(lower, upper))
	}
	if lower == 2 {
		return primesUpTo(upper)
	}
	var stack [1024]bool
	var marked []bool
	if size := upper - lower + 1; size <= len(stack) {
		marked = stack[:size]
	} else {
		marked = make([]bool, size)
	}
	var kept []int
	for value := lower; value <= upper; value++ {
		if marked[value-lower] {
			continue
		}
		kept = append(kept, value)
		for multiple := value + value; multiple <= upper; multiple += value {
			marked[multiple-lower] = true
		}
	}
	return kept
}

// SieveIndivisible is Sieve of the test `x mod s /= 0`, where PureScript's `mod` by zero is
// zero, so a kept zero admits nothing after it.
func SieveIndivisible(xs []int) []int {
	return Sieve(indivisible, xs)
}

func indivisible(kept int, x int) bool {
	return kept != 0 && x%kept != 0
}

// primesUpTo marks off odd composites only, from each prime's square on, as gopurs's fused
// range sieve does when its range starts at 2.
func primesUpTo(upper int) []int {
	if upper < 2 {
		return []int{}
	}
	var stack [512]bool
	var composite []bool
	if size := upper>>1 + 1; size <= len(stack) {
		composite = stack[:size]
	} else {
		composite = make([]bool, size)
	}
	for value := 3; value*value <= upper; value += 2 {
		if composite[value>>1] {
			continue
		}
		for multiple := value * value; multiple <= upper; multiple += value << 1 {
			composite[multiple>>1] = true
		}
	}
	kept := make([]int, primeCountBound(upper)+1)
	kept[0] = 2
	count := 1
	for value := 3; value <= upper; value += 2 {
		kept[count] = value
		if !composite[value>>1] {
			count++
		}
	}
	return kept[:count:count]
}

// primeCountBound is at least the number of primes up to upper, so that the primes fit in
// one allocation.
func primeCountBound(upper int) int {
	switch {
	case upper < 17:
		return 6
	default:
		return int(1.26*float64(upper)/math.Log(float64(upper))) + 1
	}
}
