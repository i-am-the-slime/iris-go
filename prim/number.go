package prim

// Data.Number, Data.Number.Format and Data.Int foreigns. Each mirrors the JS
// FFI of purescript-numbers / purescript-integers: IEEE special values (NaN,
// ±Infinity, -0) follow the ECMAScript Math.* rules, and every Number→String
// rendering follows ECMAScript's Number::toString / toFixed / toPrecision /
// toExponential digit selection. ECMAScript leaves the last-ulp rounding of
// the transcendental functions to the engine, and these use Go's math package,
// whose last digit can differ from V8's and JavaScriptCore's (as those differ
// from each other).

import (
	"math"
	"math/bits"
	"strconv"
	"strings"
	"unicode"
)

var NumberNaN = math.NaN()
var NumberInfinity = math.Inf(1)

func NumberIsNaN(n float64) bool {
	return math.IsNaN(n)
}

func NumberAcos(n float64) float64  { return math.Acos(n) }
func NumberAsin(n float64) float64  { return math.Asin(n) }
func NumberAtan(n float64) float64  { return math.Atan(n) }
func NumberCos(n float64) float64   { return math.Cos(n) }
func NumberSin(n float64) float64   { return math.Sin(n) }
func NumberTan(n float64) float64   { return math.Tan(n) }
func NumberExp(n float64) float64   { return math.Exp(n) }
func NumberLog(n float64) float64   { return math.Log(n) }
func NumberFloor(n float64) float64 { return math.Floor(n) }
func NumberTrunc(n float64) float64 { return math.Trunc(n) }

func NumberAtan2(y float64, x float64) float64 {
	return math.Atan2(y, x)
}

// NumberMax and NumberMin match Math.max/Math.min: NaN wins, and +0 is
// greater than -0.
// NumberMax is Math.max: NaN whenever either argument is NaN, where math.Max
// lets +Inf win over NaN.
func NumberMax(a float64, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Max(a, b)
}

// NumberMin is Math.min: NaN whenever either argument is NaN, where math.Min
// lets -Inf win over NaN.
func NumberMin(a float64, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Min(a, b)
}

// NumberPow is Math.pow. ECMAScript differs from C99 pow (Go's math.Pow) in
// two cases: a NaN exponent is always NaN, and ±1 to an infinite power is NaN.
func NumberPow(base float64, exponent float64) float64 {
	switch {
	case math.IsNaN(exponent):
		return math.NaN()
	case math.Abs(base) == 1 && math.IsInf(exponent, 0):
		return math.NaN()
	default:
		return math.Pow(base, exponent)
	}
}

// NumberRemainder is JS `%`: truncated remainder with the dividend's sign.
func NumberRemainder(n float64, m float64) float64 {
	return math.Mod(n, m)
}

// NumberRound is Math.round: nearest integer, ties toward +Infinity, keeping
// -0 for inputs in [-0.5, -0]. The step up from the floor is floor(2·fraction),
// 1 exactly when the fraction is at least a half, without a data-dependent
// branch. The fraction is exact except for tiny negative inputs, where n+1
// can round up to 1, hence the min. The result takes the input's sign, which
// only a zero result can lack. Infinities would make the fraction NaN.
// The conversion rounds n first: inlined where n is a product, Go could
// otherwise fuse it with the subtraction, and Math.round(100.1 * 100) would
// take the floor of the exact product's fraction, a hair below 0, and be
// 10009.
func NumberRound(n float64) float64 {
	n = float64(n)
	if math.IsInf(n, 0) {
		return n
	}
	floor := math.Floor(n)
	return math.Copysign(floor+min(math.Floor(2*(n-floor)), 1), n)
}

// NumberSign is Math.sign: NaN and ±0 map to themselves.
func NumberSign(n float64) float64 {
	switch {
	case math.IsNaN(n) || n == 0:
		return n
	case n < 0:
		return -1
	default:
		return 1
	}
}

// NumberFromString is Data.Number.fromStringImpl, an `Fn4`: JS parseFloat —
// the longest decimal-literal prefix after leading whitespace, or an
// `Infinity` prefix — kept only when the caller's isFinite accepts it.
func NumberFromString(s string, isFinite func(float64) bool) (float64, bool) {
	n := parseFloatPrefix(s)
	return n, isFinite(n)
}

func parseFloatPrefix(s string) float64 {
	if n, read := plainDecimalPrefix(s); read {
		return n
	}
	trimmed := strings.TrimLeftFunc(s, isJSWhitespace)
	unsigned := strings.TrimLeft(trimmed, "+-")
	if len(trimmed)-len(unsigned) > 1 {
		return math.NaN()
	}
	negative := strings.HasPrefix(trimmed, "-")
	if strings.HasPrefix(unsigned, "Infinity") {
		return math.Copysign(math.Inf(1), boolSign(negative))
	}
	literal := decimalLiteralPrefix(unsigned)
	if literal == "" {
		return math.NaN()
	}
	n, _ := strconv.ParseFloat(literal, 64)
	return math.Copysign(n, boolSign(negative))
}

// plainDecimalPrefix reads the common cases of parseFloatPrefix without
// trimming and without strconv: a word, which reads as NaN, and a decimal of
// at most 19 digits, an exponent aside, that is exactly the quotient or
// product of two doubles, a mantissa below 2^53 and a power of ten up to
// 10^22, which one division or multiplication rounds correctly. It reports
// false for anything else.
func plainDecimalPrefix(s string) (float64, bool) {
	at := 0
	sign := 1.0
	if at < len(s) && (s[at] == '-' || s[at] == '+') {
		if s[at] == '-' {
			sign = -1
		}
		at++
	}
	if at < len(s) && isASCIILetter(s[at]) && s[at] != 'I' {
		return math.NaN(), true
	}
	var mantissa uint64
	integerStart := at
	for ; at < len(s) && isDigit(s[at]); at++ {
		mantissa = mantissa*10 + uint64(s[at]-'0')
	}
	digits, exponent := at-integerStart, 0
	if at < len(s) && s[at] == '.' {
		at++
		fractionStart := at
		for ; at < len(s) && isDigit(s[at]); at++ {
			mantissa = mantissa*10 + uint64(s[at]-'0')
		}
		digits += at - fractionStart
		exponent = fractionStart - at
	}
	if digits == 0 || digits > 19 || mantissa >= 1<<53 {
		return 0, false
	}
	if at+1 < len(s) && (s[at] == 'e' || s[at] == 'E') {
		at++
		exponentSign := 1
		if s[at] == '-' || s[at] == '+' {
			if s[at] == '-' {
				exponentSign = -1
			}
			at++
		}
		written := 0
		for ; at < len(s) && isDigit(s[at]) && written < 100; at++ {
			written = written*10 + int(s[at]-'0')
		}
		exponent += exponentSign * written
	}
	switch n := float64(mantissa); {
	case mantissa == 0:
		return math.Copysign(0, sign), true
	case 0 <= exponent && exponent <= 22:
		return sign * n * exactPowersOfTen[exponent], true
	case -22 <= exponent && exponent < 0:
		return sign * n / exactPowersOfTen[-exponent], true
	}
	return 0, false
}

var exactPowersOfTen = [23]float64{
	1e0, 1e1, 1e2, 1e3, 1e4, 1e5, 1e6, 1e7, 1e8, 1e9, 1e10, 1e11,
	1e12, 1e13, 1e14, 1e15, 1e16, 1e17, 1e18, 1e19, 1e20, 1e21, 1e22,
}

func isDigit(c byte) bool {
	return '0' <= c && c <= '9'
}

func isASCIILetter(c byte) bool {
	return 'a' <= c|0x20 && c|0x20 <= 'z'
}

// isJSWhitespace is ECMAScript WhiteSpace or LineTerminator.
func isJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', '\u00a0', '\u2028', '\u2029', '\ufeff':
		return true
	}
	return unicode.Is(unicode.Zs, r)
}

func boolSign(negative bool) float64 {
	if negative {
		return -1
	}
	return 1
}

// decimalLiteralPrefix is the longest prefix of s matching
// `digits [. digits] [e [+-] digits]` (with at least one mantissa digit).
func decimalLiteralPrefix(s string) string {
	i := digitRun(s, 0)
	mantissaDigits := i
	if i < len(s) && s[i] == '.' {
		j := digitRun(s, i+1)
		mantissaDigits += j - (i + 1)
		i = j
	}
	if mantissaDigits == 0 {
		return ""
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		if k := digitRun(s, j); k > j {
			i = k
		}
	}
	return strings.TrimSuffix(s[:i], ".")
}

func digitRun(s string, from int) int {
	i := from
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
	}
	return i
}

// NumberToString is ECMAScript Number::toString(x) (radix 10): the shortest
// round-tripping digits, plain notation for decimal exponents in (-7, 21],
// exponential notation (`1e+21`, `1.5e-7`) outside it.
func NumberToString(n float64) string {
	var buffer [numberBufferSize]byte
	formatted, _ := appendNumber(buffer[:0], n)
	return string(formatted)
}

// AppendNumberString appends NumberToString(n) to out.
func AppendNumberString(out []byte, n float64) []byte {
	formatted, _ := appendNumber(out, n)
	return formatted
}

// numberBufferSize holds any Number::toString result: a sign, 17 digits and
// up to 20 zeros or a point and 6 zeros, or an exponent.
const numberBufferSize = 48

// appendNumber appends Number::toString(n) to out, and tells whether it is
// written as an integer in plain notation.
func appendNumber(out []byte, n float64) ([]byte, bool) {
	switch {
	case math.IsNaN(n):
		return append(out, "NaN"...), false
	case n == 0:
		return append(out, '0'), true
	case math.IsInf(n, 0):
		if n < 0 {
			out = append(out, '-')
		}
		return append(out, "Infinity"...), false
	case n < 0:
		out = append(out, '-')
		n = -n
	}
	if n < 1<<53 && n == math.Trunc(n) {
		return strconv.AppendInt(out, int64(n), 10), true
	}
	if n < shortFractionBound && isShortFraction(n) {
		return appendShortFraction(out, n), false
	}
	var buffer [24]byte
	digits, point := shortestDigits(buffer[:0], n)
	return appendDecimal(out, digits, point)
}

// A number below shortFractionBound whose fraction is a multiple of 2^-10
// has at most 5 integer and 10 fractional digits written out exactly, and
// two numbers of at most 15 significant digits are never the same double, so
// that exact expansion is the shortest one that reads back as the number.
const shortFractionBound = 1e5

const fractionScale = 1 << 10

func isShortFraction(n float64) bool {
	scaled := (n - math.Trunc(n)) * fractionScale
	return scaled == math.Trunc(scaled)
}

// appendShortFraction writes a positive number that isShortFraction: its
// integer part, and its fraction, which in lowest terms is m/2^k, as the k
// decimals of m×5^k.
func appendShortFraction(out []byte, n float64) []byte {
	whole := math.Trunc(n)
	out = strconv.AppendInt(out, int64(whole), 10)
	numerator, places := shortFraction(n - whole)
	decimals := numerator * powersOfFive[places]
	var digits [10]byte
	for at := places - 1; at >= 0; at-- {
		digits[at] = byte('0' + decimals%10)
		decimals /= 10
	}
	out = append(out, '.')
	return append(out, digits[:places]...)
}

// shortFraction is a fraction that isShortFraction in lowest terms, m/2^k:
// m, and k, the number of decimals it takes.
func shortFraction(fraction float64) (numerator int, places int) {
	scaled := uint(fraction * fractionScale)
	zeros := bits.TrailingZeros(scaled)
	return int(scaled >> zeros), 10 - zeros
}

var powersOfFive = [11]int{1, 5, 25, 125, 625, 3125, 15625, 78125, 390625, 1953125, 9765625}

// shortestDigits appends to digits the shortest digit string d, and returns
// it with the decimal point position p such that 0.d × 10^p == n.
func shortestDigits(digits []byte, n float64) ([]byte, int) {
	var buffer [32]byte
	formatted := strconv.AppendFloat(buffer[:0], n, 'e', -1, 64)
	at := len(formatted) - 1
	for formatted[at] != 'e' {
		at--
	}
	exponent := 0
	for _, digit := range formatted[at+2:] {
		exponent = exponent*10 + int(digit-'0')
	}
	if formatted[at+1] == '-' {
		exponent = -exponent
	}
	digits = append(digits, formatted[0])
	if at > 1 {
		digits = append(digits, formatted[2:at]...)
	}
	return digits, exponent + 1
}

// appendDecimal lays out digits with decimal point position point the way
// Number::toString does, switching to exponential notation when the point is
// beyond 21 or at or below -6, and tells whether it wrote a plain integer.
func appendDecimal(out []byte, digits []byte, point int) ([]byte, bool) {
	k := len(digits)
	switch {
	case k <= point && point <= 21:
		out = append(out, digits...)
		for range point - k {
			out = append(out, '0')
		}
		return out, true
	case 0 < point && point <= 21:
		out = append(out, digits[:point]...)
		out = append(out, '.')
		return append(out, digits[point:]...), false
	case -6 < point && point <= 0:
		out = append(out, "0."...)
		for range -point {
			out = append(out, '0')
		}
		return append(out, digits...), false
	default:
		return appendExponential(out, digits, point-1), false
	}
}

func appendExponential(out []byte, digits []byte, exponent int) []byte {
	out = append(out, digits[0])
	if len(digits) > 1 {
		out = append(out, '.')
		out = append(out, digits[1:]...)
	}
	out = append(out, 'e')
	if exponent < 0 {
		out = append(out, '-')
		exponent = -exponent
	} else {
		out = append(out, '+')
	}
	return strconv.AppendInt(out, int64(exponent), 10)
}

func exponentialNotation(digits string, exponent int) string {
	mantissa := digits[:1]
	if len(digits) > 1 {
		mantissa += "." + digits[1:]
	}
	sign := "+"
	if exponent < 0 {
		sign = "-"
		exponent = -exponent
	}
	return mantissa + "e" + sign + strconv.Itoa(exponent)
}

// NumberToFixed is Number.prototype.toFixed: exactly `digits` fraction digits,
// ties rounded away from zero on the exact binary value; |n| >= 1e21 falls
// back to toString. Out-of-range digits throw a RangeError in JS.
func NumberToFixed(digits int, n float64) string {
	return toFixed(int(digits), n)
}

func toFixed(digits int, n float64) string {
	requireDigitRange("toFixed", digits, 0)
	switch {
	case math.IsNaN(n) || math.IsInf(n, 0) || math.Abs(n) >= 1e21:
		return NumberToString(n)
	case n < 0:
		return "-" + toFixed(digits, -n)
	}
	rounded, point := roundExact(math.Abs(n), digits, true)
	whole := "0"
	if point > 0 {
		whole = rounded[:point]
	}
	fraction := strings.Repeat("0", max(0, -point)) + rounded[max(0, point):]
	if digits == 0 {
		return whole
	}
	return whole + "." + fraction[:digits]
}

// NumberToPrecision is Number.prototype.toPrecision: `precision` significant
// digits (ties away from zero), exponential notation when the decimal exponent
// is below -6 or at least `precision`.
func NumberToPrecision(precision int, n float64) string {
	return toPrecision(int(precision), n)
}

func toPrecision(precision int, n float64) string {
	switch {
	case math.IsNaN(n) || math.IsInf(n, 0):
		return NumberToString(n)
	}
	requireDigitRange("toPrecision", precision, 1)
	switch {
	case n < 0:
		return "-" + toPrecision(precision, -n)
	case n == 0:
		return formatPrecision(strings.Repeat("0", precision), 0)
	}
	rounded, point := roundExact(n, precision, false)
	return formatPrecision(rounded, point-1)
}

func formatPrecision(digits string, exponent int) string {
	precision := len(digits)
	switch {
	case exponent < -6 || exponent >= precision:
		return exponentialNotation(digits, exponent)
	case exponent == precision-1:
		return digits
	case exponent >= 0:
		return digits[:exponent+1] + "." + digits[exponent+1:]
	default:
		return "0." + strings.Repeat("0", -(exponent+1)) + digits
	}
}

// NumberToExponential is Number.prototype.toExponential: one integer digit and
// `digits` fraction digits (ties away from zero), always exponential notation.
func NumberToExponential(digits int, n float64) string {
	return toExponential(int(digits), n)
}

func toExponential(digits int, n float64) string {
	switch {
	case math.IsNaN(n) || math.IsInf(n, 0):
		return NumberToString(n)
	}
	requireDigitRange("toExponential", digits, 0)
	switch {
	case n < 0:
		return "-" + toExponential(digits, -n)
	case n == 0:
		return exponentialNotation(strings.Repeat("0", digits+1), 0)
	}
	rounded, point := roundExact(n, digits+1, false)
	return exponentialNotation(rounded, point-1)
}

func requireDigitRange(method string, digits int, lowest int) {
	if digits < lowest || digits > 100 {
		panic("RangeError: " + method + "() argument must be between " + strconv.Itoa(lowest) + " and 100")
	}
}

// roundExact rounds the exact decimal expansion of a positive finite n,
// halves rounding up (away from zero). With fixed it keeps `count` digits
// after the decimal point, otherwise `count` significant digits. The result
// is the kept digits and the decimal point position p (value 0.d × 10^p).
func roundExact(n float64, count int, fixed bool) (string, int) {
	if rounded, point, ok := roundCorrectly(n, count, fixed); ok {
		return rounded, point
	}
	return roundExpansion(n, count, fixed)
}

// roundExpansion is roundExact from the exact decimal expansion.
func roundExpansion(n float64, count int, fixed bool) (string, int) {
	digits, point := exactDigits(n)
	keep := count
	if fixed {
		keep = point + count
	}
	if keep < 0 {
		return "0", point
	}
	if keep >= len(digits) {
		return digits + strings.Repeat("0", keep-len(digits)), point
	}
	kept := []byte(digits[:keep])
	if digits[keep] >= '5' {
		i := len(kept) - 1
		for i >= 0 && kept[i] == '9' {
			kept[i] = '0'
			i--
		}
		if i < 0 {
			kept = append([]byte{'1'}, kept...)
			point++
			if !fixed {
				kept = kept[:len(kept)-1]
			}
		} else {
			kept[i]++
		}
	}
	if len(kept) == 0 {
		return "0", point
	}
	return string(kept), point
}

// roundCorrectly is roundExact without the exact expansion, from strconv's
// correctly rounded digits, where they are the same: strconv rounds a tie to
// even and roundExact away from zero, so it gives up where the digit after
// the kept ones could end the expansion, and where it cannot tell how long
// the expansion is. Writing out the up to 767 digits of the expansion took
// toFixed and toPrecision 650 ns a call.
func roundCorrectly(n float64, count int, fixed bool) (string, int, bool) {
	length, ok := exactLength(n)
	if !ok {
		return "", 0, false
	}
	shortest := strconv.FormatFloat(n, 'e', -1, 64)
	exponent, _ := strconv.Atoi(shortest[strings.IndexByte(shortest, 'e')+1:])
	point := exponent + 1
	keep := count
	if fixed {
		keep = point + count
	}
	switch {
	case keep <= 0 || keep+1 == length:
		return "", 0, false
	case keep >= length:
		digits, _ := significantDigits(strconv.FormatFloat(n, 'e', length-1, 64))
		return digits + strings.Repeat("0", keep-length), point, true
	}
	digits, roundedExponent := significantDigits(strconv.FormatFloat(n, 'e', keep-1, 64))
	if roundedExponent > exponent {
		point++
		if fixed {
			digits += "0"
		}
	}
	return digits, point, true
}

// significantDigits takes `d.ddde±x` apart into its digits and exponent.
func significantDigits(formatted string) (string, int) {
	mantissa, exponent, _ := strings.Cut(formatted, "e")
	e, _ := strconv.Atoi(exponent)
	return strings.Replace(mantissa, ".", "", 1), e
}

// exactLength is how many significant digits the exact decimal expansion of
// a positive finite float64 has, when it can be told cheaply.
func exactLength(n float64) (int, bool) {
	fraction, exponent := math.Frexp(n)
	mantissa := uint64(math.Ldexp(fraction, 53))
	exponent -= 53
	zeros := bits.TrailingZeros64(mantissa)
	mantissa >>= zeros
	exponent += zeros
	if exponent >= 0 {
		if exponent+bits.Len64(mantissa) > 63 {
			return 0, false
		}
		return len(strings.TrimRight(strconv.FormatUint(mantissa<<exponent, 10), "0")), true
	}
	// mantissa × 2^exponent is mantissa × 5^-exponent / 10^-exponent, whose
	// digits are those of the odd mantissa × 5^-exponent, which ends in no 0.
	magnitude := math.Log10(float64(mantissa)) + float64(-exponent)*math.Log10(5)
	whole := math.Floor(magnitude)
	if magnitude-whole < 1e-9 || whole+1-magnitude < 1e-9 {
		return 0, false
	}
	return int(whole) + 1, true
}

// exactDigits is the exact decimal expansion of a positive finite float64
// (at most 767 significant digits) as digits d and point p, value 0.d × 10^p.
func exactDigits(n float64) (string, int) {
	mantissa, exponent, _ := strings.Cut(strconv.FormatFloat(n, 'e', 800, 64), "e")
	e, _ := strconv.Atoi(exponent)
	return strings.TrimRight(strings.Replace(mantissa, ".", "", 1), "0"), e + 1
}

// Data.Int foreigns. quot and pow spell out JS `| 0` (ToInt32) in the
// PureScript FFI; here they wrap at int's width, as Go's own arithmetic does.

// IntFloor, IntCeil, IntTrunc and IntRound are Data.Int's floor, ceil,
// trunc and round, converted the way Go converts: NaN becomes 0 and
// anything outside the Int range, ±Infinity included, its nearest bound.
// IntRound rounds half away from zero, as math.Round does, so a negative
// half rounds down where JavaScript's Math.round rounds it up. On arm64
// each compiles to the rounding and one conversion.

func IntFloor(n float64) int { return integralToInt(math.Floor(n)) }

func IntCeil(n float64) int { return integralToInt(math.Ceil(n)) }

func IntTrunc(n float64) int { return integralToInt(math.Trunc(n)) }

func IntRound(n float64) int { return integralToInt(math.Round(n)) }

// IntQuot is `x / y | 0`: truncating division, 0 for a zero divisor.
// `bottom / -1` wraps to bottom, as `| 0` makes it in JS.
func IntQuot(x int, y int) int {
	if y == 0 {
		return 0
	}
	return x / y
}

// IntRem is JS `x % y` (the dividend's sign). JS yields NaN for a zero
// divisor, which no Int can hold; 0 matches the `| 0` reading of NaN.
func IntRem(x int, y int) int {
	if y == 0 {
		return 0
	}
	return x % y
}

// IntPow is Data.Int.pow: exponentiation by squaring in int, which wraps
// at int's width like every Int product. A negative exponent gives 1 / x^-y
// truncated: 0, except for the bases 1 and -1.
func IntPow(x int, y int) int {
	if y < 0 {
		switch x {
		case 1:
			return 1
		case -1:
			if y%2 == 0 {
				return 1
			}
			return -1
		}
		return 0
	}
	result := int(1)
	for ; y > 0; y >>= 1 {
		if y&1 == 1 {
			result *= x
		}
		x *= x
	}
	return result
}

// IntToStringAs is `i.toString(radix)` for a Radix in 2..36: lower-case
// digits with a leading `-` for negatives.
func IntToStringAs(radix int, i int) string {
	return strconv.FormatInt(int64(i), int(radix))
}

// IntDegree is Data.EuclideanRing.intDegree: `min(|x|, top)`, which is top
// for bottom, whose absolute value is no Int.
func IntDegree(x int) int {
	if x == math.MinInt {
		return math.MaxInt
	}
	return max(x, -x)
}
