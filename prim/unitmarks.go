package prim

import (
	"sync/atomic"
	"unicode/utf8"
	"unsafe"
)

// A program that takes, drops, slices or indexes a long string at code units
// far from its start, as a tokenizer cutting tokens out of its whole source
// does, would walk the string from its start at every call. The walks below
// remember, for each long string they walked far into, where in it every
// 64th code unit lies, so that the next walk into the same text starts at
// most 64 code units before where it is going.
//
// The marks are kept by the address the text starts at: every string starting
// there and still alive is a prefix of one text, or that text a prefix of it,
// and they agree on the bytes they share. The marks keep their text alive, so
// no other string can come to start at that address while they are kept.

// unitMarks is how far a walk got into text: its first ascii bytes are ASCII,
// marks lie beyond them, and the walk stopped at a character boundary, at
// walkedOffset after walkedUnits code units, every byte before which is
// valid UTF-8.
type unitMarks struct {
	text         string
	ascii        int
	marks        []unitMark
	walkedOffset int
	walkedUnits  int
	// stuck is set when the walk stopped at a byte that is not valid UTF-8,
	// past which the marks cannot go.
	stuck bool
}

// unitMark is the first character boundary at or past a multiple of
// markEvery code units.
type unitMark struct {
	offset int
	units  int
}

const (
	markEvery = 64
	// markedFrom is the fewest code units a walk must go into a string, and
	// markedTextFrom the fewest bytes the string must have, before the walk
	// is worth remembering.
	markedFrom     = 256
	markedTextFrom = 1024
	markedPairs    = 32
)

var markedTexts [markedPairs][2]atomic.Pointer[unitMarks]

// markedPrefix is a prefix of s of whole, valid characters with at most n
// code units, as wholeCharacterPrefix gives, read off the marks of s's text
// when a walk this far into a string this long is worth marking.
func markedPrefix(s string, n int) (offset int, units int) {
	if n < markedFrom || len(s) < markedTextFrom {
		return wholeCharacterPrefix(s, n)
	}
	pair := markedPair(s)
	marked := pair[0].Load()
	if !marked.startsWith(s) {
		if second := pair[1].Load(); second.startsWith(s) {
			marked = second
		} else {
			marked = nil
		}
	}
	if marked == nil || marked.wantsWalking(s, n) {
		marked = marked.walkedTo(s, n)
		if first := pair[0].Load(); first != marked {
			pair[1].Store(first)
			pair[0].Store(marked)
		}
	}
	return marked.prefix(len(s), n)
}

func markedPair(s string) *[2]atomic.Pointer[unitMarks] {
	start := uint64(uintptr(unsafe.Pointer(unsafe.StringData(s))))
	return &markedTexts[start*0x9E3779B97F4A7C15>>(64-5)]
}

func (marked *unitMarks) startsWith(s string) bool {
	return marked != nil && unsafe.StringData(marked.text) == unsafe.StringData(s)
}

// wantsWalking tells whether the marks stop short of code unit n of s, where
// a walk could take them further.
func (marked *unitMarks) wantsWalking(s string, n int) bool {
	return n > marked.walkedUnits && len(s) > marked.walkedOffset && !marked.stuck
}

// walkedTo is marks of s reaching at least code unit n, or the end of s,
// carried on from marked (nil for none). They reach twice as far as before at
// least, so that a program stepping through a text a little further each time
// walks it about once in all.
func (marked *unitMarks) walkedTo(s string, n int) *unitMarks {
	next := &unitMarks{text: s}
	if marked != nil {
		if len(marked.text) > len(s) {
			next.text = marked.text
		}
		next.ascii, next.walkedOffset, next.walkedUnits = marked.ascii, marked.walkedOffset, marked.walkedUnits
		next.marks = marked.marks[:len(marked.marks):len(marked.marks)]
	}
	target := max(n, 2*next.walkedUnits)
	text := next.text
	offset, units := next.walkedOffset, next.walkedUnits
	if len(next.marks) == 0 && offset == next.ascii {
		for offset+8 <= len(text) && units+8 <= target && allAscii(eightBytes(text, offset)) {
			offset += 8
			units += 8
		}
		for offset < len(text) && units < target && text[offset] < utf8.RuneSelf {
			offset++
			units++
		}
		next.ascii = offset
	}
	nextMark := (units/markEvery + 1) * markEvery
	for offset < len(text) && units < target {
		size, count := 1, 1
		if text[offset] >= utf8.RuneSelf {
			r, width := DecodeRune(text[offset:])
			if r == utf8.RuneError && width == 1 {
				next.stuck = true
				break
			}
			size, count = width, codeUnitCount(r)
		}
		offset += size
		units += count
		if units >= nextMark {
			next.marks = append(next.marks, unitMark{offset: offset, units: units})
			nextMark = (units/markEvery + 1) * markEvery
		}
	}
	next.walkedOffset, next.walkedUnits = offset, units
	return next
}

// prefix is the furthest marked boundary with at most n code units that lies
// within the first length bytes of the text.
func (marked *unitMarks) prefix(length int, n int) (offset int, units int) {
	if n <= marked.ascii && n <= length {
		return n, n
	}
	if n >= marked.walkedUnits && marked.walkedOffset <= length {
		return marked.walkedOffset, marked.walkedUnits
	}
	offset, units = min(marked.ascii, length), min(marked.ascii, length)
	// The mark for multiple k lies at k*markEvery code units or one past it.
	index := n/markEvery - marked.ascii/markEvery - 1
	for index = min(index, len(marked.marks)-1); index >= 0; index-- {
		mark := marked.marks[index]
		if mark.units <= n && mark.offset <= length {
			return mark.offset, mark.units
		}
	}
	return offset, units
}

// A loop that indexes a long text may run a few steps from a position far
// into it, as a tokenizer's loop over one token does, so viewing the text
// anew each time the loop starts would walk all of it for every token. The
// views of long texts are therefore made once: their ASCII-ness is read off
// the marks, and a wide view is kept for the next loop over the same text.

// longASCIIText is ASCIIText for a text of at least markedTextFrom bytes. A
// walk to its end counts a code unit per byte only when every byte is ASCII.
//
//go:noinline
func longASCIIText(text string) string {
	if _, units := markedPrefix(text, len(text)); units == len(text) {
		return text
	}
	return ""
}

// viewedTexts are the wide views of long texts made last, kept by the address
// each text starts at.
var viewedTexts [viewedPairs][2]atomic.Pointer[CodeUnitsView]

const viewedPairs = 8

// longUTF16 is UTF16 for a text of at least markedTextFrom bytes.
func longUTF16(text string) CodeUnitsView {
	if ascii := longASCIIText(text); len(ascii) == len(text) {
		return CodeUnitsView{text: text, asciiLength: uint(len(text)), form: asciiForm, length: len(text)}
	}
	start := uint64(uintptr(unsafe.Pointer(unsafe.StringData(text))))
	pair := &viewedTexts[start*0x9E3779B97F4A7C15>>(64-3)]
	for way := range pair {
		if viewed := pair[way].Load(); viewed != nil && len(viewed.text) == len(text) &&
			unsafe.StringData(viewed.text) == unsafe.StringData(text) {
			return *viewed
		}
	}
	viewed := viewUTF16(text)
	pair[1].Store(pair[0].Load())
	pair[0].Store(&viewed)
	return viewed
}
