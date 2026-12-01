package regex

import (
	"math/rand/v2"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

func TestProgramFindsWhatRegexpFinds(t *testing.T) {
	patterns := []string{
		`^([a-zA-Z_][a-zA-Z0-9_]*|[0-9]+|[+*/=()-]+|[ \t\n]+)`,
		`([a-z]+)_([0-9]+)`,
		`(?i)k[a-z]*`,
		`\bab\b`,
		`a*`,
		`x*|b`,
		`(a|ab)(c|bcd)(d*)`,
		`(?m)^\w+$`,
		`(?s)é.😀`,
		`[^a]+`,
		`(a)|(b)`,
		`$`,
		`(?:)`,
		`\Bb`,
		`[\x{80}-\x{10FFFF}]+`,
		`(?U)a+?b`,
	}
	texts := []string{
		"",
		"let value42 = (alpha + beta9) * 123 - gamma\n",
		"user_12 sent msg_7 with code_499",
		"Kelvin K kit ab abab ab",
		"aaab xbx abcd abcdd",
		"line one\nline_two\n\nthree",
		"é😀😀 éx😀 a\xffé\xe2\x82b",
		strings.Repeat("ab_1 ", 40),
	}
	for _, pattern := range patterns {
		standard := regexp.MustCompile(pattern)
		program := newProgram(standard, pattern)
		if program == nil {
			t.Fatalf("newProgram(%q) declined", pattern)
		}
		for _, text := range texts {
			check := func(name string, got any, want any) {
				if !reflect.DeepEqual(got, want) {
					t.Errorf("%s(%q, %q) = %v, want %v", name, pattern, text, got, want)
				}
			}
			check("MatchString", program.MatchString(text), standard.MatchString(text))
			check("FindStringSubmatchIndex", program.FindStringSubmatchIndex(text), standard.FindStringSubmatchIndex(text))
			check("FindAllStringIndex", program.FindAllStringIndex(text, -1), standard.FindAllStringIndex(text, -1))
			check("FindAllStringSubmatchIndex", program.FindAllStringSubmatchIndex(text, -1), standard.FindAllStringSubmatchIndex(text, -1))
			check("FindAllStringSubmatchIndex 2", program.FindAllStringSubmatchIndex(text, 2), standard.FindAllStringSubmatchIndex(text, 2))
		}
	}
}

func TestTablesRunWhereTheyCanAndFindWhatRegexpFinds(t *testing.T) {
	withTables := []string{
		`^([a-zA-Z_][a-zA-Z0-9_]*|[0-9]+|[+*/=()-]+|[ \t\n]+)`,
		`([a-z]+)_([0-9]+)`,
		`(a|ab)(c|bcd)(d*)`,
		`a*`,
		`x*|b`,
		`(?i)hello|wor`,
		`(a+)(b+)?`,
		`[0-9]{2,3}`,
		`(?s).b`,
		`(foo|foobar)x?`,
		`\d+\.\d*`,
	}
	random := rand.New(rand.NewPCG(1, 2))
	alphabet := "aabbcdx_019 .Hhello\nfoobarXWOR"
	var texts []string
	for range 300 {
		var text strings.Builder
		for range random.IntN(24) {
			text.WriteByte(alphabet[random.IntN(len(alphabet))])
		}
		texts = append(texts, text.String())
	}
	for _, pattern := range withTables {
		standard := regexp.MustCompile(pattern)
		program := newProgram(standard, pattern)
		if program == nil || program.forward == nil {
			t.Fatalf("%q has no tables", pattern)
		}
		for _, text := range texts {
			if got, want := program.FindStringSubmatchIndex(text), standard.FindStringSubmatchIndex(text); !reflect.DeepEqual(got, want) {
				t.Errorf("FindStringSubmatchIndex(%q, %q) = %v, want %v", pattern, text, got, want)
			}
			if got, want := program.FindAllStringSubmatchIndex(text, -1), standard.FindAllStringSubmatchIndex(text, -1); !reflect.DeepEqual(got, want) {
				t.Errorf("FindAllStringSubmatchIndex(%q, %q) = %v, want %v", pattern, text, got, want)
			}
			if got, want := program.FindAllStringIndex(text, -1), standard.FindAllStringIndex(text, -1); !reflect.DeepEqual(got, want) {
				t.Errorf("FindAllStringIndex(%q, %q) = %v, want %v", pattern, text, got, want)
			}
			if got, want := program.MatchString(text), standard.MatchString(text); got != want {
				t.Errorf("MatchString(%q, %q) = %v, want %v", pattern, text, got, want)
			}
		}
	}
}
