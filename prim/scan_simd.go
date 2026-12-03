//go:build goexperiment.simd && arm64

package prim

import (
	"math"
	"math/bits"
	"simd/archsimd"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
	"unsafe"
)

// With SIMD the string scans read sixteen bytes at a time through NEON
// (simd/archsimd, an experimental API; this follows Go 1.27.0). The code-unit
// walks start after a prefix of whole characters that is counted in code
// units and validated as UTF-8 in vector registers, and finish the rest a
// character at a time: the bytes after the last whole chunk, and the last
// code units before a limit. A string that holds invalid UTF-8 in that prefix
// is walked from its start, so that the walk's reading of invalid bytes stays
// the only one.

// wideCodeUnits is scalarWideCodeUnits, widening each run of ASCII sixteen
// bytes at a time.
func wideCodeUnits(text string, length int) (units []uint16, starts []int32) {
	units = make([]uint16, length)
	starts = make([]int32, length+1)
	bytes := stringBytes(text)
	unit := 0
	for offset := 0; offset < len(text); {
		if text[offset] < utf8.RuneSelf && offset+chunkSize <= len(text) {
			chunk := archsimd.LoadUint8x16(bytes[offset : offset+chunkSize])
			run := asciiRun(chunk)
			if run == chunkSize {
				widenAscii(chunk, units[unit:unit+chunkSize], starts[unit:unit+chunkSize], offset)
			} else {
				for at := range run {
					units[unit+at] = uint16(text[offset+at])
					starts[unit+at] = int32(offset + at)
				}
			}
			unit += run
			offset += run
			continue
		}
		r, size := utf8.DecodeRuneInString(text[offset:])
		if utf16.RuneLen(r) == 2 {
			high, low := utf16.EncodeRune(r)
			units[unit], units[unit+1] = uint16(high), uint16(low)
			starts[unit], starts[unit+1] = int32(offset), int32(offset)
			unit += 2
		} else {
			units[unit] = uint16(r)
			starts[unit] = int32(offset)
			unit++
		}
		offset += size
	}
	starts[length] = int32(len(text))
	return units, starts
}

// A chunk is one vector of bytes; a block is four, which runs of ASCII skip
// at once.
const (
	chunkSize = 16
	blockSize = 4 * chunkSize
)

// wholeCharacterPrefix is the longest prefix of s, in whole chunks less a
// character the last chunk cuts short, that holds at most limit code units,
// as its length in bytes and in code units; or no prefix, where those bytes
// are not valid UTF-8, or where s or the limit is shorter than a block and
// setting up the vectors would cost more than they save.
//
// A chunk adds a code unit for each byte that starts a character and another
// for each that starts a four-byte one, an astral character with two
// surrogates. The count is known only at the end of a run of chunks, so each
// run takes no more chunks than the limit still allows if every byte were a
// code unit. A run passes the limit only by cutting a four-byte character
// after its first byte, and then it is the last run, and the character is
// dropped.
func wholeCharacterPrefix(s string, limit int) (offset int, units int) {
	if min(len(s), limit) >= blockSize {
		offset, units = vectorPrefix(s, limit, countingUnits)
	}
	return offset, units
}

// wholeCodePointPrefix is wholeCharacterPrefix counted in code points, where
// an astral character counts once.
func wholeCodePointPrefix(s string, limit int) (offset int, points int) {
	if min(len(s), limit) >= blockSize {
		offset, points = vectorPrefix(s, limit, countingPoints)
	}
	return offset, points
}

// counting tells a prefix walk whether an astral character counts as its two
// surrogates or as one code point.
type counting bool

const (
	countingUnits  counting = true
	countingPoints counting = false
)

func vectorPrefix(s string, limit int, counts counting) (offset int, units int) {
	if limit >= len(s) {
		// No prefix of s holds more code units than bytes.
		limit = math.MaxInt
	}
	bytes := stringBytes(s)
	tables := loadUtf8Tables()
	var previous, unfinished, errors archsimd.Uint8x16
	for {
		chunks := min(limit-units, len(s)-offset) / chunkSize
		if chunks <= 0 {
			break
		}
		var counted archsimd.Uint8x16
		pending := 0
		end := offset + chunks*chunkSize
		for offset < end {
			if offset+blockSize <= end && asciiBlock(bytes[offset:offset+blockSize]) {
				errors = errors.Or(unfinished)
				unfinished = archsimd.Uint8x16{}
				run := blockSize
				for offset+run+2*blockSize <= end && asciiBlockPair(bytes[offset+run:offset+run+2*blockSize]) {
					run += 2 * blockSize
				}
				units += run
				offset += run
				previous = archsimd.LoadUint8x16(bytes[offset-chunkSize : offset])
				continue
			}
			for stop := min(offset+blockSize, end); offset < stop; offset += chunkSize {
				chunk := archsimd.LoadUint8x16(bytes[offset : offset+chunkSize])
				if chunk.ReduceMax() < utf8.RuneSelf {
					errors = errors.Or(unfinished)
					unfinished = archsimd.Uint8x16{}
					units += chunkSize
					previous = chunk
					continue
				}
				errors = errors.Or(tables.errors(chunk, previous))
				unfinished = chunk.SubSaturated(tables.lastCharacterStarts)
				counted = counted.Sub(maskBytes(chunk.BitsToInt8().Greater(tables.lastContinuation)))
				if counts == countingUnits {
					counted = counted.Sub(maskBytes(chunk.GreaterEqual(tables.fourByteStart)))
				}
				previous = chunk
				pending++
				if pending == maxPendingChunks {
					units += sumBytes(counted)
					counted = archsimd.Uint8x16{}
					pending = 0
				}
			}
		}
		units += sumBytes(counted)
	}
	if errors.ReduceMax() != 0 {
		return 0, 0
	}
	return beforeCutCharacter(s, offset, units, counts)
}

func asciiBlock(block []byte) bool {
	first := archsimd.LoadUint8x16(block[:chunkSize])
	second := archsimd.LoadUint8x16(block[chunkSize : 2*chunkSize])
	third := archsimd.LoadUint8x16(block[2*chunkSize : 3*chunkSize])
	fourth := archsimd.LoadUint8x16(block[3*chunkSize : blockSize])
	return first.Or(second).Or(third.Or(fourth)).ReduceMax() < utf8.RuneSelf
}

// asciiBlockPair is asciiBlock for two blocks at once, which a long run of
// ASCII checks with half the reductions.
func asciiBlockPair(blocks []byte) bool {
	blocks = blocks[:2*blockSize]
	first := archsimd.LoadUint8x16(blocks[0:16]).Or(archsimd.LoadUint8x16(blocks[16:32]))
	second := archsimd.LoadUint8x16(blocks[32:48]).Or(archsimd.LoadUint8x16(blocks[48:64]))
	third := archsimd.LoadUint8x16(blocks[64:80]).Or(archsimd.LoadUint8x16(blocks[80:96]))
	fourth := archsimd.LoadUint8x16(blocks[96:112]).Or(archsimd.LoadUint8x16(blocks[112:128]))
	return first.Or(second).Or(third.Or(fourth)).ReduceMax() < utf8.RuneSelf
}

// beforeCutCharacter moves the end of a valid prefix that ends inside a
// character back to that character's start.
func beforeCutCharacter(s string, offset int, units int, counts counting) (int, int) {
	for back := 1; back <= min(utf8.UTFMax-1, offset); back++ {
		b := s[offset-back]
		if b < utf8.RuneSelf {
			break
		}
		if b < 0xC0 {
			continue
		}
		if back < sequenceLength(b) {
			offset -= back
			units -= startedUnits(b, counts)
		}
		break
	}
	return offset, units
}

func sequenceLength(start byte) int {
	switch {
	case start < 0xE0:
		return 2
	case start < 0xF0:
		return 3
	default:
		return 4
	}
}

// startedUnits is what a byte that starts a character counts: one code point,
// or one code unit, or two for a four-byte character.
func startedUnits(start byte, counts counting) int {
	if counts == countingUnits && start >= 0xF0 {
		return 2
	}
	return 1
}

// A lane of the count grows by at most two a chunk, so it is summed before
// it can pass 255.
const maxPendingChunks = 127

func sumBytes(counted archsimd.Uint8x16) int {
	low := counted.ExtendLo8ToUint16()
	high := counted.InterleaveHi(archsimd.Uint8x16{}).ReshapeToUint16s()
	return int(low.Add(high).ReduceSum())
}

// maskBytes is 0xFF in each lane the mask holds and 0 elsewhere.
func maskBytes(mask archsimd.Mask8x16) archsimd.Uint8x16 {
	return mask.ToInt8x16().ToBits()
}

// asciiRun is the number of bytes the chunk starts with that are ASCII.
func asciiRun(chunk archsimd.Uint8x16) int {
	high := maskBytes(chunk.GreaterEqual(archsimd.BroadcastUint8x16(utf8.RuneSelf))).ReshapeToUint64s()
	if low := high.GetElem(0); low != 0 {
		return bits.TrailingZeros64(low) / 8
	}
	if upper := high.GetElem(1); upper != 0 {
		return 8 + bits.TrailingZeros64(upper)/8
	}
	return chunkSize
}

// widenAscii writes a chunk of ASCII text starting at offset as its code
// units, and for each its own offset.
func widenAscii(chunk archsimd.Uint8x16, units []uint16, starts []int32, offset int) {
	chunk.ExtendLo8ToUint16().Store(units[:8])
	chunk.InterleaveHi(archsimd.Uint8x16{}).ReshapeToUint16s().Store(units[8:16])
	first := archsimd.BroadcastInt32x4(int32(offset)).Add(archsimd.LoadInt32x4Array(&firstFourOffsets))
	four := archsimd.BroadcastInt32x4(4)
	for quarter := 0; quarter < chunkSize; quarter += 4 {
		first.Store(starts[quarter : quarter+4])
		first = first.Add(four)
	}
}

var firstFourOffsets = [4]int32{0, 1, 2, 3}

// stringBytes reads a string's bytes as a slice for vector loads, which take
// slices; nothing writes through it.
func stringBytes(s string) []byte {
	return unsafe.Slice(unsafe.StringData(s), len(s))
}

// UTF-8 is validated by classifying each pair of adjacent bytes through three
// table lookups, by the high nibble of the first, its low nibble and the high
// nibble of the second, whose AND is nonzero exactly where the pair is
// invalid; and by requiring a continuation byte two and three bytes after
// the start of a three- and four-byte character. This is the lookup algorithm
// of Keiser and Lemire, "Validating UTF-8 In Less Than One Instruction Per
// Byte" (2021), which accepts exactly what unicode/utf8 accepts.
const (
	tooShort     = 1 << 0 // a start or ASCII byte after a start byte
	tooLong      = 1 << 1 // a continuation byte after ASCII
	overlong3    = 1 << 2 // E0 followed by 80..9F
	tooLarge     = 1 << 3 // F4 followed by 90..BF, or F5..FF
	surrogate    = 1 << 4 // ED followed by A0..BF
	overlong2    = 1 << 5 // C0 or C1
	tooLarge1000 = 1 << 6 // F5..FF followed by 80..8F
	overlong4    = 1 << 6 // F0 followed by 80..8F
	twoContinues = 1 << 7 // a continuation byte after a continuation byte
	carry        = tooShort | tooLong | twoContinues
)

var firstHighNibble = [16]uint8{
	tooLong, tooLong, tooLong, tooLong, tooLong, tooLong, tooLong, tooLong,
	twoContinues, twoContinues, twoContinues, twoContinues,
	tooShort | overlong2,
	tooShort,
	tooShort | overlong3 | surrogate,
	tooShort | tooLarge | tooLarge1000 | overlong4,
}

var firstLowNibble = [16]uint8{
	carry | overlong3 | overlong2 | overlong4,
	carry | overlong2,
	carry,
	carry,
	carry | tooLarge,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000 | surrogate,
	carry | tooLarge | tooLarge1000,
	carry | tooLarge | tooLarge1000,
}

var secondHighNibble = [16]uint8{
	tooShort, tooShort, tooShort, tooShort, tooShort, tooShort, tooShort, tooShort,
	tooLong | overlong2 | twoContinues | overlong3 | tooLarge1000 | overlong4,
	tooLong | overlong2 | twoContinues | overlong3 | tooLarge,
	tooLong | overlong2 | twoContinues | surrogate | tooLarge,
	tooLong | overlong2 | twoContinues | surrogate | tooLarge,
	tooShort, tooShort, tooShort, tooShort,
}

// The largest byte that may stand at each position of a chunk with no
// character running past its end: three, two and one bytes from the end, no
// start of a four-, three- or two-byte character.
var lastCharacterStarts = [16]uint8{
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF,
	0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xEF, 0xDF, 0xBF,
}

type utf8Tables struct {
	firstHighNibble     archsimd.Uint8x16
	firstLowNibble      archsimd.Uint8x16
	secondHighNibble    archsimd.Uint8x16
	lastCharacterStarts archsimd.Uint8x16
	lowNibble           archsimd.Uint8x16
	lastContinuation    archsimd.Int8x16
	fourByteStart       archsimd.Uint8x16
	thirdByteStart      archsimd.Uint8x16
	fourthByteStart     archsimd.Uint8x16
	highBit             archsimd.Uint8x16
}

func loadUtf8Tables() utf8Tables {
	return utf8Tables{
		firstHighNibble:     archsimd.LoadUint8x16Array(&firstHighNibble),
		firstLowNibble:      archsimd.LoadUint8x16Array(&firstLowNibble),
		secondHighNibble:    archsimd.LoadUint8x16Array(&secondHighNibble),
		lastCharacterStarts: archsimd.LoadUint8x16Array(&lastCharacterStarts),
		lowNibble:           archsimd.BroadcastUint8x16(0x0F),
		lastContinuation:    archsimd.BroadcastInt8x16(-0x41), // 0xBF
		fourByteStart:       archsimd.BroadcastUint8x16(0xF0),
		thirdByteStart:      archsimd.BroadcastUint8x16(0xE0 - 0x80),
		fourthByteStart:     archsimd.BroadcastUint8x16(0xF0 - 0x80),
		highBit:             archsimd.BroadcastUint8x16(0x80),
	}
}

// errors is nonzero in each lane of chunk that is not valid UTF-8 after the
// chunk before it.
func (tables *utf8Tables) errors(chunk archsimd.Uint8x16, previous archsimd.Uint8x16) archsimd.Uint8x16 {
	before1 := chunk.ConcatShiftBytesRight(previous, chunkSize-1)
	before2 := chunk.ConcatShiftBytesRight(previous, chunkSize-2)
	before3 := chunk.ConcatShiftBytesRight(previous, chunkSize-3)
	pairs := tables.firstHighNibble.LookupOrZero(before1.ShiftAllRight(4)).
		And(tables.firstLowNibble.LookupOrZero(before1.And(tables.lowNibble))).
		And(tables.secondHighNibble.LookupOrZero(chunk.ShiftAllRight(4)))
	continues := before2.SubSaturated(tables.thirdByteStart).
		Or(before3.SubSaturated(tables.fourthByteStart)).
		And(tables.highBit)
	return continues.Xor(pairs)
}

// indexByteAfterASCII is strings.IndexByte(s, c), and the length of a prefix
// of s that is ASCII, all of the bytes before the one found where those are:
// a search through text that is all ASCII learns, in the same reads, that it
// can count the bytes before the match as its code units. It walks s two
// blocks at a time to the first that holds c or a byte beyond ASCII, both of
// which set the high bit of a lane, and looks for the first of those in them
// a block, then a byte, at a time. The blocks are read through array
// pointers, whose lengths spare the loop its bounds tests.
func indexByteAfterASCII(s string, c byte) (index int, ascii int) {
	if len(s) < blockSize {
		return strings.IndexByte(s, c), 0
	}
	rest := stringBytes(s)
	wanted := archsimd.BroadcastUint8x16(c)
	for len(rest) >= 2*blockSize && asciiBlockPairWithout((*[2 * blockSize]byte)(rest), wanted) {
		rest = rest[2*blockSize:]
	}
	if len(rest) >= blockSize && asciiBlockWithout((*[blockSize]byte)(rest), wanted) {
		rest = rest[blockSize:]
	}
	return indexByteAfterASCIIRun(s, c, len(s)-len(rest))
}

// asciiBlockWithout is asciiBlock where the block also holds no byte wanted.
func asciiBlockWithout(block *[blockSize]byte, wanted archsimd.Uint8x16) bool {
	return markedBlock(block, wanted).ReduceMax() < utf8.RuneSelf
}

// asciiBlockPairWithout is asciiBlockWithout for two blocks at once, with
// half the reductions.
func asciiBlockPairWithout(blocks *[2 * blockSize]byte, wanted archsimd.Uint8x16) bool {
	first := markedBlock((*[blockSize]byte)(blocks[:blockSize]), wanted)
	second := markedBlock((*[blockSize]byte)(blocks[blockSize:]), wanted)
	return first.Or(second).ReduceMax() < utf8.RuneSelf
}

// markedBlock has the high bit set in a lane where one of the block's chunks
// holds wanted or a byte beyond ASCII.
func markedBlock(block *[blockSize]byte, wanted archsimd.Uint8x16) archsimd.Uint8x16 {
	first := archsimd.LoadUint8x16Array((*[chunkSize]byte)(block[0:16]))
	second := archsimd.LoadUint8x16Array((*[chunkSize]byte)(block[16:32]))
	third := archsimd.LoadUint8x16Array((*[chunkSize]byte)(block[32:48]))
	fourth := archsimd.LoadUint8x16Array((*[chunkSize]byte)(block[48:64]))
	matches := maskBytes(first.Equal(wanted)).Or(maskBytes(second.Equal(wanted))).
		Or(maskBytes(third.Equal(wanted)).Or(maskBytes(fourth.Equal(wanted))))
	return first.Or(second).Or(third.Or(fourth)).Or(matches)
}

// indexByteAfterASCIIRun finishes indexByteAfterASCII from a prefix of s,
// ascii bytes long, that holds neither c nor a byte beyond ASCII: eight bytes
// at a time up to the first of those, which is near, and from there through
// strings.IndexByte.
func indexByteAfterASCIIRun(s string, c byte, ascii int) (int, int) {
	for ; ascii+8 <= len(s); ascii += 8 {
		if stops := asciiOtherThan(eightBytes(s, ascii), c); stops != 0 {
			ascii += bits.TrailingZeros64(stops) / 8
			break
		}
	}
	for ascii < len(s) && s[ascii] < utf8.RuneSelf && s[ascii] != c {
		ascii++
	}
	if ascii < len(s) && s[ascii] == c {
		return ascii, ascii
	}
	index := strings.IndexByte(s[ascii:], c)
	if index < 0 {
		return -1, ascii
	}
	return ascii + index, ascii
}

// asciiOtherThan has the high bit set in the lowest byte of word that is c or
// beyond ASCII, and maybe in bytes above it, and is 0 where there is none.
func asciiOtherThan(word uint64, c byte) uint64 {
	const ones, highBits = 0x0101010101010101, 0x8080808080808080
	differences := word ^ ones*uint64(c)
	return (differences-ones)&^differences&highBits | word&highBits
}

// caseMappedASCIIPrefixSum adds up the bytes of the longest prefix of s, in
// whole runs of chunks, that is ASCII, each byte from first to last raised by
// shift, and tells how long that prefix is. Two chunks of ASCII add up in
// their byte lanes without a carry, which then widen into lanes twice as
// wide; a run is summed up only once all of it is known to be ASCII.
func caseMappedASCIIPrefixSum(s string, first byte, last byte, shift int) (sum int, length int) {
	bytes := stringBytes(s)
	from := archsimd.BroadcastUint8x16(first)
	span := archsimd.BroadcastUint8x16(last - first)
	for {
		pairs := min((len(s)-length)/(2*chunkSize), maxSummedChunkPairs)
		if pairs == 0 {
			return sum, length
		}
		var seen, letters archsimd.Uint8x16
		var lows, highs archsimd.Uint16x8
		end := length + pairs*2*chunkSize
		for at := length; at < end; at += 2 * chunkSize {
			pair := bytes[at : at+2*chunkSize]
			one := archsimd.LoadUint8x16(pair[:chunkSize])
			other := archsimd.LoadUint8x16(pair[chunkSize:])
			seen = seen.Or(one.Or(other))
			letters = letters.Sub(maskBytes(one.Sub(from).LessEqual(span)).Add(maskBytes(other.Sub(from).LessEqual(span))))
			both := one.Add(other)
			lows = lows.Add(both.ExtendLo8ToUint16())
			highs = highs.Add(both.InterleaveHi(archsimd.Uint8x16{}).ReshapeToUint16s())
		}
		if seen.ReduceMax() >= utf8.RuneSelf {
			return sum, length
		}
		sum += sumUint16s(lows.Add(highs)) + shift*sumBytes(letters)
		length = end
	}
}

// A run of chunk pairs is short enough that text which turns out not to be
// ASCII is not summed far past where it stops being so. Its lanes are far
// from full: a byte lane of letters grows by up to two a pair, and the two
// wide lanes of sums together by up to 2 × 254.
const maxSummedChunkPairs = 16

func sumUint16s(lanes archsimd.Uint16x8) int {
	return int(lanes.ExtendLo4ToUint32().Add(lanes.HiToLo().ExtendLo4ToUint32()).ReduceSum())
}
