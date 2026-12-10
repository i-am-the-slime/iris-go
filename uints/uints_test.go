package uints

import (
	"math"
	"testing"
)

func TestConversionsWrapAsUnsignedShiftDoes(t *testing.T) {
	if From(-1) != 4294967295 || From(4294967296.0) != 0 || From(-1.9) != 4294967295 || From(math.NaN()) != 0 {
		t.Errorf("From is ToUint32")
	}
	if ToInt(4294967295) != -1 || ToInt(2147483648) != -2147483648 || ToInt(7) != 7 {
		t.Errorf("ToInt is `| 0`")
	}
	if value, exact := Exact(From[float64], 3.5); exact || value != 3 {
		t.Errorf("3.5 is not a UInt")
	}
}

func TestArithmeticAndBitsWrapModuloTwoToThe32(t *testing.T) {
	top := 4294967295.0
	cases := []struct{ got, expected float64 }{
		{Add(top, 1), 0}, {Sub(0, 1), top}, {Mul(top, top), 1}, {Div(7, 0), 0}, {Mod(7, 0), 0},
		{Shl(1, 31), 2147483648}, {Shr(2147483648, 31), top}, {Zshr(2147483648, 31), 1},
		{Shl(1, 32), 1}, {Complement(0), top}, {Xor(top, 1), top - 1}, {Pow(3, 31), 1264544299},
	}
	for i, c := range cases {
		if c.got != c.expected {
			t.Errorf("case %d: got %v, expected %v", i, c.got, c.expected)
		}
	}
}

func TestFromStringImplIsNumberWhenItEqualsParseInt(t *testing.T) {
	whole := map[string]float64{"12": 12, " 12 ": 12, "12.0": 12, "5e0": 5, "0x1F": 31, "+7": 7, "\t9": 9, "": math.NaN()}
	for text, expected := range whole {
		if got := FromStringImpl(text); got != expected && !(math.IsNaN(got) && math.IsNaN(expected)) {
			t.Errorf("%q: got %v, expected %v", text, got, expected)
		}
	}
	for _, text := range []string{"12.5", "1e3", "-0x10", "0b11", "Infinity", "12abc", "1_0"} {
		if got := FromStringImpl(text); !math.IsNaN(got) {
			t.Errorf("%q: got %v, expected NaN", text, got)
		}
	}
}
