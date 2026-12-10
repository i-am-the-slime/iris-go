package regex

import (
	"regexp/syntax"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Without the u flag, JavaScript's i flag compares Canonicalize(ch): the
// character toUpperCase makes of a UTF-16 code unit, unless that is more
// than one character, or ASCII made from a character beyond it. RE2's (?i)
// folds by Unicode's simple case folding instead, under which the long s
// matches s, the Kelvin sign k, ẞ ß and 𐐨 𐐀, and none of these match in
// JavaScript. So translate folds such a pattern itself: each character, and
// each class, becomes the class of every character with the same canonical
// character as one of its own, and RE2 compiles it without (?i).

// jsCanonical is Canonicalize(ch) for a RegExp with the i flag and without u.
// A character beyond the Basic Multilingual Plane is two code units there,
// which never change case.
func jsCanonical(r rune) rune {
	if r > 0xFFFF || unicode.Is(upperCasedToSeveral, r) {
		return r
	}
	upper := unicode.ToUpper(r)
	if r >= utf8.RuneSelf && upper < utf8.RuneSelf {
		return r
	}
	return upper
}

// upperCasedToSeveral are the characters toUpperCase makes more than one of
// (SpecialCasing.txt): ß becomes SS, ﬁ FI.
var upperCasedToSeveral = &unicode.RangeTable{R16: []unicode.Range16{
	{Lo: 0xdf, Hi: 0xdf, Stride: 1}, {Lo: 0x149, Hi: 0x149, Stride: 1}, {Lo: 0x1f0, Hi: 0x1f0, Stride: 1},
	{Lo: 0x390, Hi: 0x390, Stride: 1}, {Lo: 0x3b0, Hi: 0x3b0, Stride: 1}, {Lo: 0x587, Hi: 0x587, Stride: 1},
	{Lo: 0x1e96, Hi: 0x1e9a, Stride: 1}, {Lo: 0x1f50, Hi: 0x1f56, Stride: 2}, {Lo: 0x1f80, Hi: 0x1faf, Stride: 1},
	{Lo: 0x1fb2, Hi: 0x1fb4, Stride: 1}, {Lo: 0x1fb6, Hi: 0x1fb7, Stride: 1}, {Lo: 0x1fbc, Hi: 0x1fbc, Stride: 1},
	{Lo: 0x1fc2, Hi: 0x1fc4, Stride: 1}, {Lo: 0x1fc6, Hi: 0x1fc7, Stride: 1}, {Lo: 0x1fcc, Hi: 0x1fcc, Stride: 1},
	{Lo: 0x1fd2, Hi: 0x1fd3, Stride: 1}, {Lo: 0x1fd6, Hi: 0x1fd7, Stride: 1}, {Lo: 0x1fe2, Hi: 0x1fe4, Stride: 1},
	{Lo: 0x1fe6, Hi: 0x1fe7, Stride: 1}, {Lo: 0x1ff2, Hi: 0x1ff4, Stride: 1}, {Lo: 0x1ff6, Hi: 0x1ff7, Stride: 1},
	{Lo: 0x1ffc, Hi: 0x1ffc, Stride: 1}, {Lo: 0xfb00, Hi: 0xfb06, Stride: 1}, {Lo: 0xfb13, Hi: 0xfb17, Stride: 1},
}}

// jsCaseGroups are the sets of two or more characters that share a
// canonical character, each sorted.
var jsCaseGroups = sync.OnceValue(func() [][]rune {
	byCanonical := map[rune][]rune{}
	for r := rune(0); r <= 0xFFFF; r++ {
		if r >= 0xD800 && r <= 0xDFFF {
			continue
		}
		canonical := jsCanonical(r)
		byCanonical[canonical] = append(byCanonical[canonical], r)
	}
	var groups [][]rune
	for _, members := range byCanonical {
		if len(members) > 1 {
			groups = append(groups, members)
		}
	}
	slices.SortFunc(groups, func(left []rune, right []rune) int { return int(left[0] - right[0]) })
	return groups
})

// foldedAtom is an atom of RE2 syntax, a character or a class, made to match
// what JavaScript's i flag without u matches; any other atom stays as it is.
func foldedAtom(atom string) string {
	ranges, ok := atomRanges(atom)
	if !ok {
		return atom
	}
	return foldedClass(ranges, false)
}

// atomRanges are the characters an atom matches as sorted inclusive pairs,
// or false where it is not one character or class.
func atomRanges(atom string) ([]rune, bool) {
	parsed, err := syntax.Parse(atom, syntax.Perl)
	if err != nil {
		return nil, false
	}
	return rangesOf(parsed)
}

func rangesOf(parsed *syntax.Regexp) ([]rune, bool) {
	switch {
	case parsed.Op == syntax.OpLiteral && len(parsed.Rune) == 1:
		return []rune{parsed.Rune[0], parsed.Rune[0]}, true
	case parsed.Op == syntax.OpCharClass:
		return parsed.Rune, true
	case parsed.Op == syntax.OpAnyChar:
		return []rune{0, unicode.MaxRune}, true
	}
	return nil, false
}

// foldedClass is the class of the characters in ranges and those that share
// a canonical character with one of them, or, negated, of every other.
func foldedClass(ranges []rune, negated bool) string {
	pairs := slices.Clone(ranges)
	for _, group := range jsCaseGroups() {
		if slices.ContainsFunc(group, func(r rune) bool { return inRanges(ranges, r) }) {
			for _, r := range group {
				pairs = append(pairs, r, r)
			}
		}
	}
	pairs = mergedRanges(pairs)
	switch {
	case len(pairs) == 0 && negated:
		return anyCharacter
	case len(pairs) == 0:
		return noCharacter
	case !negated && len(pairs) == 2 && pairs[0] == pairs[1]:
		return codePoint(pairs[0])
	}
	var class strings.Builder
	class.WriteByte('[')
	if negated {
		class.WriteByte('^')
	}
	for index := 0; index < len(pairs); index += 2 {
		class.WriteString(codePoint(pairs[index]))
		if pairs[index+1] != pairs[index] {
			class.WriteString("-" + codePoint(pairs[index+1]))
		}
	}
	class.WriteByte(']')
	return class.String()
}

func inRanges(ranges []rune, r rune) bool {
	for index := 0; index < len(ranges); index += 2 {
		if ranges[index] <= r && r <= ranges[index+1] {
			return true
		}
	}
	return false
}

// mergedRanges sorts inclusive pairs and joins those that touch or overlap.
func mergedRanges(pairs []rune) []rune {
	type span struct{ lo, hi rune }
	spans := make([]span, 0, len(pairs)/2)
	for index := 0; index < len(pairs); index += 2 {
		spans = append(spans, span{pairs[index], pairs[index+1]})
	}
	slices.SortFunc(spans, func(left span, right span) int { return int(left.lo - right.lo) })
	merged := make([]rune, 0, len(pairs))
	for _, next := range spans {
		if last := len(merged) - 1; last > 0 && next.lo <= merged[last]+1 {
			merged[last] = max(merged[last], next.hi)
			continue
		}
		merged = append(merged, next.lo, next.hi)
	}
	return merged
}

// complementRanges is every character not in the sorted pairs.
func complementRanges(ranges []rune) []rune {
	var complement []rune
	next := rune(0)
	for index := 0; index < len(ranges); index += 2 {
		if ranges[index] > next {
			complement = append(complement, next, ranges[index]-1)
		}
		next = ranges[index+1] + 1
	}
	if next <= unicode.MaxRune {
		complement = append(complement, next, unicode.MaxRune)
	}
	return complement
}

// foldsWithOthers is whether a character shares its canonical character
// with another.
func foldsWithOthers(r rune) bool {
	return jsCaseMembers()[r]
}

var jsCaseMembers = sync.OnceValue(func() map[rune]bool {
	members := map[rune]bool{}
	for _, group := range jsCaseGroups() {
		for _, r := range group {
			members[r] = true
		}
	}
	return members
})

// foldedItems is a class of JavaScript's, its items translated, made to
// match what the i flag without u matches: a character matches where it
// shares its canonical character with one the items list, or, negated, with
// none of them.
func foldedItems(items string, negated bool, notWhitespace bool) (string, error) {
	var ranges []rune
	if items != "" {
		parsed, err := syntax.Parse("["+items+"]", syntax.Perl)
		if err != nil {
			return "", err
		}
		ranges, _ = rangesOf(parsed)
	}
	if notWhitespace {
		whitespaceRanges, _ := atomRanges("[" + whitespace + "]")
		ranges = mergedRanges(append(slices.Clone(ranges), complementRanges(whitespaceRanges)...))
	}
	return foldedClass(ranges, negated), nil
}
