package direct

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/i-am-the-slime/iris-go/prim"
)

// The code point operations walk only the prefix they need. Each is compared
// with the whole-string conversion it replaced, over strings mixing ASCII,
// BMP and astral characters, U+FFFD, lone surrogates (WTF-8, ED A0..BF xx)
// and invalid UTF-8.

// wtf8Units reads s a byte pattern at a time: UTF-8, ED A0..BF 80..BF for a
// lone surrogate, and each other invalid byte as one U+FFFD.
func wtf8Units(s string) []uint16 {
	units := []uint16{}
	for offset := 0; offset < len(s); {
		if len(s)-offset >= 3 && s[offset] == 0xED && s[offset+1] >= 0xA0 && s[offset+2] >= 0x80 && s[offset+2] <= 0xBF {
			units = append(units, uint16(0xD800+rune(s[offset+1]-0xA0)<<6+rune(s[offset+2]-0x80)))
			offset += 3
			continue
		}
		r, size := utf8.DecodeRuneInString(s[offset:])
		units = utf16.AppendRune(units, r)
		offset += size
	}
	return units
}

func wtf8String(points []int) string {
	out := []byte{}
	for _, point := range points {
		if utf16.IsSurrogate(rune(point)) {
			out = append(out, 0xED, byte(0xA0+(point-0xD800)>>6), byte(0x80+point&0x3F))
			continue
		}
		out = utf8.AppendRune(out, rune(point))
	}
	return string(out)
}

func wholeCodePoints(s string) []int {
	units := wtf8Units(s)
	points := make([]int, 0, len(units))
	for index := 0; index < len(units); index++ {
		unit := units[index]
		if utf16.IsSurrogate(rune(unit)) && index+1 < len(units) {
			if pair := utf16.DecodeRune(rune(unit), rune(units[index+1])); pair != 0xFFFD {
				points = append(points, int(pair))
				index++
				continue
			}
		}
		points = append(points, int(unit))
	}
	return points
}

func wholeTake(count int, s string) string {
	points := wholeCodePoints(s)
	count = max(count, 0)
	if int(count) >= len(points) {
		return s
	}
	return wtf8String(points[:count])
}

func codePointSamples() []string {
	fragments := []string{"a", " ", "abcdefghij", "é", "日本", "\U0001F600", "\U00010000", "�", "\xff", "\xed\xa0\x80", "\xf0\x9f", "\x80", "\xed\xb0\x80", "\xc3", "\xc0\x80", "\xc2\xc2", "ü", "abcdefghijklmnopq"}
	samples := []string{"", "a\U0001F600b", "\U0001F600"}
	random := rand.New(rand.NewPCG(3, 4))
	for range 400 {
		var builder strings.Builder
		previous := ""
		for range random.IntN(10) {
			fragment := fragments[random.IntN(len(fragments))]
			// A leading surrogate before a trailing one would spell U+10000.
			if previous == "\xed\xa0\x80" && fragment == "\xed\xb0\x80" {
				continue
			}
			builder.WriteString(fragment)
			previous = fragment
		}
		samples = append(samples, builder.String())
	}
	return samples
}

type maybePoint struct {
	just  bool
	value int
}

func foundPoint(point int, found bool) maybePoint {
	if !found {
		return maybePoint{}
	}
	return maybePoint{just: true, value: point}
}

func TestCodePointWalksAgreeWithTheWholeStringConversion(t *testing.T) {
	for _, s := range codePointSamples() {
		points := wholeCodePoints(s)
		if got := ToCodePointArray(nil, nil, s); !slices.Equal(got, points) {
			t.Errorf("ToCodePointArray(%q) = %x, want %x", s, got, points)
		}
		if got := CodePointLength(s); got != int(len(points)) {
			t.Errorf("CodePointLength(%q) = %d, want %d", s, got, len(points))
		}
		if len(points) > 0 {
			if got := CodePointAt0(nil, s); got != points[0] {
				t.Errorf("CodePointAt0(%q) = %x, want %x", s, got, points[0])
			}
		}
		for index := int(-2); index <= int(len(points))+2; index++ {
			if got := CodePointLengthUpTo(index, s); got != max(0, min(index, int(len(points)))) {
				t.Errorf("CodePointLengthUpTo(%d, %q) = %d", index, s, got)
			}
			want := maybePoint{}
			if index >= 0 && int(index) < len(points) {
				want = maybePoint{just: true, value: points[index]}
			}
			if got := foundPoint(CodePointAt(nil, nil, index, s)); got != want {
				t.Errorf("CodePointAt(%d, %q) = %v, want %v", index, s, got, want)
			}
			if got, want := CodePointTake(nil, index, s), wholeTake(index, s); got != want {
				t.Errorf("CodePointTake(%d, %q) = %q, want %q", index, s, got, want)
			}
		}
		for stop := range len(points) + 1 {
			predicate := func(point int) bool { return stop == len(points) || point != points[stop] }
			want := int(0)
			for int(want) < len(points) && predicate(points[want]) {
				want++
			}
			if got := CodePointCountPrefix(nil, nil, predicate, s); got != want {
				t.Errorf("CodePointCountPrefix(stop %d, %q) = %d, want %d", stop, s, got, want)
			}
		}
	}
}

func TestSummedCodePointArraysAddWhatTheirTextHolds(t *testing.T) {
	arrays := [][]int{{}, {97, 0x1F600, 0xE9}, {0xD83D, 0xDE00, 65}, {0xDC00}, {-1, 66}, {0x110000}, {0x10FFFF, 0xE000, 0xD7FF}}
	for _, points := range arrays {
		if got, want := SumCodePointArray(points, 5), prim.SumCodePoints(CodePointsFromArray(nil, points), 5); got != want {
			t.Errorf("SumCodePointArray(%x) = %d, want %d", points, got, want)
		}
	}
}

func TestSplitAtLastIsTheSplitBeforeTheLastCodeUnits(t *testing.T) {
	samples := []string{"", "a", "12ms", "ms", "é1ms", "1msé", "\U0001F600ms", "ms\U0001F600", "\xed\xa0\x80ms", "ms\xed\xb0\x80"}
	for _, s := range samples {
		for count := -1; count <= len(s)+2; count++ {
			after, before := SplitAtLast(count, s)
			wantAfter, wantBefore := SplitAt(prim.CodeUnitLength(s)-count, s)
			if after != wantAfter || before != wantBefore {
				t.Errorf("SplitAtLast(%d, %q) = %q, %q, want %q, %q", count, s, after, before, wantAfter, wantBefore)
			}
		}
	}
}

func TestSummedLongCodePointArraysAddWhatTheirTextHolds(t *testing.T) {
	edges := []int{0, 0x7F, 0xD7FF, 0xE000, 0xFFFF, 0x10000, 0x10FFFF}
	outsiders := []int{0xD800, 0xDBFF, 0xDC00, 0xDFFF, 0x110000, -1, -0xD800}
	for _, length := range []int{4, 5, 7, 8, 33} {
		valid := make([]int, length)
		for at := range valid {
			valid[at] = edges[at%len(edges)]
		}
		arrays := [][]int{valid}
		for _, outsider := range outsiders {
			for _, at := range []int{0, 1, 2, 3, length - 1} {
				points := append([]int{}, valid...)
				points[at] = outsider
				arrays = append(arrays, points)
			}
		}
		for _, points := range arrays {
			if got, want := SumCodePointArray(points, 5), prim.SumCodePoints(CodePointsFromArray(nil, points), 5); got != want {
				t.Errorf("SumCodePointArray(%x) = %d, want %d", points, got, want)
			}
		}
	}
}
