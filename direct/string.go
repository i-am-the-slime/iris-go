package direct

import (
	"math"
	"unicode/utf8"
	"unsafe"

	"github.com/i-am-the-slime/iris-go/prim"
)

// The Data.String.CodePoints foreigns receive a PureScript fallback for engines
// without native code point support; generated code passes nil for it.

// CodePointSingleton implements Data.String.CodePoints._singleton.
func CodePointSingleton(_ any, codePoint int) string {
	return prim.RuneString(rune(codePoint))
}

// CodePointsFromArray implements Data.String.CodePoints._fromCodePointArray.
func CodePointsFromArray(_ any, codePoints []int) string {
	out := make([]byte, 0, encodedLength(codePoints))
	for _, codePoint := range codePoints {
		switch point := uint(codePoint); {
		case point < utf8.RuneSelf:
			out = append(out, byte(point))
		case point < 0x800:
			out = append(out, 0xC0|byte(point>>6), 0x80|byte(point)&0x3F)
		case point < 0x10000 && (point < 0xD800 || point > 0xDFFF):
			out = append(out, 0xE0|byte(point>>12), 0x80|byte(point>>6)&0x3F, 0x80|byte(point)&0x3F)
		case point > 0xFFFF && point <= utf8.MaxRune:
			out = append(out, 0xF0|byte(point>>18), 0x80|byte(point>>12)&0x3F, 0x80|byte(point>>6)&0x3F, 0x80|byte(point)&0x3F)
		default:
			out = prim.AppendRune(out, rune(codePoint))
		}
	}
	return unsafe.String(unsafe.SliceData(out), len(out))
}

// SumCodePointArray is SumCodePoints(CodePointsFromArray(nil, points), initial)
// without building the text where every point is a scalar value, which the
// text holds as it is.
// A surrogate is a point whose bits above the low eleven are surrogateTag.
const surrogateTag = 0xD800 >> 11

func SumCodePointArray(points []int, initial int) int {
	if total, scalar := scalarValueSum(points); scalar {
		return initial + total
	}
	return prim.SumCodePoints(CodePointsFromArray(nil, points), initial)
}

// scalarScalarValueSum is scalarValueSum a point at a time, in two lanes.
func scalarScalarValueSum(points []int) (total int, scalar bool) {
	lowestTag, highest := uint(math.MaxUint), uint(0)
	otherTotal, otherLowestTag, otherHighest := 0, uint(math.MaxUint), uint(0)
	pairs := len(points) &^ 1
	for at := 0; at < pairs; at += 2 {
		point, other := points[at], points[at+1]
		total += point
		otherTotal += other
		lowestTag = min(lowestTag, uint(point>>11)^surrogateTag)
		otherLowestTag = min(otherLowestTag, uint(other>>11)^surrogateTag)
		highest = max(highest, uint(point))
		otherHighest = max(otherHighest, uint(other))
	}
	for _, point := range points[pairs:] {
		total += point
		lowestTag = min(lowestTag, uint(point>>11)^surrogateTag)
		highest = max(highest, uint(point))
	}
	return total + otherTotal, min(lowestTag, otherLowestTag) != 0 && max(highest, otherHighest) <= utf8.MaxRune
}

// encodedLength is the number of bytes the code points take in UTF-8, as long
// as each is one; anything else takes the three of U+FFFD or a lone surrogate.
func encodedLength(codePoints []int) int {
	length := 0
	for _, codePoint := range codePoints {
		switch {
		case uint(codePoint) < utf8.RuneSelf:
			length++
		case uint(codePoint) < 0x800:
			length += 2
		case uint(codePoint) < 0x10000 || codePoint > utf8.MaxRune:
			length += 3
		default:
			length += 4
		}
	}
	return length
}

// ToCodePointArray implements Data.String.CodePoints._toCodePointArray.
func ToCodePointArray(_ any, _ any, s string) []int {
	if prim.HasSurrogates(s) {
		points := []int{}
		for _, point := range prim.Characters(s) {
			points = append(points, int(point))
		}
		return points
	}
	points := make([]int, 0, utf8.RuneCountInString(s))
	for _, point := range s {
		points = append(points, int(point))
	}
	return points
}

// CodePointLength is Data.String.CodePoints.length, which the compiler emits
// in place of the length of _toCodePointArray's result.
func CodePointLength(s string) int {
	return prim.CountCodePoints(s)
}

// CodePointLengthUpTo is min(CodePointLength(s), limit), counting no further
// than limit: the compiler uses it where the length is only compared with
// integers below limit.
func CodePointLengthUpTo(limit int, s string) int {
	count := 0
	for range prim.Characters(s) {
		if count >= limit {
			break
		}
		count++
	}
	return count
}

// CodePointAt implements Data.String.CodePoints._codePointAt.
func CodePointAt(_ any, _ any, index int, s string) (int, bool) {
	if index < 0 {
		return 0, false
	}
	seen := 0
	for _, point := range prim.Characters(s) {
		if seen == index {
			return int(point), true
		}
		seen++
	}
	return 0, false
}

// CodePointCountPrefix implements Data.String.CodePoints._countPrefix.
func CodePointCountPrefix(_ any, _ any, predicate func(int) bool, s string) int {
	count := 0
	for _, point := range prim.Characters(s) {
		if !predicate(int(point)) {
			break
		}
		count++
	}
	return count
}

// CodePointTake implements Data.String.CodePoints._take.
func CodePointTake(_ any, count int, s string) string {
	offset, valid := prim.CodePointBoundary(s, count)
	switch {
	case offset >= len(s):
		return s
	case valid:
		return s[:offset]
	}
	return validPrefix(s[:offset])
}

// CodePointAt0 implements Data.String.CodePoints._unsafeCodePointAt0.
func CodePointAt0(_ any, s string) int {
	if s == "" {
		panic("Data.String.CodePoints.unsafeCodePointAt0: empty string")
	}
	point, _ := prim.DecodeRune(s)
	return int(point)
}

// The functions above walk a string as JavaScript iterates one, by code
// point: prim.Characters reads each code point and each lone surrogate (the
// string is WTF-8), and each invalid byte as one U+FFFD, as converting it to
// code units would.

// validPrefix is a prefix that a code point walk cut off, with each invalid
// byte replaced by U+FFFD as building it from its code points would.
func validPrefix(prefix string) string {
	if prim.ValidString(prefix) {
		return prefix
	}
	out := []byte{}
	for _, point := range prim.Characters(prefix) {
		out = prim.AppendRune(out, point)
	}
	return string(out)
}

// SplitAt implements Data.String.CodeUnits.splitAt, returning the record fields
// `after` and `before`. The index is clamped like String.prototype.substring.
func SplitAt(index int, s string) (string, string) {
	split := prim.CodeUnitSplitAt(index, s)
	return split.After, split.Before
}

// SplitAtLast is SplitAt(prim.CodeUnitLength(s)-count, s), the split before the last count code
// units of s. Where the last count bytes of s are ASCII, they are those code units, and only they
// are read.
func SplitAtLast(count int, s string) (string, string) {
	if cut := len(s) - count; count >= 0 && cut >= 0 && len(prim.ASCIIText(s[cut:])) == count {
		return s[cut:], s[:cut]
	}
	return SplitAt(prim.CodeUnitLength(s)-count, s)
}
