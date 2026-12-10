// Package stringsextra implements the foreign imports of purescript-strings-extra's
// Data.String.Extra. Both functions count UTF-16 code units, as JavaScript's string indices do.
package stringsextra

import "github.com/i-am-the-slime/iris-go/prim"

// Levenshtein is the edit distance between two strings: the fewest insertions, deletions and
// substitutions of code units that turn one into the other.
func Levenshtein(first, second string) int {
	if prim.IsASCII(first) && prim.IsASCII(second) {
		return distance([]byte(first), []byte(second))
	}
	return distance(prim.CodeUnits(first), prim.CodeUnits(second))
}

func distance[Unit byte | uint16](first, second []Unit) int {
	if len(first) == 0 {
		return len(second)
	}
	if len(second) == 0 {
		return len(first)
	}
	previous := make([]int, len(second)+1)
	for j := range previous {
		previous[j] = j
	}
	for i, unit := range first {
		diagonal := previous[0]
		previous[0] = i + 1
		for j, other := range second {
			substitution := diagonal
			if unit != other {
				substitution++
			}
			diagonal = previous[j+1]
			previous[j+1] = min(substitution, previous[j]+1, diagonal+1)
		}
	}
	return previous[len(second)]
}

// SorensenDiceCoefficient is twice the number of bigrams, pairs of adjacent code units, the two
// strings share, each counted as often as both have it, over the number of bigrams of both; 0 when
// either string is shorter than two code units.
func SorensenDiceCoefficient(left, right string) float64 {
	leftUnits, rightUnits := prim.CodeUnits(left), prim.CodeUnits(right)
	if len(leftUnits) < 2 || len(rightUnits) < 2 {
		return 0
	}
	bigrams := make(map[uint32]int, len(leftUnits)-1)
	for i := 0; i+1 < len(leftUnits); i++ {
		bigrams[bigram(leftUnits, i)]++
	}
	shared := 0
	for j := 0; j+1 < len(rightUnits); j++ {
		if key := bigram(rightUnits, j); bigrams[key] > 0 {
			bigrams[key]--
			shared++
		}
	}
	return 2 * float64(shared) / float64(len(leftUnits)+len(rightUnits)-2)
}

func bigram(units []uint16, at int) uint32 {
	return uint32(units[at])<<16 | uint32(units[at+1])
}
