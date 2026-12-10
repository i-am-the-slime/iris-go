package regex

import (
	"math/rand/v2"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// randomPattern is a pattern of literals, classes, assertions, groups,
// alternatives and repetitions, over the characters randomText uses.
func randomPattern(random *rand.Rand, depth int) string {
	atoms := []string{"a", "b", "é", "😀", "x", ".", `\w`, `\s`, `[a-c]`, `[^a]`, `\d`, `\b`, `\B`, "^", "$", "(?:)", " "}
	if depth <= 0 {
		return atoms[random.IntN(len(atoms))]
	}
	switch random.IntN(7) {
	case 0:
		return randomPattern(random, depth-1) + randomPattern(random, depth-1)
	case 1:
		return "(" + randomPattern(random, depth-1) + "|" + randomPattern(random, depth-1) + ")"
	case 2:
		return "(?:" + randomPattern(random, depth-1) + ")*"
	case 3:
		return "(" + randomPattern(random, depth-1) + ")+"
	case 4:
		return "(?:" + randomPattern(random, depth-1) + ")?"
	case 5:
		return "(" + randomPattern(random, depth-1) + "){1,3}"
	default:
		return randomPattern(random, depth-1) + randomPattern(random, depth-1) + randomPattern(random, depth-1)
	}
}

func randomText(random *rand.Rand, length int) string {
	alphabet := []string{"a", "a", "b", "x", " ", "1", "é", "😀", "\n", "ab", "aab"}
	var text strings.Builder
	for text.Len() < length {
		text.WriteString(alphabet[random.IntN(len(alphabet))])
	}
	return text.String()
}

func agree(t *testing.T, pattern string, text string) {
	t.Helper()
	standard := regexp.MustCompile(pattern)
	program := newProgram(standard, pattern)
	if program == nil {
		return
	}
	check := func(name string, got any, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s(%q, %q) = %v, want %v", name, pattern, text, got, want)
		}
	}
	check("MatchString", program.MatchString(text), standard.MatchString(text))
	check("FindStringSubmatchIndex", program.FindStringSubmatchIndex(text), standard.FindStringSubmatchIndex(text))
	check("FindAllStringIndex", program.FindAllStringIndex(text, -1), standard.FindAllStringIndex(text, -1))
	check("FindAllStringSubmatchIndex", program.FindAllStringSubmatchIndex(text, -1), standard.FindAllStringSubmatchIndex(text, -1))
}

// withVisitedBits runs the test with windows of so few positions that a
// search of a short text moves its window, and a long try overflows it.
func withVisitedBits(t *testing.T, bits int) {
	before := maxVisitedBits
	maxVisitedBits = bits
	t.Cleanup(func() { maxVisitedBits = before })
}

func TestASmallWindowFindsWhatRegexpFindsOnRandomPatternsAndTexts(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 11))
	for _, bits := range []int{64, 400, 3000} {
		t.Run("", func(t *testing.T) {
			withVisitedBits(t, bits)
			for range 3000 {
				pattern := randomPattern(random, 1+random.IntN(3))
				if random.IntN(4) == 0 {
					pattern = "(?m)" + pattern
				}
				if _, err := regexp.Compile(pattern); err != nil {
					continue
				}
				agree(t, pattern, randomText(random, random.IntN(300)))
			}
		})
	}
}

func TestASmallWindowFindsWhatRegexpFindsWhereBacktrackingRunsFar(t *testing.T) {
	patterns := []string{
		`(a|aa)*b`, `(a*)*b`, `(x+x+)+y`, `(a|b|ab)*c`, `\b\w+\b`, `(\w+)\s*::\s*(\w+)`,
		`\s+`, `[^\n]*\n`, `a.*b`, `(?s)a.*b`, `(a+)+$`, `^(\w+\s?)*$`, `(é|😀)+x`,
	}
	random := rand.New(rand.NewPCG(3, 5))
	texts := []string{
		strings.Repeat("a", 500) + "b",
		strings.Repeat("a", 500),
		strings.Repeat("x", 300) + "y",
		strings.Repeat("ab", 300) + "c" + strings.Repeat("ab", 50),
		strings.Repeat("foo :: Int\n", 60),
		randomText(random, 2000),
		randomText(random, 2000) + strings.Repeat("a", 700) + "b",
	}
	for _, bits := range []int{128, 1000, 10_000} {
		t.Run("", func(t *testing.T) {
			withVisitedBits(t, bits)
			for _, pattern := range patterns {
				for _, text := range texts {
					agree(t, pattern, text)
				}
			}
		})
	}
}

func TestALongTextIsSearchedByTheProgramAndFindsWhatRegexpFinds(t *testing.T) {
	random := rand.New(rand.NewPCG(13, 17))
	text := randomText(random, 2_000_000)
	for _, pattern := range []string{`\b[a-z][a-z0-9_]*\b`, `(\w+)\s+(\w+)`, `\s+`, `é+😀`, `(a|aa)*b`} {
		standard := regexp.MustCompile(pattern)
		program := newProgram(standard, pattern)
		if got, want := program.FindAllStringSubmatchIndex(text, -1), standard.FindAllStringSubmatchIndex(text, -1); !reflect.DeepEqual(got, want) {
			t.Fatalf("FindAllStringSubmatchIndex(%q) differs from regexp's on a long text: %d matches, want %d", pattern, len(got), len(want))
		}
	}
}
