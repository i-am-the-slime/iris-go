// Package uints implements the foreign imports of purescript-uint's Data.UInt. A UInt is a
// newtype of Number holding a whole number from 0 to 2^32 - 1, and its operations are
// JavaScript's: the arithmetic of Numbers made unsigned again with `>>> 0`, and the bitwise
// operators of 32-bit integers.
package uints

import (
	"math"
	"strconv"
	"strings"
	"unicode"
)

// Number is a PureScript Int or Number.
type Number interface{ ~int | ~float64 }

const twoTo32 = 1 << 32

// From is `val >>> 0`, ToUint32: the value truncated toward zero and taken modulo 2^32, with NaN
// and the infinities 0.
func From[A Number](value A) float64 {
	return float64(toUint32(float64(value)))
}

// Exact is the conversion of a value when it gives back an equal value, as purescript-uint's
// `exact` compares them with `==`.
func Exact[A Number, B Number](convert func(A) B, value A) (B, bool) {
	converted := convert(value)
	return converted, float64(converted) == float64(value)
}

// toUint32 is ECMAScript's ToUint32.
func toUint32(n float64) uint32 {
	if math.IsNaN(n) || math.IsInf(n, 0) {
		return 0
	}
	if n >= 0 && n < twoTo32 {
		return uint32(n)
	}
	wrapped := math.Mod(math.Trunc(n), twoTo32)
	if wrapped < 0 {
		wrapped += twoTo32
	}
	return uint32(wrapped)
}

// ToInt is `uval | 0`: the UInt as a signed 32-bit integer, so 2^31 and above are negative, as
// JavaScript's Int has them.
func ToInt(u float64) int { return int(int32(toUint32(u))) }

func ToNumber(u float64) float64 { return u }

func Add(x, y float64) float64 { return float64(toUint32(x) + toUint32(y)) }

// Mul is `Math.imul(x, y) >>> 0`: the low 32 bits of the product.
func Mul(x, y float64) float64 { return float64(toUint32(x) * toUint32(y)) }

func Sub(x, y float64) float64 { return float64(toUint32(x) - toUint32(y)) }

// Div is `(x / y) >>> 0`: the quotient truncated, and 0 for a divisor of 0.
func Div(x, y float64) float64 { return From(x / y) }

// Mod is `(x % y) >>> 0`, and 0 for a divisor of 0.
func Mod(x, y float64) float64 { return From(math.Mod(x, y)) }

// Degree is `Math.abs(x | 0)`.
func Degree(x float64) int {
	signed := ToInt(x)
	if signed < 0 {
		return -signed
	}
	return signed
}

// Pow is `Math.pow(u, p) >>> 0`.
func Pow(u, p float64) float64 { return From(math.Pow(u, p)) }

func And(x, y float64) float64 { return float64(toUint32(x) & toUint32(y)) }

func Or(x, y float64) float64 { return float64(toUint32(x) | toUint32(y)) }

func Xor(x, y float64) float64 { return float64(toUint32(x) ^ toUint32(y)) }

// Shl is `(x << y) >>> 0`, shifting by y modulo 32.
func Shl(x, y float64) float64 { return float64(toUint32(x) << (toUint32(y) & 31)) }

// Shr is `(x >> y) >>> 0`: the shift of x as a signed 32-bit integer, so it fills with x's top
// bit.
func Shr(x, y float64) float64 {
	return float64(uint32(int32(toUint32(x)) >> (toUint32(y) & 31)))
}

// Zshr is `(x >>> y) >>> 0`, which fills with zeros.
func Zshr(x, y float64) float64 { return float64(toUint32(x) >> (toUint32(y) & 31)) }

func Complement(x float64) float64 { return float64(^toUint32(x)) }

// ToString is `x.toString()` of a whole number below 2^32.
func ToString(u float64) string { return strconv.FormatUint(uint64(u), 10) }

// FromStringImpl is `Number(s)` when it equals `parseInt(s)`, and NaN otherwise: the strings
// whose whole text and leading integer are the same number.
func FromStringImpl(s string) float64 {
	whole, leading := stringToNumber(s), parseInt(s)
	if whole == leading {
		return whole
	}
	return math.NaN()
}

func isWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u2028', '\u2029', '\ufeff':
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

// stringToNumber is JavaScript's `Number(s)`, ToNumber applied to a String.
func stringToNumber(s string) float64 {
	text := strings.TrimFunc(s, isWhitespace)
	if text == "" {
		return 0
	}
	if len(text) > 2 && text[0] == '0' {
		if radix := radixOf(text[1]); radix != 0 {
			return wholeInRadix(text[2:], radix)
		}
	}
	unsigned := strings.TrimLeft(text, "+-")
	if len(text)-len(unsigned) > 1 {
		return math.NaN()
	}
	if unsigned == "Infinity" {
		if text[0] == '-' {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	if !decimalLiteral(unsigned) {
		return math.NaN()
	}
	n, err := strconv.ParseFloat(text, 64)
	if err != nil && !math.IsInf(n, 0) {
		return math.NaN()
	}
	return n
}

func radixOf(prefix byte) int {
	switch prefix {
	case 'x', 'X':
		return 16
	case 'o', 'O':
		return 8
	case 'b', 'B':
		return 2
	}
	return 0
}

// wholeInRadix is the number digits spell in a radix, or NaN unless all of them are its digits.
func wholeInRadix(digits string, radix int) float64 {
	if digits == "" || digitPrefix(digits, radix) != len(digits) {
		return math.NaN()
	}
	return digitsValue(digits, radix)
}

// decimalLiteral tells whether s is ECMAScript's StrUnsignedDecimalLiteral without Infinity:
// digits with an optional point and fraction, or a point and a fraction, then an optional
// exponent.
func decimalLiteral(s string) bool {
	integer := digitPrefix(s, 10)
	rest := s[integer:]
	fraction := 0
	if strings.HasPrefix(rest, ".") {
		fraction = digitPrefix(rest[1:], 10)
		rest = rest[1+fraction:]
	}
	if integer == 0 && fraction == 0 {
		return false
	}
	if rest == "" {
		return true
	}
	if rest[0] != 'e' && rest[0] != 'E' {
		return false
	}
	exponent := strings.TrimPrefix(strings.TrimPrefix(rest[1:], "+"), "-")
	if len(rest[1:])-len(exponent) > 1 {
		return false
	}
	return exponent != "" && digitPrefix(exponent, 10) == len(exponent)
}

// parseInt is JavaScript's `parseInt(s)`: the integer the digits after leading whitespace, a sign
// and, for hexadecimal, `0x` spell, up to the first character that is not one; NaN without one.
func parseInt(s string) float64 {
	text := strings.TrimLeftFunc(s, isWhitespace)
	negative := false
	if text != "" && (text[0] == '+' || text[0] == '-') {
		negative = text[0] == '-'
		text = text[1:]
	}
	radix := 10
	if len(text) >= 2 && text[0] == '0' && (text[1] == 'x' || text[1] == 'X') {
		radix = 16
		text = text[2:]
	}
	digits := text[:digitPrefix(text, radix)]
	if digits == "" {
		return math.NaN()
	}
	value := digitsValue(digits, radix)
	if negative {
		return -value
	}
	return value
}

func digitPrefix(s string, radix int) int {
	for i := 0; i < len(s); i++ {
		if digitValue(s[i]) >= radix {
			return i
		}
	}
	return len(s)
}

func digitValue(c byte) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'z':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'Z':
		return int(c-'A') + 10
	}
	return 36
}

// digitsValue is the number digits in a radix spell, correctly rounded.
func digitsValue(digits string, radix int) float64 {
	if radix == 10 {
		n, _ := strconv.ParseFloat(digits, 64)
		return n
	}
	if whole, err := strconv.ParseUint(digits, radix, 64); err == nil {
		return float64(whole)
	}
	value := 0.0
	for i := 0; i < len(digits); i++ {
		value = value*float64(radix) + float64(digitValue(digits[i]))
	}
	return value
}
