// Package prim holds typed Go implementations of the Prelude's scalar foreign
// builtins (Data.Ord, Data.Show, Data.EuclideanRing). Each mirrors the JS FFI
// it replaces; the Ord comparators are generic in the Ordering slots because
// the generated ADT package is per-program and cannot be imported from here —
// the call site instantiates them at the concrete Ordering type.
package prim

import (
	"math"
	"math/bits"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"
)

func OrdInt[A any](lt A, eq A, gt A, x int, y int) A {
	return ord(lt, eq, gt, x, y)
}

func OrdNumber[A any](lt A, eq A, gt A, x float64, y float64) A {
	return ord(lt, eq, gt, x, y)
}

func OrdString[A any](lt A, eq A, gt A, x string, y string) A {
	return ord(lt, eq, gt, CompareString(x, y), 0)
}

// false < true, mirroring the JS comparison on booleans.
func OrdBoolean[A any](lt A, eq A, gt A, x bool, y bool) A {
	switch {
	case x == y:
		return eq
	case !x:
		return lt
	default:
		return gt
	}
}

// Chars are single UTF-16 code units held as runes, so comparing the runes
// orders them exactly as the JS FFI orders the one-unit strings.
func OrdChar[A any](lt A, eq A, gt A, x rune, y rune) A {
	return ord(lt, eq, gt, x, y)
}

func ord[A any, T int | rune | float64](lt A, eq A, gt A, x T, y T) A {
	switch {
	case x < y:
		return lt
	case x == y:
		return eq
	default:
		return gt
	}
}

func EqInt(x int, y int) bool {
	return x == y
}

func EqNumber(x float64, y float64) bool {
	return x == y
}

func EqString(x string, y string) bool {
	return x == y
}

func EqBoolean(x bool, y bool) bool {
	return x == y
}

func EqChar(x rune, y rune) bool {
	return x == y
}

func NumberSqrt(n float64) float64 {
	return math.Sqrt(n)
}

func NumberAbs(n float64) float64 {
	return math.Abs(n)
}

func NumberCeil(n float64) float64 {
	return math.Ceil(n)
}

func NumberIsFinite(n float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0)
}

func IntToNumber(n int) float64 {
	return float64(n)
}

func IntFromNumber(n float64) (int, bool) {
	if math.IsNaN(n) || math.IsInf(n, 0) || math.Trunc(n) != n || n < math.MinInt || n >= -math.MinInt {
		return 0, false
	}
	return int(n), true
}

// IntFromStringAs is Data.Int.fromStringAs: an optional '+' or '-' and one or
// more ASCII digits or letters below the radix, in either case, kept when the
// value fits an Int. It reads the text itself rather than with strconv, which
// allocates a *NumError for every failure: words that are no numbers cost
// nothing.
func IntFromStringAs(radix int, s string) (int, bool) {
	if radix < 2 || radix > 36 {
		return 0, false
	}
	digits := s
	negative := false
	if len(digits) > 0 && (digits[0] == '+' || digits[0] == '-') {
		negative = digits[0] == '-'
		digits = digits[1:]
	}
	if len(digits) == 0 {
		return 0, false
	}
	if radix == 10 && len(digits) < 19 {
		return shortDecimal(negative, digits)
	}
	limit := uint64(1) << (strconv.IntSize - 1)
	if !negative {
		limit--
	}
	base := uint64(radix)
	cutoff := limit / base
	var magnitude uint64
	for index := 0; index < len(digits); index++ {
		digit := uint64(digitValue(digits[index]))
		if digit >= base || magnitude > cutoff {
			return 0, false
		}
		magnitude *= base
		if magnitude > limit-digit {
			return 0, false
		}
		magnitude += digit
	}
	if negative {
		return int(-magnitude), true
	}
	return int(magnitude), true
}

// shortDecimal reads fewer than 19 decimal digits, which cannot overflow an int64.
func shortDecimal(negative bool, digits string) (int, bool) {
	magnitude := 0
	for index := 0; index < len(digits); index++ {
		digit := digits[index] - '0'
		if digit > 9 {
			return 0, false
		}
		magnitude = magnitude*10 + int(digit)
	}
	if negative {
		return -magnitude, true
	}
	return magnitude, true
}

func digitValue(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return int(c - '0')
	case 'a' <= c && c <= 'z':
		return int(c-'a') + 10
	case 'A' <= c && c <= 'Z':
		return int(c-'A') + 10
	default:
		return 36
	}
}

func EffectPure[A any](value A) func() A {
	return func() A {
		return value
	}
}

// RunST implements Control.Monad.ST.Internal.run — force the ST action.
func RunST[A any](st func() A) A {
	return st()
}

func RunEffectFn1[A, R any](f func(A) R, a A) func() R {
	return func() R {
		return f(a)
	}
}

func MkEffectFn1[A, R any](f func(A) func() R) func(A) R {
	return func(a A) R {
		return f(a)()
	}
}

func ShowInt(n int) string {
	return strconv.Itoa(n)
}

// decimalLength is the number of decimal digits of a non-negative int.
func decimalLength(n int) int {
	length := 1
	for ; n >= 10; n /= 10 {
		length++
	}
	return length
}

// ShowIntLength is the length of ShowInt(n) without building the string.
func ShowIntLength(n int) int {
	var buffer [20]byte
	return len(strconv.AppendInt(buffer[:0], int64(n), 10))
}

// ShowString mirrors Data.Show.showStringImpl: the string wrapped in double
// quotes with the standard escape sequences. strconv.Quote matches the JS
// JSON-style escaping closely enough for diagnostic output.
// ShowArray implements Data.Show.showArrayImpl: each element shown, joined by
// commas, in brackets.
func ShowArray[T any](show func(T) string, xs []T) string {
	shown := make([]string, len(xs))
	for i, x := range xs {
		shown[i] = show(x)
	}
	return "[" + strings.Join(shown, ",") + "]"
}

func ShowString(s string) string {
	shown := AppendShowString(make([]byte, 0, len(s)+len(s)/4+2), s)
	return unsafe.String(unsafe.SliceData(shown), len(shown))
}

// AppendShowString appends ShowString(s) to b.
func AppendShowString(b []byte, s string) []byte {
	b = append(b, '"')
	start := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 0x20 && c != 0x7F && c != '"' && c != '\\' {
			continue
		}
		b = append(b, s[start:i]...)
		start = i + 1
		var numeric bool
		b, numeric = appendEscaped(b, c, '"')
		if numeric && i+1 < len(s) && s[i+1] >= '0' && s[i+1] <= '9' {
			b = append(b, "\\&"...)
		}
	}
	b = append(b, s[start:]...)
	return append(b, '"')
}

// SumShownCodePoints is SumCodePoints(ShowString(s), initial) without building
// the shown text where s is ASCII: the quotes, and each byte or its escape.
// Eight bytes at a time with nothing to escape, a byte below 0x20 gains a
// borrow when 0x20 is taken from it, and a quote, backslash or DEL is a zero
// byte of the word XORed with it; a borrow marks only bytes from the first
// such on. A word with one is looked up a byte at a time, and the bytes are
// walked one by one only where one is a decimal escape.
func SumShownCodePoints(s string, initial int) int {
	const ones, highBits = 0x0101010101010101, 0x8080808080808080
	zeroAt := func(word uint64) uint64 {
		return (word - ones) &^ word & highBits
	}
	total := initial + 2*'"'
	offset := 0
	for ; offset+8 <= len(s); offset += 8 {
		word := eightBytes(s, offset)
		escaped := zeroAt(word^ones*'"') | zeroAt(word^ones*'\\') | zeroAt(word^ones*0x7F) |
			(word-ones*0x20)&^word&highBits
		if !allAscii(word) {
			return SumCodePoints(ShowString(s), initial)
		}
		if escaped == 0 {
			total += asciiByteSum(word)
			continue
		}
		if shown, plain := shownWord(word); plain {
			total += shown
			continue
		}
		for at := offset; at < offset+8; at++ {
			total += shownASCII(s, at)
		}
	}
	for ; offset < len(s); offset++ {
		if s[offset] >= utf8.RuneSelf {
			return SumCodePoints(ShowString(s), initial)
		}
		total += shownASCII(s, offset)
	}
	return total
}

// shownASCII adds up the code points ShowString writes for the ASCII byte at
// offset: the byte, or its escape, and `\&` after a decimal escape that a
// digit follows.
func shownASCII(s string, offset int) int {
	shown := shownSums[s[offset]]
	total := int(shown &^ decimalEscape)
	if next := offset + 1; shown&decimalEscape != 0 && next < len(s) && s[next] >= '0' && s[next] <= '9' {
		total += '\\' + '&'
	}
	return total
}

// shownWord adds up the code points ShowString writes for the eight ASCII
// bytes of word, each looked up at once, unless one is a decimal escape, whose
// sum depends on the byte after it.
func shownWord(word uint64) (int, bool) {
	first, second := shownSums[word&0x7F], shownSums[word>>8&0x7F]
	third, fourth := shownSums[word>>16&0x7F], shownSums[word>>24&0x7F]
	fifth, sixth := shownSums[word>>32&0x7F], shownSums[word>>40&0x7F]
	seventh, eighth := shownSums[word>>48&0x7F], shownSums[word>>56&0x7F]
	if (first|second|third|fourth|fifth|sixth|seventh|eighth)&decimalEscape != 0 {
		return 0, false
	}
	return int(first+second+third+fourth) + int(fifth+sixth+seventh+eighth), true
}

// shownSums holds, for each ASCII byte, the sum of the code points ShowString
// writes for it, with decimalEscape set where that is a decimal escape.
var shownSums = func() (sums [utf8.RuneSelf]uint16) {
	for c := range utf8.RuneSelf {
		var buffer [8]byte
		shown, decimal := appendEscaped(buffer[:0], byte(c), '"')
		if c >= 0x20 && c != 0x7F && c != '"' && c != '\\' {
			shown, decimal = []byte{byte(c)}, false
		}
		for _, b := range shown {
			sums[c] += uint16(b)
		}
		if decimal {
			sums[c] |= decimalEscape
		}
	}
	return sums
}()

const decimalEscape = 1 << 15

// appendEscaped appends the escape Data.Show writes for c, a quote, a backslash
// or a control character: a named escape, or else a decimal one, which it
// reports, since a digit after it needs `\&` not to read as part of it.
func appendEscaped(b []byte, c byte, quote byte) (escaped []byte, numeric bool) {
	switch c {
	case quote, '\\':
		return append(b, '\\', c), false
	case 0x07:
		return append(b, '\\', 'a'), false
	case '\b':
		return append(b, '\\', 'b'), false
	case '\f':
		return append(b, '\\', 'f'), false
	case '\n':
		return append(b, '\\', 'n'), false
	case '\r':
		return append(b, '\\', 'r'), false
	case '\t':
		return append(b, '\\', 't'), false
	case '\v':
		return append(b, '\\', 'v'), false
	}
	return strconv.AppendInt(append(b, '\\'), int64(c), 10), true
}

// ShowChar mirrors Data.Show.showCharImpl: a single rune (Char is a one-rune
// string) wrapped in single quotes with escaping.
func ShowChar(c rune) string {
	return string(AppendShowChar(make([]byte, 0, 6), c))
}

// AppendShowChar appends ShowChar(c) to b.
func AppendShowChar(b []byte, c rune) []byte {
	b = append(b, '\'')
	if c < 0x20 || c == 0x7F || c == '\'' || c == '\\' {
		b, _ = appendEscaped(b, byte(c), '\'')
	} else {
		b = AppendRune(b, c)
	}
	return append(b, '\'')
}

// BoolNot is Data.HeytingAlgebra.boolNot.
func BoolNot(b bool) bool {
	return !b
}

// UnsafeCoerce implements Unsafe.Coerce. The backend only emits this at sites
// where the closed-world types have already chosen both representations.
//
// The one representation change it bridges is JS's single number type: an
// Int stored as a Foreign (`unsafeToForeign 3`) is a Go int, read back as a
// Number.
func UnsafeCoerce[A, B any](a A) B {
	if b, ok := any(a).(B); ok {
		return b
	}
	if n, ok := any(a).(int); ok {
		if b, ok := any(float64(n)).(B); ok {
			return b
		}
	}
	return any(a).(B)
}

// The Data.Semiring / Data.Ring scalar foreigns. PureScript's Int is Go's
// int, so results wrap at the platform's width (64 bits on 64-bit targets),
// not at JavaScript's 32.
func IntAdd(x int, y int) int {
	return x + y
}

func IntMul(x int, y int) int {
	return x * y
}

func IntSub(x int, y int) int {
	return x - y
}

// The Data.Int.Bits foreigns at Go's int width: shift counts are taken modulo
// the width, as JavaScript takes them modulo 32, and `zshr` shifts the
// unsigned bits: IntZshr(-1, 1) is math.MaxInt, where JavaScript gives 2^31 - 1.
func IntAnd(x int, y int) int {
	return x & y
}

func IntOr(x int, y int) int {
	return x | y
}

func IntXor(x int, y int) int {
	return x ^ y
}

func IntShl(x int, n int) int {
	return x << (n & signShift)
}

func IntShr(x int, n int) int {
	return x >> (n & signShift)
}

func IntZshr(x int, n int) int {
	return int(uint(x) >> (n & signShift))
}

func IntComplement(x int) int {
	return ^x
}

// signShift is the shift that leaves an int's sign bit alone: its width less one.
const signShift = bits.UintSize - 1

func NumAdd(x float64, y float64) float64 {
	return x + y
}

func NumMul(x float64, y float64) float64 {
	return x * y
}

func NumSub(x float64, y float64) float64 {
	return x - y
}

// Euclidean division and modulo, matching the Prelude's JS semantics:
// division by zero yields 0 and the modulo is always non-negative. Go's
// truncating `/` and `%` are corrected without a branch: a negative
// remainder moves up by |y| and the quotient one step away from y's sign.
// Go's `/` wraps `bottom / -1` to bottom. Both bodies are small
// enough to inline, so a constant divisor folds into a multiply.
func IntDiv(x int, y int) int {
	if y == 0 {
		return 0
	}
	sign := y>>signShift | 1
	return x/y - (x%y)>>signShift&sign
}

func IntMod(x int, y int) int {
	if y == 0 {
		return 0
	}
	remainder := x % y
	magnitude := (y ^ y>>signShift) - y>>signShift
	return remainder + remainder>>signShift&magnitude
}

// IntDivPositive and IntModPositive are IntDiv and IntMod for a divisor the
// compiler knows to be a positive constant: Go divides by it with a multiply,
// and the Euclidean correction of the remainder is a conditional add that Go
// compiles to a select.
func IntDivPositive(x int, divisor int) int {
	return x/divisor + (x%divisor)>>signShift
}

func IntModPositive(x int, divisor int) int {
	remainder := x % divisor
	if remainder < 0 {
		remainder += divisor
	}
	return remainder
}

// PureScript Int is Go's int, so its Bounded instance is int's range: 64 bits on
// 64-bit targets, where JavaScript has 32. They are variables, not constants, so that
// `top + 1` wraps as every Int sum does rather than failing to compile.
var TopInt = math.MaxInt
var BottomInt = math.MinInt

var TopNumber = math.Inf(1)
var BottomNumber = math.Inf(-1)

func StringContains(pattern string, value string) bool {
	return strings.Contains(value, pattern)
}

// ShowNumber mirrors the JS FFI: Number::toString, with ".0" appended when
// it reads as integral (JS `isNaN(str + ".0")` trick).
func ShowNumber(n float64) string {
	var buffer [numberBufferSize + 2]byte
	return string(AppendShowNumber(buffer[:0], n))
}

// ShowNumberLength is the length of ShowNumber(n), which is ASCII, without
// building the string.
func ShowNumberLength(n float64) int {
	magnitude := math.Abs(n)
	if magnitude < shortFractionBound && isShortFraction(magnitude) {
		sign := 0
		if n < 0 {
			sign = 1
		}
		whole := math.Trunc(magnitude)
		if whole == magnitude {
			return sign + decimalLength(int(whole)) + len(".0")
		}
		_, places := shortFraction(magnitude - whole)
		return sign + decimalLength(int(whole)) + len(".") + places
	}
	var buffer [numberBufferSize + 2]byte
	return len(AppendShowNumber(buffer[:0], n))
}

// AppendShowNumber appends ShowNumber(n) to b.
func AppendShowNumber(b []byte, n float64) []byte {
	formatted, integral := appendNumber(b, n)
	if integral {
		formatted = append(formatted, ".0"...)
	}
	return formatted
}
