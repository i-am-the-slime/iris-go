package prim

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// The code-unit operations walk only the prefix they need. Each is compared
// with the whole-string conversion it replaced, over strings mixing ASCII runs
// longer than a word, BMP and astral characters, U+FFFD (how a Go string holds
// a lone surrogate) and invalid UTF-8.

var codeUnitFragments = []string{
	"a", "o", " ", "abcdefghij", "oooooooooooo", "é", "日本", "\U0001F600", "\U00010000",
	"�", "\xff", "\xed\xa0\x80", "\xf0\x9f", "\x80", "\xed\xb0\x80", "\xed\xbf\xbf", "\xed\x9f\xbf",
}

// leadingSurrogate and trailingSurrogate are the fragments that a sample
// never holds next to each other, since together they spell U+10000.
const leadingSurrogate, trailingSurrogate = "\xed\xa0\x80", "\xed\xb0\x80"

func codeUnitSamples() []string {
	samples := []string{"", "plain ascii", "café → naïve", "a\U0001F600b\U0001F680", "\U0001F600", "é\U0001F600é"}
	random := rand.New(rand.NewPCG(1, 2))
	for range 400 {
		var builder strings.Builder
		previous := ""
		for range random.IntN(12) {
			fragment := codeUnitFragments[random.IntN(len(codeUnitFragments))]
			if previous == leadingSurrogate && (fragment == trailingSurrogate || fragment == "\xed\xbf\xbf") {
				continue
			}
			builder.WriteString(fragment)
			previous = fragment
		}
		samples = append(samples, builder.String())
	}
	return samples
}

var codeUnitPatterns = []string{"", "o", "oo", "a", "é", "日", "\U0001F600", "�", "\xff", "o\U0001F600", "ab", "\U0001F600a", "zz", "\xed\xa0\x80", "\xed\xb0\x80", "\xed\xa0\xbd", "\xed\xb8\x80a"}

func wholeIndexOf(pattern string, startAt int, s string) maybeInt {
	units := codeUnits(s)
	if startAt < 0 || int(startAt) > len(units) {
		return nothingInt
	}
	needle := codeUnits(pattern)
	for at := int(startAt); at+len(needle) <= len(units); at++ {
		if codeUnitsMatchAt(units, needle, at) {
			return justInt(int(at))
		}
	}
	return nothingInt
}

func wholeLastIndexOf(pattern string, startAt int, s string) maybeInt {
	units := codeUnits(s)
	return foundInt(lastIndexOfFrom(codeUnits(pattern), clampCodeUnit(int(startAt), len(units)), units))
}

func wholeSlice(begin int, end int, s string) string {
	units := codeUnits(s)
	from := sliceIndex(int(begin), len(units))
	to := sliceIndex(int(end), len(units))
	if from >= to {
		return ""
	}
	return referenceString(units[from:to])
}

func TestCodeUnitWalksAgreeWithTheWholeStringConversion(t *testing.T) {
	for _, s := range codeUnitSamples() {
		units := codeUnits(s)
		length := int(len(units))
		if got := CodeUnitLength(s); got != length {
			t.Errorf("CodeUnitLength(%q) = %d, want %d", s, got, len(units))
		}
		for limit := int(0); limit <= length+1; limit++ {
			if got := CodeUnitLengthUpTo(limit, s); got != min(length, limit) {
				t.Errorf("CodeUnitLengthUpTo(%d, %q) = %d", limit, s, got)
			}
			if limit < length {
				if got := CharAt(limit, s); got != rune(units[limit]) {
					t.Errorf("CharAt(%d, %q) = %x, want %x", limit, s, got, units[limit])
				}
			}
			if got, want := CodeUnitTake(limit, s), referenceString(units[:min(limit, length)]); got != want {
				t.Errorf("CodeUnitTake(%d, %q) = %q, want %q", limit, s, got, want)
			}
			if got, want := CodeUnitDrop(limit, s), referenceString(units[min(limit, length):]); got != want && ValidString(s) {
				t.Errorf("CodeUnitDrop(%d, %q) = %q, want %q", limit, s, got, want)
			}
		}
		wantChar := nothingChar
		if len(units) == 1 {
			wantChar = justChar(rune(units[0]))
		}
		if got := maybeToChar(s); got != wantChar {
			t.Errorf("CodeUnitToChar(%q) = %v, want %v", s, got, wantChar)
		}
		for stop := 0; stop <= len(units); stop++ {
			predicate := func(unit rune) bool { return unit != rune(units[min(stop, len(units)-1)]) || stop == len(units) }
			want := int(0)
			for want < length && predicate(rune(units[want])) {
				want++
			}
			if got := CodeUnitCountPrefix(predicate, s); got != want {
				t.Errorf("CodeUnitCountPrefix(stop %d, %q) = %d, want %d", stop, s, got, want)
			}
		}
		for i := int(-2); i <= length+2; i++ {
			want := nothingChar
			if i >= 0 && i < length {
				want = justChar(rune(units[i]))
			}
			if got := maybeCharAt(i, s); got != want {
				t.Errorf("CodeUnitCharAt(%d, %q) = %v, want %v", i, s, got, want)
			}
			for _, pattern := range codeUnitPatterns {
				if got, want := maybeIndexOfStartingAt(pattern, i, s), wholeIndexOf(pattern, i, s); got != want {
					t.Errorf("CodeUnitIndexOfStartingAt(%q, %d, %q) = %v, want %v", pattern, i, s, got, want)
				}
				if got, want := maybeLastIndexOfStartingAt(pattern, i, s), wholeLastIndexOf(pattern, i, s); got != want {
					t.Errorf("CodeUnitLastIndexOfStartingAt(%q, %d, %q) = %v, want %v", pattern, i, s, got, want)
				}
			}
			for j := int(-2); j <= length+2; j++ {
				if got, want := CodeUnitSlice(i, j, s), wholeSlice(i, j, s); got != want {
					t.Errorf("CodeUnitSlice(%d, %d, %q) = %q, want %q", i, j, s, got, want)
				}
			}
		}
		for _, pattern := range codeUnitPatterns {
			if got, want := maybeIndexOf(pattern, s), wholeIndexOf(pattern, 0, s); got != want {
				t.Errorf("CodeUnitIndexOf(%q, %q) = %v, want %v", pattern, s, got, want)
			}
			if got, want := CodeUnitContains(pattern, s), wholeIndexOf(pattern, 0, s) != nothingInt; got != want {
				t.Errorf("CodeUnitContains(%q, %q) = %v, want %v", pattern, s, got, want)
			}
			if got, want := maybeLastIndexOf(pattern, s), wholeLastIndexOf(pattern, length, s); got != want {
				t.Errorf("CodeUnitLastIndexOf(%q, %q) = %v, want %v", pattern, s, got, want)
			}
		}
	}
}

func TestEightBytesReadsAWordThatIsAllAsciiOnlyWithoutAHighBit(t *testing.T) {
	for at := range 8 {
		bytes := []byte("abcdefgh")
		if !allAscii(eightBytes(string(bytes), 0)) {
			t.Fatalf("eightBytes(abcdefgh) is not all ASCII")
		}
		bytes[at] = 0x80
		if allAscii(eightBytes(string(bytes), 0)) {
			t.Errorf("eightBytes(0x80 at %d) is all ASCII", at)
		}
	}
}

func TestShortASCIIFindsAHighBitAtEveryPositionOfEveryLength(t *testing.T) {
	for length := range 17 {
		ascii := strings.Repeat("a", length)
		if !shortASCII(ascii) {
			t.Errorf("shortASCII(%q) = false", ascii)
		}
		for at := range length {
			bytes := []byte(ascii)
			bytes[at] = 0x80
			if shortASCII(string(bytes)) {
				t.Errorf("shortASCII(0x80 at %d of %d) = true", at, length)
			}
		}
	}
}

func TestCodeUnitIndexOfAPlainPatternIsTheIndexInTheConvertedString(t *testing.T) {
	texts := []string{"", "xab", "é😀ab", "\xffab", "\xed\xa0\x80ab", "a\U0001F600b", "日本ab日", "\xffa\xfe"}
	patterns := []string{"ab", "b", "日", "😀", "é😀", "abc"}
	for _, s := range texts {
		for _, pattern := range patterns {
			if got, want := maybeIndexOf(pattern, s), wholeIndexOf(pattern, 0, s); got != want {
				t.Errorf("CodeUnitIndexOf(%q, %q) = %v, want %v", pattern, s, got, want)
			}
		}
	}
}

func BenchmarkCodeUnitLengthAscii(b *testing.B) {
	s := strings.Repeat("hello world ", 1000)
	for b.Loop() {
		CodeUnitLength(s)
	}
}

func BenchmarkCodeUnitCharAtAsciiEnd(b *testing.B) {
	s := strings.Repeat("hello world ", 1000)
	for b.Loop() {
		CharAt(int(len(s)-1), s)
	}
}

func BenchmarkCodeUnitLengthUnicode(b *testing.B) {
	s := strings.Repeat("日本語 テキスト \U0001F600 ", 500)
	for b.Loop() {
		CodeUnitLength(s)
	}
}

func TestCodeUnitIndexOfCountsTheTextBeforeALongSearch(t *testing.T) {
	texts := []string{}
	for _, wide := range []string{"é", "😀", "日"} {
		for _, at := range []int{0, 5, 63, 64, 65, 127, 128, 300, 2000} {
			for _, needleAt := range []int{1, 64, 70, 130, 1000, 2500} {
				text := strings.Repeat("a", 3000)
				text = text[:needleAt] + "needle" + text[needleAt:]
				texts = append(texts, text[:at]+wide+text[at:])
			}
		}
	}
	texts = append(texts,
		strings.Repeat("a", 5000)+"needle",
		strings.Repeat("dle needl", 300)+"needle",
		strings.Repeat("😀dle", 100)+strings.Repeat("a", 500)+"needle",
		strings.Repeat("a", 200)+"needl"+"é"+strings.Repeat("a", 200)+"needle",
	)
	for _, s := range texts {
		for _, pattern := range []string{"needle", "dle", "éa", "😀d"} {
			if got, want := maybeIndexOf(pattern, s), wholeIndexOf(pattern, 0, s); got != want {
				t.Errorf("CodeUnitIndexOf(%q, %.30q…) = %v, want %v", pattern, s, got, want)
			}
			for _, startAt := range []int{1, 70} {
				if got, want := maybeIndexOfStartingAt(pattern, startAt, s), wholeIndexOf(pattern, startAt, s); got != want {
					t.Errorf("CodeUnitIndexOfStartingAt(%q, %d, %.30q…) = %v, want %v", pattern, startAt, s, got, want)
				}
			}
		}
	}
}

// longCodeUnitSamples are texts long enough for the walks to mark them: one
// ASCII, one ASCII up to a single astral character, and mixtures with and
// without bytes that are not UTF-8.
func longCodeUnitSamples() []string {
	samples := []string{
		strings.Repeat("(define x 42) ", 400),
		strings.Repeat("(define x 42) ", 300) + "\U0001F600" + strings.Repeat("abc", 300),
	}
	random := rand.New(rand.NewPCG(3, 4))
	for _, fragments := range [][]string{codeUnitFragments[:8], codeUnitFragments} {
		for range 3 {
			var builder strings.Builder
			previous := ""
			for builder.Len() < 3000+random.IntN(3000) {
				fragment := fragments[random.IntN(len(fragments))]
				if previous == leadingSurrogate && (fragment == trailingSurrogate || fragment == "\xed\xbf\xbf") {
					continue
				}
				builder.WriteString(fragment)
				previous = fragment
			}
			samples = append(samples, builder.String())
		}
	}
	return samples
}

func TestCodeUnitWalksFarIntoALongTextAgreeWithTheWholeStringConversionInAnyOrder(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6))
	for _, s := range longCodeUnitSamples() {
		units := codeUnits(s)
		length := len(units)
		forward := make([]int, 0, length/7+1)
		for at := 0; at <= length; at += 7 {
			forward = append(forward, at)
		}
		backward := make([]int, len(forward))
		for index, at := range forward {
			backward[len(forward)-1-index] = at
		}
		shuffled := random.Perm(length + 1)[:400]
		for _, positions := range [][]int{forward, backward, shuffled} {
			for _, at := range positions {
				end := min(at+1+random.IntN(40), length)
				if got, want := CodeUnitSlice(at, end, s), wholeSlice(at, end, s); got != want {
					t.Fatalf("CodeUnitSlice(%d, %d) = %q, want %q", at, end, got, want)
				}
				if got, want := CodeUnitTake(at, s), referenceString(units[:at]); got != want {
					t.Fatalf("CodeUnitTake(%d) differs", at)
				}
				if got, want := CodeUnitDrop(at, s), referenceString(units[at:]); got != want && ValidString(s) {
					t.Fatalf("CodeUnitDrop(%d) differs", at)
				}
				want := nothingChar
				if at < length {
					want = justChar(rune(units[at]))
				}
				if got := maybeCharAt(at, s); got != want {
					t.Fatalf("CodeUnitCharAt(%d) = %v, want %v", at, got, want)
				}
				for _, pattern := range []string{"(", "é", "\U0001F600", "zz"} {
					if got, want := maybeIndexOfStartingAt(pattern, at, s), wholeIndexOf(pattern, at, s); got != want {
						t.Fatalf("CodeUnitIndexOfStartingAt(%q, %d) = %v, want %v", pattern, at, got, want)
					}
					if got, want := maybeLastIndexOfStartingAt(pattern, at, s), wholeLastIndexOf(pattern, at, s); got != want {
						t.Fatalf("CodeUnitLastIndexOfStartingAt(%q, %d) = %v, want %v", pattern, at, got, want)
					}
				}
				if got := CodeUnitLength(s[:len(s)-at%5]); got != len(codeUnits(s[:len(s)-at%5])) {
					t.Fatalf("CodeUnitLength of a prefix = %d", got)
				}
			}
		}
	}
}

func BenchmarkCodeUnitSliceOfTokensAcrossALongText(b *testing.B) {
	source := strings.Repeat("(define (square x) (* x x)) ", 70000) + "ü"
	length := CodeUnitLength(source)
	for b.Loop() {
		for at := 0; at+6 <= length; at += 4096 {
			_ = CodeUnitSlice(at, at+6, source)
		}
	}
}
