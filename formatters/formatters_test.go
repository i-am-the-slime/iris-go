package formatters

import (
	"math"
	"testing"
)

func TestShowNumberAsIntWritesTheRoundedNumberAsToStringDoes(t *testing.T) {
	cases := map[float64]string{2.5: "3", -2.5: "-2", -0.4: "0", 2147483648.5: "2147483649", 1e21: "1e+21", math.NaN(): "NaN", math.Inf(-1): "-Infinity"}
	for n, expected := range cases {
		if got := ShowNumberAsInt(n); got != expected {
			t.Errorf("%v: got %q, expected %q", n, got, expected)
		}
	}
}
