package prim

import (
	"strings"
	"testing"
)

// The expectations are Bun 1.2.21's toUpperCase and toLowerCase.
func TestCaseMappingsAreJavaScriptsFullMappings(t *testing.T) {
	cases := []struct{ s, upper, lower string }{
		{"straße", "STRASSE", "straße"},
		{"ﬁ ŉ ǰ ΐ", "FI ʼN J\u030c \u0399\u0308\u0301", "ﬁ ŉ ǰ ΐ"},
		{"ᾳ ᾈ", "ΑΙ ἈΙ", "ᾳ ᾀ"},
		{"İstanbul", "İSTANBUL", "i̇stanbul"},
		{"ΟΔΟΣ ΣΟΦΟΣ.", "ΟΔΟΣ ΣΟΦΟΣ.", "οδος σοφος."},
		{"ΑΣΑ Σ ΑΣ́", "ΑΣΑ Σ ΑΣ́", "ασα σ ας́"},
		{"a" + loneLeading + "Σ", "A" + loneLeading + "Σ", "a" + loneLeading + "σ"},
		{"Plain ASCII", "PLAIN ASCII", "plain ascii"},
	}
	for _, c := range cases {
		if got := StringToUpper(c.s); got != c.upper {
			t.Errorf("toUpper(%q) = %q, want %q", c.s, got, c.upper)
		}
		if got := StringToLower(c.s); got != c.lower {
			t.Errorf("toLower(%q) = %q, want %q", c.s, got, c.lower)
		}
	}
}

func TestCaseMappedAndShownSumsAddWhatTheirTextHolds(t *testing.T) {
	texts := []string{"", "HelloWorld_PureScript2026 ", strings.Repeat("line\"a\\b\tc\n123456789", 5), "\x07\x7f\x1f9\x00x", "MiXeD ÀÉ ß", "Ünïcödé\t\"" + loneLeading, strings.Repeat("ABCdefGHIjkl", 9)}
	for _, text := range texts {
		if got, want := SumLoweredCodePoints(text, 3), SumCodePoints(StringToLower(text), 3); got != want {
			t.Errorf("SumLoweredCodePoints(%q) = %d, want %d", text, got, want)
		}
		if got, want := SumUpperedCodePoints(text, 3), SumCodePoints(StringToUpper(text), 3); got != want {
			t.Errorf("SumUpperedCodePoints(%q) = %d, want %d", text, got, want)
		}
		if got, want := SumShownCodePoints(text, 3), SumCodePoints(ShowString(text), 3); got != want {
			t.Errorf("SumShownCodePoints(%q) = %d, want %d", text, got, want)
		}
	}
}

func TestCaseMappedSumsAddWhatLongTextHolds(t *testing.T) {
	characterSum := func(text string) int {
		total := 3
		for _, r := range Characters(text) {
			total += int(r)
		}
		return total
	}
	edges := "@AZ[`az{\x7f\x00 Hello_World_2026"
	texts := []string{}
	for _, length := range []int{31, 32, 33, 64, 100, 4064, 4100, 9000} {
		ascii := strings.Repeat(edges, length/len(edges)+1)[:length]
		texts = append(texts, ascii)
		for _, at := range []int{0, 31, 32, 63, length / 2, length - 1} {
			if at < length {
				texts = append(texts, ascii[:at]+"É"+ascii[at:], ascii[:at]+"😀"+ascii[at:])
			}
		}
	}
	for _, text := range texts {
		if got, want := SumLoweredCodePoints(text, 3), characterSum(StringToLower(text)); got != want {
			t.Errorf("SumLoweredCodePoints(%d bytes) = %d, want %d", len(text), got, want)
		}
		if got, want := SumUpperedCodePoints(text, 3), characterSum(StringToUpper(text)); got != want {
			t.Errorf("SumUpperedCodePoints(%d bytes) = %d, want %d", len(text), got, want)
		}
		if got, want := SumCodePoints(text, 3), characterSum(text); got != want {
			t.Errorf("SumCodePoints(%d bytes) = %d, want %d", len(text), got, want)
		}
		if got, want := SumShownCodePoints(text, 3), characterSum(ShowString(text)); got != want {
			t.Errorf("SumShownCodePoints(%d bytes) = %d, want %d", len(text), got, want)
		}
	}
}
