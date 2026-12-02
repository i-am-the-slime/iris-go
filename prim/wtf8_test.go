package prim

import (
	"reflect"
	"strings"
	"testing"
)

const (
	loneLeading  = "\xed\xa0\x80" // U+D800
	loneTrailing = "\xed\xb0\x80" // U+DC00
	pair         = "\U00010000"   // U+D800 U+DC00
)

func TestLoneSurrogatesRoundTripThroughChars(t *testing.T) {
	if got := CharSingleton(0xD800); got != loneLeading {
		t.Errorf("CharSingleton(0xD800) = %q", got)
	}
	if got := StringToCharArray("a" + loneTrailing + "z"); !reflect.DeepEqual(got, []rune{'a', 0xDC00, 'z'}) {
		t.Errorf("StringToCharArray = %x", got)
	}
	if got := CharArrayToString([]rune{0xD800, 0xDC00}); got != pair {
		t.Errorf("CharArrayToString(D800 DC00) = %q, want the pair", got)
	}
	if got := CharArrayToString([]rune{0xDC00, 0xD800}); got != loneTrailing+loneLeading {
		t.Errorf("CharArrayToString(DC00 D800) = %q", got)
	}
	if got := CodePointsFromArray(nil, []int{0xD800, 0xDC00}); got != pair {
		t.Errorf("CodePointsFromArray(D800 DC00) = %q, want the pair", got)
	}
	if got := CodeUnitLength("a" + loneTrailing + "z"); got != 3 {
		t.Errorf("CodeUnitLength = %d", got)
	}
	if got := CodePointArray(nil, nil, "a"+loneTrailing+loneLeading+"\U00016805"); !reflect.DeepEqual(got, []int{'a', 0xDC00, 0xD800, 0x16805}) {
		t.Errorf("CodePointArray = %x", got)
	}
}

func TestAppendingTheHalvesOfAPairFormsThePair(t *testing.T) {
	take, drop := CodeUnitTake(1, pair), CodeUnitDrop(1, pair)
	if take != loneLeading || drop != loneTrailing {
		t.Fatalf("split = %q %q", take, drop)
	}
	if got := Append(take, drop); got != pair {
		t.Errorf("Append = %q", got)
	}
	if got := Concat("a", take, "", drop, "b"); got != "a"+pair+"b" {
		t.Errorf("Concat = %q", got)
	}
	if got := Concat("a", take, "b", drop); got != "a"+loneLeading+"b"+loneTrailing {
		t.Errorf("Concat apart = %q", got)
	}
	if got := string(AppendString([]byte(take), drop+"!")); got != pair+"!" {
		t.Errorf("AppendString = %q", got)
	}
	if got := StringJoinWith("", []string{take, drop}); got != pair {
		t.Errorf("joinWith \"\" = %q", got)
	}
	if got := StringJoinWith("", []string{"a", take, "", drop, "b"}); got != "a"+pair+"b" {
		t.Errorf("joinWith \"\" across an empty part = %q", got)
	}
	if got := StringJoinWith("", []string{"a", "", "bc"}); got != "abc" {
		t.Errorf("joinWith \"\" of plain parts = %q", got)
	}
	if got := StringJoinWith(loneTrailing, []string{"x", take}); got != "x"+loneTrailing+loneLeading {
		t.Errorf("joinWith trailing = %q", got)
	}
	if got := StringJoinWith(loneLeading, []string{"x", drop}); got != "x"+pair {
		t.Errorf("joinWith leading = %q", got)
	}
	if got := StringJoinWith(",", []string{take, drop, take}); got != take+","+drop+","+take {
		t.Errorf("joinWith keeps halves apart around a plain separator = %q", got)
	}
	if got := StringJoinWith(loneTrailing, []string{take}); got != take {
		t.Errorf("joinWith one part = %q", got)
	}
	if got := StringReplaceAll("x", "", take+"x"+drop); got != pair {
		t.Errorf("replaceAll removing what parts a pair = %q", got)
	}
	if got := StringReplace("x", take, "x"+drop); got != pair {
		t.Errorf("replace = %q", got)
	}
}

func TestLoneSurrogatePatternsMatchHalvesOfPairs(t *testing.T) {
	if got := StringSplit(loneLeading, "a"+pair+"b"); !reflect.DeepEqual(got, []string{"a", loneTrailing + "b"}) {
		t.Errorf("split = %q", got)
	}
	if got := StringSplit("", pair); !reflect.DeepEqual(got, []string{loneLeading, loneTrailing}) {
		t.Errorf("split \"\" = %q", got)
	}
	if got := StringReplace(loneTrailing, "-", pair); got != loneLeading+"-" {
		t.Errorf("replace = %q", got)
	}
	if got := StringReplaceAll("", "-", pair); got != "-"+loneLeading+"-"+loneTrailing+"-" {
		t.Errorf("replaceAll \"\" = %q", got)
	}
	if got := maybeIndexOf(loneTrailing, "a"+pair); got != justInt(2) {
		t.Errorf("indexOf = %v", got)
	}
	if got := maybeLastIndexOf(loneLeading, pair+pair); got != justInt(2) {
		t.Errorf("lastIndexOf = %v", got)
	}
}

func TestCompareStringOrdersLoneSurrogatesByCodeUnit(t *testing.T) {
	cases := []struct {
		x, y string
		want int
	}{
		{loneLeading, pair, -1},
		{pair, loneLeading, 1},
		{loneLeading + "a", pair, -1},
		{loneLeading + "￿", pair, 1},
		{loneTrailing, "", -1},
		{loneTrailing, "퟿", 1},
		{loneTrailing, pair, 1},
		{loneLeading, loneLeading, 0},
	}
	for _, c := range cases {
		if got := CompareString(c.x, c.y); got != c.want {
			t.Errorf("CompareString(%q, %q) = %d, want %d", c.x, c.y, got, c.want)
		}
	}
}

func TestTextLeavesWithLoneSurrogatesAsReplacementCharacters(t *testing.T) {
	if got := ToUTF8("a" + loneLeading + "z" + pair + loneTrailing); got != "a�z"+pair+"�" {
		t.Errorf("ToUTF8 = %q", got)
	}
	if got := ToUTF8("퟿ plain"); got != "퟿ plain" {
		t.Errorf("ToUTF8 of U+D7FF = %q", got)
	}
}

func TestIsASCIIFindsAHighBitAtEveryPosition(t *testing.T) {
	for length := range 40 {
		ascii := strings.Repeat("a", length)
		if !IsASCII(ascii) {
			t.Errorf("IsASCII(%q) = false", ascii)
		}
		for at := range length {
			bytes := []byte(ascii)
			bytes[at] = 0xC3
			if IsASCII(string(bytes)) {
				t.Errorf("IsASCII(0xC3 at %d of %d) = true", at, length)
			}
		}
	}
}

func TestSumCodePointsAddsWhatDecodeRuneReads(t *testing.T) {
	texts := []string{
		"",
		"abc",
		"é",
		"a😀",
		"\xff7",
		"HelloWorld_PureScript2026 HelloWorld_PureScript2026 ",
		strings.Repeat("a😀é", 9) + "z",
		"ascii run of sixteen" + loneLeading + "é" + loneTrailing + pair + "\xff\xc3",
		strings.Repeat("\x7f", 40),
	}
	for _, text := range texts {
		want := 7
		for _, r := range Characters(text) {
			want += int(r)
		}
		if got := SumCodePoints(text, 7); got != want {
			t.Errorf("SumCodePoints(%q, 7) = %d, want %d", text, got, want)
		}
	}
}

func TestSumJoinedCodePointsAddsWhatTheJoinHolds(t *testing.T) {
	joins := [][]string{{}, {"ab", "ab"}, {"", "é😀", "z"}, {"a" + loneLeading, loneTrailing + "b"}, {loneTrailing, "x"}}
	for _, parts := range joins {
		if got, want := SumJoinedCodePoints(parts, 4), SumCodePoints(Concat(parts...), 4); got != want {
			t.Errorf("SumJoinedCodePoints(%q) = %d, want %d", parts, got, want)
		}
	}
}

func TestSumCodePointPrefixAddsWhatTheTakenPrefixHolds(t *testing.T) {
	texts := []string{"", "abc", strings.Repeat("a😀é", 20), "plain ascii that runs on for a while" + loneLeading + "\xff\xc3é", strings.Repeat("x", 40)}
	for _, text := range texts {
		for _, count := range []int{-1, 0, 1, 2, 7, 8, 9, 16, 17, 33, 1000} {
			taken := text
			points := 0
			for offset := range Characters(text) {
				if points == count {
					taken = text[:offset]
					break
				}
				points++
			}
			if count <= 0 {
				taken = ""
			}
			want := SumCodePoints(taken, 2)
			if got := SumCodePointPrefix(count, text, 2); got != want {
				t.Errorf("SumCodePointPrefix(%d, %q) = %d, want %d", count, text, got, want)
			}
		}
	}
}

func TestTheStringOfAnASCIICharacterHoldsItAloneWithoutAllocating(t *testing.T) {
	for code := rune(0); code < 0x80; code++ {
		if got := RuneString(code); got != string(code) || len(got) != 1 {
			t.Fatalf("RuneString(%d) = %q", code, got)
		}
	}
	if got := RuneString('é'); got != "é" {
		t.Fatalf("RuneString('é') = %q", got)
	}
	if got := RuneString(0xD800); got != loneLeading {
		t.Fatalf("RuneString(0xD800) = %q", got)
	}
	allocations := testing.AllocsPerRun(100, func() { _ = CharSingleton(',') })
	if allocations != 0 {
		t.Fatalf("%v allocations for an ASCII character's string", allocations)
	}
}
