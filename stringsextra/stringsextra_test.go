package stringsextra

import "testing"

func TestDistancesCountUtf16CodeUnits(t *testing.T) {
	cases := []struct {
		first, second string
		distance      int
		coefficient   float64
	}{
		{"kitten", "sitting", 3, 4.0 / 11},
		{"", "abc", 3, 0},
		{"aaaa", "aa", 2, 0.5},
		{"😀x", "😁x", 1, 0},
		{"𝐀𝐁", "𝐀", 2, 2.0 / 4},
	}
	for _, c := range cases {
		if got := Levenshtein(c.first, c.second); got != c.distance {
			t.Errorf("levenshtein %q %q = %d, expected %d", c.first, c.second, got, c.distance)
		}
		if got := SorensenDiceCoefficient(c.first, c.second); got != c.coefficient {
			t.Errorf("dice %q %q = %v, expected %v", c.first, c.second, got, c.coefficient)
		}
	}
}
