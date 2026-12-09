// Typed Go implementations of the prelude's char/string foreigns
// (Data.Bounded, Data.Enum, Data.String.*). Char is a Go rune holding a UTF-16
// code unit, and a String is WTF-8 (wtf8.go), so lone surrogates survive.
package prim

import (
	"iter"
	"math/bits"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// CompareString orders strings as JavaScript does, by UTF-16 code units, and
// returns -1, 0 or 1. UTF-8 byte order is code point order, which agrees with
// code-unit order except between U+E000..U+FFFF and astral code points: an
// astral code point's leading surrogate (U+D800..U+DBFF) sorts before U+E000.
// Both of those begin with a byte of at least 0xEE, so any other first
// difference is decided by the bytes alone.
func CompareString(x string, y string) int {
	shorter := min(len(x), len(y))
	at := 0
	for at+8 <= shorter && eightBytes(x, at) == eightBytes(y, at) {
		at += 8
	}
	for at < shorter && x[at] == y[at] {
		at++
	}
	if at == shorter {
		return compareOrdered(len(x), len(y))
	}
	if x[at] < 0xEE && y[at] < 0xEE {
		return compareOrdered(x[at], y[at])
	}
	left, _ := DecodeRune(x[at:])
	right, _ := DecodeRune(y[at:])
	if isSurrogate(left) || isSurrogate(right) {
		// Both start a character here, and a lone surrogate may equal the
		// first half of the other side's pair.
		return compareCodeUnits(CodeUnits(x[at:]), CodeUnits(y[at:]))
	}
	return compareOrdered(leadingCodeUnit(left), leadingCodeUnit(right))
}

func compareCodeUnits(x []uint16, y []uint16) int {
	for i := range min(len(x), len(y)) {
		if x[i] != y[i] {
			return compareOrdered(rune(x[i]), rune(y[i]))
		}
	}
	return compareOrdered(len(x), len(y))
}

// leadingCodeUnit is the first UTF-16 code unit of a code point, widened so
// that two astral code points with the same leading surrogate still compare
// by their trailing one.
func leadingCodeUnit(r rune) rune {
	if r < 0x10000 {
		return r << 10
	}
	high, low := utf16.EncodeRune(r)
	return high<<10 | (low - 0xDC00)
}

func compareOrdered[T int | byte | rune](x T, y T) int {
	switch {
	case x < y:
		return -1
	case x > y:
		return 1
	default:
		return 0
	}
}

var BottomChar rune = 0
var TopChar rune = 0xffff

func ToCharCode(c rune) int {
	return int(c)
}

func FromCharCode(i int) rune {
	return rune(i)
}

// The CodePoints foreigns receive a compiled-PureScript fallback as their
// first argument (the JS impl feature-detects native support); the Go impls
// are native and ignore it.

func CodePointSingleton(_ func(int) string, codePoint int) string {
	return RuneString(rune(codePoint))
}

func CodePointTake(_ func(int) func(string) string, n int, s string) string {
	if n <= 0 {
		return ""
	}
	seen := 0
	for position := range Characters(s) {
		if seen == n {
			return s[:position]
		}
		seen++
	}
	return s
}

func CodePointAt0(_ func(string) int, s string) int {
	r, _ := DecodeRune(s)
	return int(r)
}

func CodePointArray(_ func(string) []int, _ func(string) int, s string) []int {
	out := make([]int, 0, len(s))
	for _, r := range Characters(s) {
		out = append(out, int(r))
	}
	return out
}

func CharSingleton(c rune) string {
	return RuneString(c)
}

// The Data.String.CodeUnits foreigns take and return Ints as int, and
// convert to Go's int inside, where a position meets len and slicing.

func CodeUnitLength(s string) int {
	return int(codeUnitLength(s))
}

// CodeUnitLengthsEqual is CodeUnitLength(a) == CodeUnitLength(b). A parser
// tells whether a step consumed input by comparing the length of the rest
// before and after it, and the rest after is the rest before cut short at a
// character: two strings ending at one byte of memory are one text's suffixes,
// so their lengths are equal exactly when they start at one byte, and neither
// needs counting. Only the empty string has no code units.
func CodeUnitLengthsEqual(a string, b string) bool {
	if len(a) == 0 || len(b) == 0 {
		return len(a) == len(b)
	}
	if endOf(a) == endOf(b) {
		shorter := a
		if len(b) < len(a) {
			shorter = b
		}
		if len(a) == len(b) || utf8.RuneStart(shorter[0]) {
			return len(a) == len(b)
		}
	}
	return codeUnitLength(a) == codeUnitLength(b)
}

func endOf(s string) unsafe.Pointer {
	return unsafe.Add(unsafe.Pointer(unsafe.StringData(s)), len(s))
}

func CodeUnitTake(n int, s string) string {
	if asciiThroughFirstOrSecond(s, n-1) {
		return s[:n]
	}
	before, _ := splitCodeUnits(s, int(n))
	return before
}

func CodeUnitDrop(n int, s string) string {
	if asciiThroughFirstOrSecond(s, n-1) {
		return s[n:]
	}
	_, after := splitCodeUnits(s, int(n))
	return after
}

func CodeUnitIndexOf(pattern string, s string) (int, bool) {
	index := codeUnitIndexOf(pattern, s)
	return index, index >= 0
}

func CodeUnitContains(pattern string, s string) bool {
	if plainPattern(pattern) {
		return strings.Contains(s, pattern)
	}
	return codeUnitIndexOf(pattern, s) >= 0
}

func codeUnitIndexOf(pattern string, s string) int {
	if index, decided := plainIndex(pattern, s); decided {
		return index
	}
	if index, found := CodeUnitIndexOfStartingAt(pattern, 0, s); found {
		return index
	}
	return -1
}

func CharAt(i int, s string) rune {
	if uint(i) < uint(len(s)) && s[i] < utf8.RuneSelf && (firstSixteenASCII(s, i) || asciiThrough(s, i)) {
		return rune(s[i])
	}
	unit, ok := codeUnitAt(s, int(i))
	if !ok {
		panic("Data.String.Unsafe.charAt: Invalid index.")
	}
	return unit
}

// StringJoinWith implements Data.String.Common.joinWith.
func StringJoinWith(separator string, xs []string) string {
	if separator == "" {
		return concatenated(xs)
	}
	if !joinHasSeam(separator, xs) {
		return strings.Join(xs, separator)
	}
	var out Builder
	for i, x := range xs {
		if i > 0 {
			out.WriteString(separator)
		}
		out.WriteString(x)
	}
	return out.String()
}

// concatenated is StringJoinWith("", xs): strings.Join, which adds up the lengths of the parts
// first, where a look at the first byte of each tells that no part starts with a trailing
// surrogate, which the part before might end in the other half of.
func concatenated(xs []string) string {
	switch len(xs) {
	case 0:
		return ""
	case 1:
		return xs[0]
	}
	length := 0
	for _, x := range xs {
		if len(x) > 0 && x[0] == surrogateByte {
			return joinedAtSeams(xs)
		}
		length += len(x)
	}
	var out strings.Builder
	out.Grow(length)
	for _, x := range xs {
		out.WriteString(x)
	}
	return out.String()
}

func joinedAtSeams(xs []string) string {
	var out Builder
	for _, x := range xs {
		out.WriteString(x)
	}
	return out.String()
}

// joinHasSeam tells whether joining xs with separator joins two surrogates.
func joinHasSeam(separator string, xs []string) bool {
	if separator != "" {
		return len(xs) > 1 && (endsInLeadingSurrogate(separator) || startsWithTrailingSurrogate(separator))
	}
	return anySeam(xs)
}

// StringSplit implements Data.String.Common.split. An empty separator splits
// into UTF-16 code units, as JavaScript's String.prototype.split does.
func StringSplit(separator string, s string) []string {
	if len(separator) == 1 && separator[0] < utf8.RuneSelf {
		return splitAtByte(s, separator[0])
	}
	if separator != "" && utf8.ValidString(separator) {
		return strings.Split(s, separator)
	}
	units := CodeUnits(s)
	if separator == "" {
		out := make([]string, len(units))
		for i, unit := range units {
			out[i] = RuneString(rune(unit))
		}
		return out
	}
	// A lone surrogate in the separator may match half of a pair.
	needle := CodeUnits(separator)
	out := []string{}
	last := 0
	for at := 0; at+len(needle) <= len(units); {
		if codeUnitsMatchAt(units, needle, at) {
			out = append(out, FromCodeUnits(units[last:at]))
			at += len(needle)
			last = at
			continue
		}
		at++
	}
	return append(out, FromCodeUnits(units[last:]))
}

// splitAtByte is strings.Split at a one-byte separator, looking at eight
// bytes at a time in place of a search per part, which costs more than parts
// as short as the fields of a line. A byte of the word XORed with the
// separator is zero where the separator is; adding 0x7F to its low seven bits
// sets its high bit unless it is zero, with no carry into the next byte.
func splitAtByte(s string, separator byte) []string {
	const ones, lowBits, highBits = 0x0101010101010101, 0x7F7F7F7F7F7F7F7F, 0x8080808080808080
	parts := make([]string, strings.Count(s, string(separator))+1)
	part, start, offset := 0, 0, 0
	separators := ones * uint64(separator)
	for ; offset+8 <= len(s); offset += 8 {
		word := eightBytes(s, offset) ^ separators
		found := ^((word&lowBits + lowBits) | word) & highBits
		for ; found != 0; found &= found - 1 {
			at := offset + bits.TrailingZeros64(found)/8
			parts[part] = s[start:at]
			part++
			start = at + 1
		}
	}
	for ; offset < len(s); offset++ {
		if s[offset] == separator {
			parts[part] = s[start:offset]
			part++
			start = offset + 1
		}
	}
	parts[part] = s[start:]
	return parts
}

// StringReplace implements Data.String.Common.replace: the first occurrence
// only, replaced by the replacement text with its `$` patterns expanded, as
// String.prototype.replace does for a string pattern.
func StringReplace(pattern string, replacement string, s string) string {
	if !utf8.ValidString(pattern) || strings.IndexByte(replacement, '$') >= 0 {
		return replaceInCodeUnits(pattern, replacement, s, false)
	}
	at := searchText(s, pattern)
	if at < 0 {
		return s
	}
	end := at + len(pattern)
	return Concat(s[:at], replacement, s[end:])
}

// StringReplaceAll implements Data.String.Common.replaceAll: every occurrence,
// each replaced by the replacement text with its `$` patterns expanded. An
// empty pattern matches between every two code units.
func StringReplaceAll(pattern string, replacement string, s string) string {
	if !utf8.ValidString(pattern) || pattern == "" && !utf8.ValidString(s) || pattern == "" && hasAstral(s) || HasSurrogates(replacement) || strings.IndexByte(replacement, '$') >= 0 {
		return replaceInCodeUnits(pattern, replacement, s, true)
	}
	if !HasSurrogates(s) {
		return strings.ReplaceAll(s, pattern, replacement)
	}
	var out Builder
	last := 0
	for from := 0; from <= len(s); {
		found := strings.Index(s[from:], pattern)
		if found < 0 {
			break
		}
		at := from + found
		end := at + len(pattern)
		out.WriteString(s[last:at])
		out.WriteString(replacement)
		last, from = end, end
		if pattern == "" {
			if at == len(s) {
				break
			}
			_, size := utf8.DecodeRuneInString(s[at:])
			out.WriteString(s[at : at+size])
			last, from = at+size, at+size
		}
	}
	out.WriteString(s[last:])
	return out.String()
}

// hasAstral tells whether s holds a character beyond the BMP, which JavaScript
// steps over one code unit at a time.
func hasAstral(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0xF0 {
			return true
		}
	}
	return false
}

// replaceInCodeUnits is StringReplace (or StringReplaceAll, when all is set)
// on the code units of its arguments, for a pattern that may match half of a
// surrogate pair or a string whose empty matches fall between one's halves.
func replaceInCodeUnits(pattern string, replacement string, s string, all bool) string {
	units := CodeUnits(s)
	needle := CodeUnits(pattern)
	text := func(from int, to int) string { return FromCodeUnits(units[from:to]) }
	var out Builder
	last := 0
	for at := 0; at+len(needle) <= len(units); {
		if !codeUnitsMatchAt(units, needle, at) {
			at++
			continue
		}
		end := at + len(needle)
		out.WriteString(text(last, at))
		writeSubstitution(&out, replacement, units, at, end)
		last = end
		if !all {
			break
		}
		if len(needle) == 0 {
			if at == len(units) {
				break
			}
			out.WriteString(text(at, at+1))
			last = at + 1
			end = at + 1
		}
		at = end
	}
	out.WriteString(text(last, len(units)))
	return out.String()
}

// writeSubstitution writes the replacement for the match of units[at:end] as
// ECMAScript's GetSubstitution does without captures: `$$` is a `$`, `$&` the
// match, `` $` `` the text before it and `$'` the text after it. Every other
// `$` stays as it is.
func writeSubstitution(out *Builder, replacement string, units []uint16, at int, end int) {
	for {
		dollar := strings.IndexByte(replacement, '$')
		if dollar < 0 || dollar+1 == len(replacement) {
			out.WriteString(replacement)
			return
		}
		out.WriteString(replacement[:dollar])
		switch replacement[dollar+1] {
		case '$':
			out.WriteByte('$')
		case '&':
			out.WriteString(FromCodeUnits(units[at:end]))
		case '`':
			out.WriteString(FromCodeUnits(units[:at]))
		case '\'':
			out.WriteString(FromCodeUnits(units[end:]))
		default:
			out.WriteByte('$')
			replacement = replacement[dollar+1:]
			continue
		}
		replacement = replacement[dollar+2:]
	}
}

// StringTrim implements Data.String.Common.trim (String.prototype.trim), whose
// whitespace includes U+FEFF and excludes U+0085, unlike strings.TrimSpace.
func StringTrim(s string) string {
	start, end := 0, len(s)
	for start < end && isASCIIWhitespace(s[start]) {
		start++
	}
	for end > start && isASCIIWhitespace(s[end-1]) {
		end--
	}
	if start < end && (s[start] >= utf8.RuneSelf || s[end-1] >= utf8.RuneSelf) {
		return strings.TrimFunc(s[start:end], isJSWhitespace)
	}
	return s[start:end]
}

const asciiWhitespace = 1<<'\t' | 1<<'\n' | 1<<'\v' | 1<<'\f' | 1<<'\r' | 1<<' '

func isASCIIWhitespace(c byte) bool {
	return c <= ' ' && uint64(1)<<c&asciiWhitespace != 0
}

// CodePointAt implements Data.String.CodePoints._codePointAt: the code point
// at index n, counted in code points; the Maybe constructors arrive as
// arguments (the declared type is rank-2). A lone surrogate at the index is
// returned as its own code-unit value, mirroring the JS walk.
func CodePointAt[R any](fallback func(int) func(string) R, just func(int) R, nothing R, at0 func(string) int, n int, s string) R {
	u := CodeUnits(s)
	codeUnit := 0
	codePoint := 0
	for codeUnit < len(u) {
		first := u[codeUnit]
		size := 1
		pair := first >= 0xD800 && first <= 0xDBFF &&
			codeUnit+1 < len(u) && u[codeUnit+1] >= 0xDC00 && u[codeUnit+1] <= 0xDFFF
		if pair {
			size = 2
		}
		if codePoint == n {
			if pair {
				return just((int(first)-0xD800)*0x400 + int(u[codeUnit+1]) - 0xDC00 + 0x10000)
			}
			return just(int(first))
		}
		codeUnit += size
		codePoint++
	}
	return nothing
}

// The Data.String.CodeUnits foreigns below index strings in UTF-16 code units,
// as JavaScript does; a cut that splits a surrogate pair leaves a lone
// surrogate on each side.

// CharArrayToString implements Data.String.CodeUnits.fromCharArray. Adjacent
// surrogate chars rejoin into one code point. ASCII chars are their own bytes;
// from the first other char on, each is encoded.
func CharArrayToString(chars []rune) string {
	out := make([]byte, len(chars))
	for i, c := range chars {
		if uint32(c) >= utf8.RuneSelf {
			out = appendChars(out[:i], chars[i:])
			break
		}
		out[i] = byte(c)
	}
	return unsafe.String(unsafe.SliceData(out), len(out))
}

// appendChars appends code units, each but a surrogate as its own character,
// to out, first making room for three bytes a unit, as much as any takes.
func appendChars(out []byte, chars []rune) []byte {
	if cap(out) < len(out)+3*len(chars) {
		out = append(make([]byte, 0, len(out)+3*len(chars)), out...)
	}
	for _, c := range chars {
		switch unit := uint16(c); {
		case unit < utf8.RuneSelf:
			out = append(out, byte(unit))
		case unit < 0x800:
			out = append(out, 0xC0|byte(unit>>6), 0x80|byte(unit)&0x3F)
		default:
			out = AppendRune(out, rune(unit))
		}
	}
	return out
}

// StringToCharArray implements Data.String.CodeUnits.toCharArray: one char per
// UTF-16 code unit, so an astral code point yields its two surrogates. An
// ASCII byte is one code unit; from the first other byte on, the rest of the
// string is decoded, into the same array, since no code unit takes less than
// a byte.
func StringToCharArray(s string) []rune {
	chars := make([]rune, len(s))
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			length := i + decodeCodeUnits(chars[i:], s[i:])
			return chars[:length:length]
		}
		chars[i] = rune(s[i])
	}
	return chars
}

// EachCodeUnit yields the chars StringToCharArray(s) holds, with their positions, without
// making the array: the loop a fold or search over toCharArray runs. Small enough to inline,
// so that the ASCII loop and the consumer's body become one loop; the first wider char hands
// the rest to eachWideCodeUnit.
func EachCodeUnit(s string) iter.Seq2[int, rune] {
	return func(yield func(int, rune) bool) {
		for index := 0; index < len(s); index++ {
			if s[index] >= utf8.RuneSelf {
				eachWideCodeUnit(s, index, yield)
				return
			}
			if !yield(index, rune(s[index])) {
				return
			}
		}
	}
}

// eachWideCodeUnit yields the code units of s from the byte at offset on, where all before it
// were ASCII: their position goes on from offset.
func eachWideCodeUnit(s string, offset int, yield func(int, rune) bool) {
	units := make([]rune, len(s)-offset)
	count := decodeCodeUnits(units, s[offset:])
	for at, unit := range units[:count] {
		if !yield(offset+at, unit) {
			return
		}
	}
}
// decodeCodeUnits writes the code units of s to units, each invalid byte as
// one U+FFFD, and returns how many it wrote, never more than len(s).
func decodeCodeUnits(units []rune, s string) int {
	written := 0
	for offset := 0; offset < len(s); {
		first := s[offset]
		switch {
		case first < utf8.RuneSelf:
			units[written] = rune(first)
			offset++
		case first >= 0xC2 && first < 0xE0 && offset+1 < len(s) && s[offset+1]&0xC0 == 0x80:
			units[written] = rune(first&0x1F)<<6 | rune(s[offset+1]&0x3F)
			offset += 2
		default:
			r, size := DecodeRune(s[offset:])
			offset += size
			if r >= 0x10000 {
				high, low := utf16.EncodeRune(r)
				units[written], units[written+1] = high, low
				written += 2
				continue
			}
			units[written] = r
		}
		written++
	}
	return written
}

// CodeUnitCharAt implements Data.String.CodeUnits._charAt.
func CodeUnitCharAt(i int, s string) (rune, bool) {
	if uint(i) < uint(len(s)) && s[i] < utf8.RuneSelf && (firstSixteenASCII(s, i) || asciiThrough(s, i)) {
		return rune(s[i]), true
	}
	return codeUnitAt(s, i)
}

// CodeUnitToChar implements Data.String.CodeUnits._toChar: found only for a
// string of exactly one code unit.
func CodeUnitToChar(s string) (rune, bool) {
	return onlyCodeUnit(s)
}

// CodeUnitCountPrefix implements Data.String.CodeUnits.countPrefix.
func CodeUnitCountPrefix(p func(rune) bool, s string) int {
	count := 0
	for count < len(s) && s[count] < utf8.RuneSelf {
		if !p(rune(s[count])) {
			return count
		}
		count++
	}
	for _, r := range Characters(s[count:]) {
		if codeUnitCount(r) == 1 {
			if !p(r) {
				return count
			}
			count++
			continue
		}
		high, low := utf16.EncodeRune(r)
		if !p(high) {
			return count
		}
		if !p(low) {
			return count + 1
		}
		count += 2
	}
	return count
}

// CodeUnitIndexOfStartingAt implements Data.String.CodeUnits._indexOfStartingAt
// (String.prototype.indexOf with a start, Nothing when the start is out of
// [0, length]).
func CodeUnitIndexOfStartingAt(pattern string, startAt int, s string) (int, bool) {
	if startAt < 0 {
		return 0, false
	}
	index, found, valid := codeUnitIndex(pattern, int(startAt), s)
	if !valid {
		return indexOfInCodeUnits(pattern, int(startAt), s)
	}
	return int(index), found
}

// indexOfInCodeUnits is CodeUnitIndexOfStartingAt over the converted code
// units, for strings holding invalid UTF-8.
func indexOfInCodeUnits(pattern string, startAt int, s string) (int, bool) {
	units := codeUnits(s)
	if startAt < 0 || startAt > len(units) {
		return 0, false
	}
	needle := codeUnits(pattern)
	for at := startAt; at+len(needle) <= len(units); at++ {
		if codeUnitsMatchAt(units, needle, at) {
			return int(at), true
		}
	}
	return 0, false
}

// CodeUnitLastIndexOf implements Data.String.CodeUnits._lastIndexOf.
func CodeUnitLastIndexOf(pattern string, s string) (int, bool) {
	return lastIndexOfStartingAt(pattern, len(s), s)
}

// CodeUnitLastIndexOfStartingAt implements
// Data.String.CodeUnits._lastIndexOfStartingAt (String.prototype.lastIndexOf
// with a start, which clamps the start into [0, length]).
func CodeUnitLastIndexOfStartingAt(pattern string, startAt int, s string) (int, bool) {
	return lastIndexOfStartingAt(pattern, int(startAt), s)
}

func lastIndexOfStartingAt(pattern string, startAt int, s string) (int, bool) {
	if !utf8.ValidString(s) || !utf8.ValidString(pattern) {
		units := codeUnits(s)
		return lastIndexOfFrom(codeUnits(pattern), clampCodeUnit(startAt, len(units)), units)
	}
	startAt = max(startAt, 0)
	offset, split, _ := codeUnitBoundary(s, startAt)
	if pattern == "" {
		if offset < len(s) || split {
			return int(startAt), true
		}
		return int(codeUnitLength(s)), true
	}
	at := strings.LastIndex(s[:min(len(s), offset+len(pattern))], pattern)
	if at < 0 {
		return 0, false
	}
	return int(codeUnitLength(s[:at])), true
}

// CodeUnitSlice implements Data.String.CodeUnits.slice (String.prototype.slice:
// negative indices count from the end).
func CodeUnitSlice(begin int, end int, s string) string {
	return sliceCodeUnits(int(begin), int(end), s)
}

func sliceCodeUnits(begin int, end int, s string) string {
	if begin < 0 || end < 0 {
		length := codeUnitLength(s)
		begin, end = sliceIndex(begin, length), sliceIndex(end, length)
	}
	if begin >= end {
		return ""
	}
	before, _ := splitCodeUnits(s, end)
	_, after := splitCodeUnits(before, begin)
	return after
}

// CodeUnitSplitAt implements Data.String.CodeUnits.splitAt (two
// String.prototype.substring calls, which clamp the index into [0, length]).
func CodeUnitSplitAt(i int, s string) struct {
	After  string
	Before string
} {
	if asciiThroughFirstOrSecond(s, i-1) {
		return struct {
			After  string
			Before string
		}{After: s[i:], Before: s[:i]}
	}
	before, after := splitCodeUnits(s, int(i))
	return struct {
		After  string
		Before string
	}{After: after, Before: before}
}

// CodePointsFromArray implements Data.String.CodePoints._fromCodePointArray.
func CodePointsFromArray(_ func(int) string, codePoints []int) string {
	out := make([]byte, 0, len(codePoints))
	for _, codePoint := range codePoints {
		out = AppendRune(out, rune(codePoint))
	}
	return string(out)
}

// CodePointCountPrefix implements Data.String.CodePoints._countPrefix: the
// number of leading code points satisfying the predicate.
func CodePointCountPrefix(_ func(func(int) bool) func(string) int, _ func(string) int, p func(int) bool, s string) int {
	count := 0
	for _, r := range Characters(s) {
		if !p(int(r)) {
			return count
		}
		count++
	}
	return count
}

// CharFromString implements Data.String.Unsafe.char: the one code unit of a
// length-1 string.
func CharFromString(s string) rune {
	unit, ok := onlyCodeUnit(s)
	if !ok {
		panic("Data.String.Unsafe.char: Expected string of length 1.")
	}
	return unit
}

// onlyCodeUnit is the code unit of a string that is exactly one code unit long.
func onlyCodeUnit(s string) (rune, bool) {
	r, size := DecodeRune(s)
	if size == 0 || size != len(s) || codeUnitCount(r) != 1 {
		return 0, false
	}
	return r, true
}

func codeUnits(s string) []uint16 {
	return CodeUnits(s)
}

func codeUnitsMatchAt(units []uint16, needle []uint16, at int) bool {
	for i, unit := range needle {
		if units[at+i] != unit {
			return false
		}
	}
	return true
}

func lastIndexOfFrom(needle []uint16, startAt int, units []uint16) (int, bool) {
	for at := min(startAt, len(units)-len(needle)); at >= 0; at-- {
		if codeUnitsMatchAt(units, needle, at) {
			return int(at), true
		}
	}
	return 0, false
}

func clampCodeUnit(i int, length int) int {
	return max(0, min(i, length))
}

func sliceIndex(i int, length int) int {
	if i < 0 {
		return max(length+i, 0)
	}
	return min(i, length)
}

// CodeUnitLengthUpTo is min(CodeUnitLength(s), limit), counting no further
// than limit: the compiler uses it where the length is only compared with
// integers below limit, so a check like `length s == 0` does not walk s.
func CodeUnitLengthUpTo(limit int, s string) int {
	counted := int(min(int(limit), len(s)))
	if counted == 0 && limit >= 0 || asciiThroughFirstOrSecond(s, counted-1) {
		return counted
	}
	length, _ := codeUnitLengthUpTo(s, int(limit))
	return int(min(length, int(limit)))
}

// StringTrimStart is JavaScript's String.prototype.trimStart.
func StringTrimStart(s string) string {
	start := 0
	for start < len(s) && isASCIIWhitespace(s[start]) {
		start++
	}
	if start < len(s) && s[start] >= utf8.RuneSelf {
		return strings.TrimLeftFunc(s[start:], isJSWhitespace)
	}
	return s[start:]
}

// StringTrimEnd is JavaScript's String.prototype.trimEnd.
func StringTrimEnd(s string) string {
	end := len(s)
	for end > 0 && isASCIIWhitespace(s[end-1]) {
		end--
	}
	if end > 0 && s[end-1] >= utf8.RuneSelf {
		return strings.TrimRightFunc(s[:end], isJSWhitespace)
	}
	return s[:end]
}
