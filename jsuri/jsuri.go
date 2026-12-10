// Package jsuri implements the foreign imports of purescript-js-uri's JSURI with JavaScript's
// encodeURIComponent, encodeURI, decodeURIComponent and decodeURI, including js-uri's own
// rewrites of their results. Each function answers its result and whether JavaScript's function
// returns one rather than throwing a URIError: encoding a lone surrogate, and decoding a `%` not
// followed by two hex digits or bytes that are not the UTF-8 of one code point, throw.
//
// Strings are WTF-8 (see prim), so a lone surrogate is the three bytes ED A0..BF 80..BF, and every
// other code point is already the UTF-8 a URI escapes byte by byte.
package jsuri

import "strings"

// EncodeURIComponent is js-uri's encodeURIComponent: JavaScript's, which leaves letters, digits
// and `-_.!~*'()` as they are, with `!'()*` then escaped as RFC 3986 reserves them, as
// `"%" + c.charCodeAt(0).toString(16)` writes them: `*` is `%2a`.
func EncodeURIComponent(input string) (string, bool) {
	return encode(input, &componentKept, false)
}

// EncodeFormURLComponent is EncodeURIComponent with each space a `+`, as
// application/x-www-form-urlencoded writes it.
func EncodeFormURLComponent(input string) (string, bool) {
	return encode(input, &componentKept, true)
}

// EncodeURI is js-uri's encodeURI: JavaScript's, which also leaves `;/?:@&=+$,#` as they are,
// with `[` and `]` then unescaped, as RFC 3986 allows them in IPv6 hosts.
func EncodeURI(input string) (string, bool) {
	return encode(input, &uriKept, false)
}

// DecodeURIComponent is JavaScript's decodeURIComponent.
func DecodeURIComponent(input string) (string, bool) {
	return decode(input, &nothingReserved)
}

// DecodeFormURLComponent is DecodeURIComponent of the input with each `+` a space.
func DecodeFormURLComponent(input string) (string, bool) {
	return decode(strings.ReplaceAll(input, "+", " "), &nothingReserved)
}

// DecodeURI is JavaScript's decodeURI, which leaves the escapes of `;/?:@&=+$,#` as they are.
func DecodeURI(input string) (string, bool) {
	return decode(input, &uriReserved)
}

// asciiSet marks ASCII characters by their code.
type asciiSet [128]bool

func setOf(characters string) asciiSet {
	var set asciiSet
	for i := 0; i < len(characters); i++ {
		set[characters[i]] = true
	}
	return set
}

const alphanumeric = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"

var (
	// componentKept are the characters js-uri's encodeURIComponent writes as themselves:
	// JavaScript's unreserved marks but for the `!'()*` it escapes again.
	componentKept = setOf(alphanumeric + "-_.~")
	// uriKept are the characters js-uri's encodeURI writes as themselves: the unreserved marks,
	// the reserved characters, `#`, and `[]`.
	uriKept         = setOf(alphanumeric + "-_.!~*'()" + ";/?:@&=+$,#" + "[]")
	uriReserved     = setOf(";/?:@&=+$,#")
	nothingReserved asciiSet
)

const upperHex = "0123456789ABCDEF"

func encode(input string, kept *asciiSet, spaceAsPlus bool) (string, bool) {
	first := firstToEscape(input, kept)
	if first == len(input) {
		return input, true
	}
	out := make([]byte, first, len(input)+2*(len(input)-first)+8)
	copy(out, input[:first])
	for i := first; i < len(input); i++ {
		c := input[i]
		switch {
		case c < 0x80 && kept[c]:
			out = append(out, c)
		case c == ' ' && spaceAsPlus:
			out = append(out, '+')
		case c == '!' || c == '\'' || c == '(' || c == ')' || c == '*':
			// Kept by encodeURI; escaped again after encodeURIComponent.
			out = append(out, '%', upperHex[c>>4], lowerHex(c&0xF))
		case c == 0xED && i+1 < len(input) && input[i+1] >= 0xA0:
			// A lone surrogate, which UTF-8 cannot spell.
			return "", false
		default:
			out = append(out, '%', upperHex[c>>4], upperHex[c&0xF])
		}
	}
	return string(out), true
}

// lowerHex is a hex digit as JavaScript's toString(16) writes it.
func lowerHex(digit byte) byte {
	return "0123456789abcdef"[digit]
}

// firstToEscape is the offset of the first byte of input that is not written as itself, or its
// length.
func firstToEscape(input string, kept *asciiSet) int {
	for i := 0; i < len(input); i++ {
		if c := input[i]; c >= 0x80 || !kept[c] {
			return i
		}
	}
	return len(input)
}

func decode(input string, reserved *asciiSet) (string, bool) {
	first := strings.IndexByte(input, '%')
	if first < 0 {
		return input, true
	}
	out := make([]byte, first, len(input))
	copy(out, input[:first])
	for i := first; i < len(input); {
		if input[i] != '%' {
			out = append(out, input[i])
			i++
			continue
		}
		lead, ok := escapedByte(input, i)
		if !ok {
			return "", false
		}
		if lead < 0x80 {
			if reserved[lead] {
				out = append(out, input[i:i+3]...)
			} else {
				out = append(out, lead)
			}
			i += 3
			continue
		}
		length := sequenceLength(lead)
		if length == 0 {
			return "", false
		}
		sequence := [4]byte{lead}
		i += 3
		for k := 1; k < length; k++ {
			if i >= len(input) || input[i] != '%' {
				return "", false
			}
			continuation, ok := escapedByte(input, i)
			if !ok || continuation&0xC0 != 0x80 {
				return "", false
			}
			sequence[k] = continuation
			i += 3
		}
		if !validSequence(sequence[:length]) {
			return "", false
		}
		out = append(out, sequence[:length]...)
	}
	return string(out), true
}

// escapedByte is the byte the escape `%XX` at input[at] spells.
func escapedByte(input string, at int) (byte, bool) {
	if at+2 >= len(input) {
		return 0, false
	}
	high, highOK := hexValue(input[at+1])
	low, lowOK := hexValue(input[at+2])
	return high<<4 | low, highOK && lowOK
}

func hexValue(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}

// sequenceLength is the number of bytes of the UTF-8 sequence a lead byte begins, or 0 for a byte
// that begins none: a continuation byte or one with five or more leading ones.
func sequenceLength(lead byte) int {
	switch {
	case lead&0xE0 == 0xC0:
		return 2
	case lead&0xF0 == 0xE0:
		return 3
	case lead&0xF8 == 0xF0:
		return 4
	}
	return 0
}

// validSequence tells whether bytes, a lead byte and its continuation bytes, are the shortest
// UTF-8 of a code point that is not a surrogate and at most U+10FFFF.
func validSequence(bytes []byte) bool {
	var codePoint rune
	switch len(bytes) {
	case 2:
		codePoint = rune(bytes[0]&0x1F)<<6 | rune(bytes[1]&0x3F)
		return codePoint >= 0x80
	case 3:
		codePoint = rune(bytes[0]&0x0F)<<12 | rune(bytes[1]&0x3F)<<6 | rune(bytes[2]&0x3F)
		return codePoint >= 0x800 && (codePoint < 0xD800 || codePoint >= 0xE000)
	default:
		codePoint = rune(bytes[0]&0x07)<<18 | rune(bytes[1]&0x3F)<<12 | rune(bytes[2]&0x3F)<<6 | rune(bytes[3]&0x3F)
		return codePoint >= 0x10000 && codePoint <= 0x10FFFF
	}
}
