package regex

import (
	"math/rand/v2"
	"reflect"
	"regexp"
	"regexp/syntax"
	"strings"
	"testing"
)

// foldingText is randomText with characters that fold to ASCII ones (the
// Kelvin sign, the long s), a capital é, a byte that is not UTF-8, and a lone
// surrogate as iris-go strings carry it.
func foldingText(random *rand.Rand, length int) string {
	alphabet := []string{"a", "b", "k", "s", "K", "S", "\u212a", "\u017f", "é", "É", "😀", " ", "\n", "_", "1", "\xff", "\xed\xa0\x80", "ab"}
	var text strings.Builder
	for text.Len() < length {
		text.WriteString(alphabet[random.IntN(len(alphabet))])
	}
	return text.String()
}

func foldingPattern(random *rand.Rand, depth int) string {
	atoms := []string{"a", "k", "s", "é", "😀", `\w`, `\W`, `\b`, `\B`, "^", "$", ".", `[^a]`, `[a-zé]`, `\pL`, `[\x{80}-\x{10FFFF}]`, `(?i:k)`, `(?i:s)`, `(?i:é)`, `\s`}
	if depth <= 0 {
		return atoms[random.IntN(len(atoms))]
	}
	switch random.IntN(6) {
	case 0:
		return foldingPattern(random, depth-1) + foldingPattern(random, depth-1)
	case 1:
		return "(" + foldingPattern(random, depth-1) + "|" + foldingPattern(random, depth-1) + ")"
	case 2:
		return "(?:" + foldingPattern(random, depth-1) + ")*"
	case 3:
		return "(" + foldingPattern(random, depth-1) + ")+?"
	case 4:
		return "(?:" + foldingPattern(random, depth-1) + ")?"
	default:
		return foldingPattern(random, depth-1) + foldingPattern(random, depth-1) + foldingPattern(random, depth-1)
	}
}

func TestTheDFAsFindWhatRegexpFindsWithAssertionsCaseFoldingAndCharactersBeyondASCII(t *testing.T) {
	random := rand.New(rand.NewPCG(19, 23))
	withDFAs := 0
	for range 6000 {
		pattern := foldingPattern(random, 1+random.IntN(3))
		switch random.IntN(4) {
		case 0:
			pattern = "(?i)" + pattern
		case 1:
			pattern = "(?m)" + pattern
		}
		if _, err := regexp.Compile(pattern); err != nil {
			continue
		}
		text := foldingText(random, random.IntN(200))
		agree(t, pattern, text)
		program, backtracker := newProgram(regexp.MustCompile(pattern), pattern), newProgram(regexp.MustCompile(pattern), pattern)
		if program == nil || program.forward == nil {
			continue
		}
		withDFAs++
		backtracker.forward, backtracker.backward = nil, nil
		if got, want := program.FindAllStringSubmatchIndex(text, -1), backtracker.FindAllStringSubmatchIndex(text, -1); !reflect.DeepEqual(got, want) {
			t.Fatalf("FindAllStringSubmatchIndex(%q, %q) = %v, the backtracker finds %v", pattern, text, got, want)
		}
		withWords, wordsBacktracker := newProgramWithWords(regexp.MustCompile(pattern), pattern, true), newProgramWithWords(regexp.MustCompile(pattern), pattern, true)
		wordsBacktracker.forward, wordsBacktracker.backward = nil, nil
		if got, want := withWords.FindAllStringSubmatchIndex(text, -1), wordsBacktracker.FindAllStringSubmatchIndex(text, -1); !reflect.DeepEqual(got, want) {
			t.Fatalf("FindAllStringSubmatchIndex(%q, %q) with the long s and the Kelvin sign for word characters = %v, the backtracker finds %v", pattern, text, got, want)
		}
	}
	if withDFAs < 5000 {
		t.Fatalf("only %d of the patterns have dfas", withDFAs)
	}
}

func TestTheDFAsDecideWordBoundariesLinesAndTextBeyondASCII(t *testing.T) {
	patterns := []string{
		`\b[a-z][A-Za-z0-9_']*\b`, `\bé`, `é\b`, `(?i)k\b`, `\B\w+`, `(?m)^\w+$`, `$`, `^`, `\b`, `\B`,
		`(\w+)\s*::\s*(\w+)\b`, `(?i)\bstraße\b`, `\pL+\b`, `(?m)(\w)$`, `(a|ab)(c|bcd)\b(d*)`,
	}
	random := rand.New(rand.NewPCG(29, 31))
	texts := []string{
		"", "é", "aé", "éa", "a😀b\nk\u212a\u017f", "straße Straße STRASSE",
		strings.Repeat("foo :: Int -- ∀ a → b\n", 50),
		foldingText(random, 3000),
	}
	for _, pattern := range patterns {
		standard := regexp.MustCompile(pattern)
		program := newProgram(standard, pattern)
		if program.forward == nil || (program.condition&syntax.EmptyBeginText == 0 && program.backward == nil) {
			t.Fatalf("%q has no dfas", pattern)
		}
		for _, text := range texts {
			agree(t, pattern, text)
			if strings.Contains(text, "\xff") || strings.Contains(text, "\xed") {
				continue
			}
			for _, caps := range []int{0, 2, program.numberOfCaps} {
				if _, decided := program.searchByDFA(text, 0, caps, nil); !decided {
					t.Errorf("searchByDFA(%q, %q, %d) left the search to the backtracker", pattern, text, caps)
				}
			}
		}
	}
}

func TestALongTextBeyondASCIIIsSearchedByTheDFAsAndFindsWhatRegexpFinds(t *testing.T) {
	random := rand.New(rand.NewPCG(37, 41))
	text := foldingText(random, 1_000_000)
	for _, pattern := range []string{`\b[a-z][a-z0-9_]*\b`, `(\w+)\s+(\w+)\b`, `(?i)\bk\w*`, `(?m)^\S+$`, `\B😀+`} {
		standard := regexp.MustCompile(pattern)
		program := newProgram(standard, pattern)
		if got, want := program.FindAllStringSubmatchIndex(text, -1), standard.FindAllStringSubmatchIndex(text, -1); !reflect.DeepEqual(got, want) {
			t.Fatalf("FindAllStringSubmatchIndex(%q) differs from regexp's on a long text: %d matches, want %d", pattern, len(got), len(want))
		}
	}
}
