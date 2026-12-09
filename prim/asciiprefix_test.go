package prim

import (
	"math/rand/v2"
	"strings"
	"testing"
)

// The kept ASCII prefixes answer for every string starting where the text
// they were learnt from starts. Each text below is ASCII up to a character
// that is not, placed around the bytes worth scanning, and is read together
// with its own prefixes, which share its start, in several orders and more
// than once, so that the prefixes are learnt, grown and evicted in between.

func asciiPrefixSamples() []string {
	samples := []string{}
	for _, asciiLength := range []int{0, 1, 15, 16, 17, 62, 63, 64, 65, 66, 100, 127, 128, 129, 255, 256, 257, 700, 1023, 1024, 1500} {
		ascii := strings.Repeat("(12+34)*5-", asciiLength/10+1)[:asciiLength]
		samples = append(samples, ascii)
		for _, wide := range []string{"é", "日", "\U0001F600", "\xff", "\xed\xa0\x80", "\xed\xb0\x80", "\xf0\x9f"} {
			samples = append(samples, ascii+wide+strings.Repeat("ab", 40))
		}
	}
	return samples
}

func TestCodeUnitReadsOfATextAndItsPrefixesAgreeWithTheWholeStringConversionInAnyOrder(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 8))
	for _, text := range asciiPrefixSamples() {
		views := []string{text, text[:len(text)/2], text[:len(text)*3/4], text}
		for round := range 3 {
			for _, s := range views {
				units := codeUnits(s)
				length := len(units)
				if got, want := ASCIIText(s), asciiOnly(s); got != want {
					t.Fatalf("ASCIIText(%q) = %q, want %q", s, got, want)
				}
				positions := random.Perm(length + 2)
				if round == 0 {
					for at := range positions {
						positions[at] = at
					}
				}
				for _, at := range positions {
					want := nothingChar
					if at < length {
						want = justChar(rune(units[at]))
						if got := CharAt(at, s); got != rune(units[at]) {
							t.Fatalf("CharAt(%d, %q) = %x, want %x", at, s, got, units[at])
						}
					}
					if got := maybeCharAt(at, s); got != want {
						t.Fatalf("CodeUnitCharAt(%d, %q) = %v, want %v", at, s, got, want)
					}
					if got, want := CodeUnitTake(at, s), referenceString(units[:min(at, length)]); got != want {
						t.Fatalf("CodeUnitTake(%d, %q) = %q, want %q", at, s, got, want)
					}
					if got, want := CodeUnitDrop(at, s), referenceString(units[min(at, length):]); got != want && ValidString(s) {
						t.Fatalf("CodeUnitDrop(%d, %q) = %q, want %q", at, s, got, want)
					}
					end := at + random.IntN(20)
					if got, want := CodeUnitSlice(at, end, s), wholeSlice(at, end, s); got != want {
						t.Fatalf("CodeUnitSlice(%d, %d, %q) = %q, want %q", at, end, s, got, want)
					}
				}
			}
		}
	}
}

func TestAsciiPrefixScanFindsAHighBitBeforeEveryLength(t *testing.T) {
	for length := 1; length <= 80; length++ {
		for _, text := range []string{strings.Repeat("a", length), strings.Repeat("a", length+8)} {
			if !asciiPrefixScan(text, length) {
				t.Fatalf("asciiPrefixScan(%q, %d) = false", text, length)
			}
			for at := range length {
				marked := text[:at] + "\x80" + text[at+1:]
				if asciiPrefixScan(marked, length) {
					t.Fatalf("asciiPrefixScan(%q, %d) misses the byte at %d", marked, length, at)
				}
			}
			if length < len(text) && !asciiPrefixScan(text[:length]+"\x80"+text[length+1:], length) {
				t.Fatalf("asciiPrefixScan(%d) looks past its length", length)
			}
		}
	}
}

func benchmarkCharAtSweep(b *testing.B, s string) {
	length := CodeUnitLength(s)
	sum := rune(0)
	for b.Loop() {
		for i := range length {
			c, _ := CodeUnitCharAt(i, s)
			sum += c
		}
	}
	b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(b.N*length), "ns/char")
	_ = sum
}

func BenchmarkCodeUnitCharAtSweepAscii30(b *testing.B) {
	benchmarkCharAtSweep(b, "(12+34)*5-(6*7+12)+(34+6)*3")
}

func BenchmarkCodeUnitCharAtSweepAscii800(b *testing.B) {
	benchmarkCharAtSweep(b, strings.Repeat("(12+34)*5-", 80))
}

func BenchmarkCodeUnitCharAtSweepUnicode800(b *testing.B) {
	benchmarkCharAtSweep(b, strings.Repeat("(12+34)*é-", 80))
}

func BenchmarkCodeUnitCharAtSweepLateUnicode800(b *testing.B) {
	benchmarkCharAtSweep(b, strings.Repeat("(12+34)*5-", 72)+strings.Repeat("(12+34)*é-", 8))
}

// Many distinct lines, each read once far into it: what is learnt about one
// line would never be used again.
func BenchmarkCodeUnitCharAtFarIntoManyLines(b *testing.B) {
	lines := make([]string, 4096)
	for at := range lines {
		lines[at] = strings.Repeat("field,", 30+at%20) + "end"
	}
	sum := rune(0)
	for b.Loop() {
		for _, line := range lines {
			c, _ := CodeUnitCharAt(100, line)
			sum += c
		}
	}
	_ = sum
}

func BenchmarkCodeUnitDropOfManyLines(b *testing.B) {
	lines := make([]string, 4096)
	for at := range lines {
		lines[at] = strings.Repeat("field,", 3+at%20) + "end"
	}
	total := 0
	for b.Loop() {
		for _, line := range lines {
			total += len(CodeUnitDrop(18, line))
		}
	}
	_ = total
}

func TestCodeUnitCharAtAgreesWithTheWholeStringConversionWhileOtherGoroutinesReadOtherTexts(t *testing.T) {
	samples := asciiPrefixSamples()
	failures := make(chan string, 8)
	done := make(chan struct{})
	for worker := range 8 {
		go func() {
			defer func() { done <- struct{}{} }()
			for round := range 20 {
				s := samples[(worker*7+round*13)%len(samples)]
				units := codeUnits(s)
				for at := range units {
					if got, found := CodeUnitCharAt(at, s); !found || got != rune(units[at]) {
						failures <- s
						return
					}
				}
			}
		}()
	}
	for range 8 {
		<-done
	}
	close(failures)
	for s := range failures {
		t.Errorf("CodeUnitCharAt disagrees on %q", s)
	}
}

func asciiOnly(s string) string {
	for _, c := range []byte(s) {
		if c >= 0x80 {
			return ""
		}
	}
	return s
}

// A loop over a text's code units views the text each time it starts, as a
// lexer's loop over one token does.
func BenchmarkASCIITextOfOneMediumTextAgain(b *testing.B) {
	text := strings.Repeat("(12+34)*5-", 80)
	total := 0
	for b.Loop() {
		total += len(ASCIIText(text))
	}
	_ = total
}
