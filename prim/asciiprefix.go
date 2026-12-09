package prim

import (
	"sync/atomic"
	"unicode/utf8"
	"unsafe"
)

// A parser or lexer keeps its whole input and reads it at one position after
// another, with charAt i s for the same s every time. Finding code unit i
// means knowing that the bytes before it are ASCII, which reading them anew
// at every call makes a walk from the start of s for every character read.
// The prefixes below remember, for the texts read at positions past the
// first few bytes lately, how many of their first bytes are known to be
// ASCII, so that reading such a text anywhere within that prefix is a lookup.
//
// They are kept by the address the text starts at, as the marks of
// unitmarks.go are: every string starting there and still alive is a prefix
// of one text, or that text a prefix of it, and they agree on the bytes they
// share. A kept prefix holds its text alive, so no other string can come to
// start at that address while it is kept.

const (
	asciiPrefixPairs = 32
	// asciiScannedBelow is the position below which reading the bytes before
	// it costs less than looking up and learning a prefix.
	asciiScannedBelow = 64
)

// asciiPrefixes hold, for each text, a prefix of it that is all ASCII.
var asciiPrefixes [asciiPrefixPairs][2]atomic.Pointer[string]

// firstSixteenASCII tells cheaply, for i among the first sixteen bytes of s,
// that the bytes of s through i are ASCII, by finding all sixteen ASCII.
func firstSixteenASCII(s string, i int) bool {
	return i < 16 && len(s) >= 16 && allAscii(wordAt(s, 0)|wordAt(s, 8))
}

// asciiThrough tells whether the bytes of s up to and including i, which lies
// within s, are ASCII. Up to asciiScannedBelow it reads them, which costs
// less than remembering them; past it the prefix kept for s's text tells,
// learnt further when it falls short.
func asciiThrough(s string, i int) bool {
	if i < 7 {
		return asciiPrefixScan(s, i+1)
	}
	if i < asciiScannedBelow {
		words := wordAt(s, i-7)
		for at := 0; at < i-7; at += 8 {
			words |= wordAt(s, at)
		}
		return allAscii(words)
	}
	known := asciiPrefixPair(s)[0].Load()
	if known != nil && unsafe.StringData(*known) == unsafe.StringData(s) {
		if i < len(*known) {
			return true
		}
		if len(*known) < len(s) && s[len(*known)] >= utf8.RuneSelf {
			return false
		}
	}
	return learnASCIIThrough(s, i)
}

// asciiPrefixScan tells whether s[:n] is ASCII, reading it a word at a time;
// the last word may overlap the one before it.
func asciiPrefixScan(s string, n int) bool {
	if n < 8 {
		if len(s) >= 8 {
			return allAscii(wordAt(s, 0) << (64 - 8*n))
		}
		for _, c := range []byte(s[:n]) {
			if c >= utf8.RuneSelf {
				return false
			}
		}
		return true
	}
	words := wordAt(s, n-8)
	for at := 0; at < n-8; at += 8 {
		words |= wordAt(s, at)
	}
	return allAscii(words)
}

// wordAt is the eight bytes of s from at, which the caller keeps within s,
// as one little-endian word.
func wordAt(s string, at int) uint64 {
	return *(*uint64)(unsafe.Add(unsafe.Pointer(unsafe.StringData(s)), at))
}

// learnASCIIThrough is asciiThrough past the prefix kept for s's text. It
// reads the bytes of s on from the prefix known for its text to past i,
// twice as far as known before at least, so that a program reading a text a
// little further each time reads it about once in all.
// A text is remembered from the second time it is read past the bytes worth
// scanning, so that a program reading many texts once each, far into them,
// remembers none of them.
//
//go:noinline
func learnASCIIThrough(s string, i int) bool {
	pair := asciiPrefixPair(s)
	known := 0
	first, second := pair[0].Load(), pair[1].Load()
	if second != nil && unsafe.StringData(*second) == unsafe.StringData(s) {
		first, second = second, first
	}
	if first != nil && unsafe.StringData(*first) == unsafe.StringData(s) {
		known = min(len(*first), len(s))
		if i < known || s[known] >= utf8.RuneSelf {
			if pair[0].Load() != first {
				pair[1].Store(second)
				pair[0].Store(first)
			}
			return i < known
		}
	} else if !secondVisit(s) {
		return asciiPrefixFrom(s, 0, i+1) > i
	} else {
		first, second = nil, first
	}
	ascii := asciiPrefixFrom(s, known, min(len(s), max(i+1, 2*known)))
	if ascii > known {
		prefix := s[:ascii]
		first = &prefix
	}
	if first != nil {
		pair[1].Store(second)
		pair[0].Store(first)
	}
	return i < ascii
}

// asciiPrefixFrom is the length of the ASCII prefix of s[:end], given that
// s[:from] is ASCII.
func asciiPrefixFrom(s string, from int, end int) int {
	at := from
	for at+8 <= end && allAscii(eightBytes(s, at)) {
		at += 8
	}
	for at < end && s[at] < utf8.RuneSelf {
		at++
	}
	return at
}

// knownASCIIPrefix is how many of the first bytes of s are known to be ASCII
// without reading any.
func knownASCIIPrefix(s string) int {
	pair := asciiPrefixPair(s)
	for way := range pair {
		if known := pair[way].Load(); known != nil && unsafe.StringData(*known) == unsafe.StringData(s) {
			return min(len(*known), len(s))
		}
	}
	return 0
}

func asciiPrefixPair(s string) *[2]atomic.Pointer[string] {
	start := uint64(uintptr(unsafe.Pointer(unsafe.StringData(s))))
	return &asciiPrefixes[start*0x9E3779B97F4A7C15>>(64-5)]
}

// visitedTexts are the addresses of the texts read past the bytes worth
// scanning lately, one for each pair of kept prefixes. An address only
// decides whether a text is worth remembering, so it need not keep the text
// alive.
var visitedTexts [asciiPrefixPairs]atomic.Uintptr

// secondVisit tells whether s's text was the last one read past the bytes
// worth scanning among those kept with it, and notes it as that text.
func secondVisit(s string) bool {
	start := uintptr(unsafe.Pointer(unsafe.StringData(s)))
	visited := &visitedTexts[uint64(start)*0x9E3779B97F4A7C15>>(64-5)]
	return visited.Swap(start) == start
}
