package foreignvalue

import (
	"math"
	"strconv"
	"sync"
	"unsafe"
)

// Yoga.JSON's readJSON and writeJSON at a type the compiler knows the whole
// codec of. The compiler emits one decoder and one encoder per type, which
// read the text straight into the program's Go values and write them straight
// out, without building the Foreign tree in between; these are their leaves.
//
// A decoder only has a fast path to offer: when the text does not decode,
// for whatever reason, Decode reports false and the program reads the text
// again the way Yoga.JSON does, which reports exactly Yoga.JSON's errors.

// A Decoder reads one JSON text front to back.
type Decoder struct {
	parser jsonParser
	// Chunks is where a reader that builds values of its own, such as
	// argonaut's Json, keeps the memory it hands them out of, for the whole text.
	Chunks any
}

// decodeFailure ends a decode whose text is JSON but not of the type.
type decodeFailure struct{}

// Decode is the value decode reads from the whole of payload, and whether
// payload was one JSON text of the type.
func Decode[T any](payload string, decode func(*Decoder) T) (value T, ok bool) {
	d := decoders.Get().(*Decoder)
	d.parser.input, d.parser.position = payload, 0
	defer func() {
		d.parser.input = ""
		decoders.Put(d)
		if failure := recover(); failure != nil {
			switch failure.(type) {
			case decodeFailure, jsonSyntaxError:
				var zero T
				value, ok = zero, false
			default:
				panic(failure)
			}
		}
	}()
	value = decode(d)
	d.parser.skipWhitespace()
	return value, d.parser.position == len(payload)
}

// decoders are the Decoders of finished decodes, each with the chunks its
// readers keep, for the next: a decode of a short text, such as one member a
// program's decoder hands to a typed one, then allocates nothing of its own.
var decoders = sync.Pool{New: func() any { return new(Decoder) }}

// Fail ends the decode: the text is not of the type.
func (d *Decoder) Fail() {
	panic(decodeFailure{})
}

// peek is the next byte after whitespace, or zero at the end. Most values
// follow their comma or colon directly, which it sees without a call.
func (d *Decoder) peek() byte {
	p := &d.parser
	if p.position < len(p.input) && p.input[p.position] > ' ' {
		return p.input[p.position]
	}
	return d.peekAfterWhitespace()
}

//go:noinline
func (d *Decoder) peekAfterWhitespace() byte {
	d.parser.skipWhitespace()
	return d.parser.peek()
}

// Object enters an object, reporting whether it has a member.
func (d *Decoder) Object() bool {
	return d.open('{', '}')
}

// Array enters an array, reporting whether it has an element.
func (d *Decoder) Array() bool {
	return d.open('[', ']')
}

func (d *Decoder) open(opening, closing byte) bool {
	if d.peek() != opening {
		d.Fail()
	}
	d.parser.position++
	if d.peek() == closing {
		d.parser.position++
		return false
	}
	return true
}

// Key reads a member's key and the colon after it. A key is short and
// plain, so it is scanned byte by byte here, and a colon right after it is
// taken without a call.
func (d *Decoder) Key() string {
	p := &d.parser
	if d.peek() != '"' {
		p.fail()
	}
	input := p.input
	for end := p.position + 1; end < len(input); end++ {
		c := input[end]
		if c == '"' {
			key := input[p.position+1 : end]
			if end+1 < len(input) && input[end+1] == ':' {
				p.position = end + 2
				return key
			}
			p.position = end + 1
			return d.colonAfter(key)
		}
		if c == '\\' || c < 0x20 {
			break
		}
	}
	return d.colonAfter(p.string())
}

// colonAfter reads the colon after a key, past whitespace.
func (d *Decoder) colonAfter(key string) string {
	p := &d.parser
	if d.peek() != ':' {
		p.fail()
	}
	p.position++
	return key
}

// MoreMembers moves past the comma before the next member, or reports the
// object's end.
func (d *Decoder) MoreMembers() bool {
	return d.more('}')
}

// MoreElements moves past the comma before the next element, or reports the
// array's end.
func (d *Decoder) MoreElements() bool {
	return d.more(']')
}

func (d *Decoder) more(closing byte) bool {
	switch d.peek() {
	case ',':
		d.parser.position++
		return true
	case closing:
		d.parser.position++
		return false
	}
	d.parser.fail()
	return false
}

// Null reads a null if one comes next.
func (d *Decoder) Null() bool {
	if d.peek() != 'n' {
		return false
	}
	d.parser.keyword("null")
	return true
}

// String is Foreign.readString.
func (d *Decoder) String() string {
	if d.peek() != '"' {
		d.Fail()
	}
	return d.parser.string()
}

// Number is Foreign.readNumber.
func (d *Decoder) Number() float64 {
	if c := d.peek(); c != '-' && (c < '0' || c > '9') {
		d.Fail()
	}
	return d.parser.numberValue()
}

// Int is Foreign.readInt: a Number that Data.Int.fromNumber accepts. A plain
// integer literal of up to fifteen digits is read as one without a float.
func (d *Decoder) Int() int {
	if value, ok := d.plainInt(); ok {
		return value
	}
	number := d.Number()
	if number != math.Trunc(number) || number < math.MinInt || number >= -math.MinInt {
		d.Fail()
	}
	return int(number)
}

// Boolean is Foreign.readBoolean.
func (d *Decoder) Boolean() bool {
	switch d.peek() {
	case 't':
		d.parser.keyword("true")
		return true
	case 'f':
		d.parser.keyword("false")
		return false
	}
	d.Fail()
	return false
}

// Skip reads a value nothing asks for, which must still be JSON.
func (d *Decoder) Skip() {
	d.parser.skip()
}

// An Encoder writes one JSON text as JSON.stringify does.
type Encoder struct {
	out []byte
}

// Encode is the text encode writes for value.
func Encode[T any](encode func(*Encoder, T), value T) string {
	e := &Encoder{}
	encode(e, value)
	return unsafe.String(unsafe.SliceData(e.out), len(e.out))
}

// Raw writes text that is already JSON, such as a quoted key and its colon.
func (e *Encoder) Raw(text string) {
	e.out = append(e.out, text...)
}

// Member writes a member's quoted key and colon, after a comma unless it is
// the object's first.
func (e *Encoder) Member(key string) {
	if e.out[len(e.out)-1] != '{' {
		e.out = append(e.out, ',')
	}
	e.out = append(e.out, key...)
}

// Key is Member for a key that is not quoted yet.
func (e *Encoder) Key(key string) {
	if e.out[len(e.out)-1] != '{' {
		e.out = append(e.out, ',')
	}
	e.out = appendJSONString(e.out, key)
	e.out = append(e.out, ':')
}

// String writes a quoted string.
func (e *Encoder) String(s string) {
	e.out = appendJSONString(e.out, s)
}

// Number writes a Number as Number::toString does, NaN and the infinities as
// null.
func (e *Encoder) Number(n float64) {
	w := jsonWriter{out: e.out}
	w.number(n)
	e.out = w.out
}

// Int writes an Int.
func (e *Encoder) Int(i int) {
	e.out = appendInt(e.out, i)
}

// Boolean writes true or false.
func (e *Encoder) Boolean(b bool) {
	if b {
		e.out = append(e.out, "true"...)
	} else {
		e.out = append(e.out, "false"...)
	}
}

func appendInt(out []byte, i int) []byte {
	if 0 <= i && i < 10 {
		return append(out, byte('0'+i))
	}
	return strconv.AppendInt(out, int64(i), 10)
}

// Peek is the first byte of the next value, after whitespace, or zero at the
// end: a reader of a value of any type chooses its reading by it.
func (d *Decoder) Peek() byte {
	return d.peek()
}

// plainInt reads an integer literal without fraction or exponent and with
// at most fifteen digits, which a float64 holds exactly, or reports that the
// next value is not one and reads nothing.
func (d *Decoder) plainInt() (int, bool) {
	c := d.peek()
	p := &d.parser
	input, at := p.input, p.position
	negative := c == '-'
	if negative {
		at++
	}
	start, value := at, 0
	for ; at < len(input) && at-start < 16; at++ {
		digit := input[at] - '0'
		if digit > 9 {
			break
		}
		value = value*10 + int(digit)
	}
	digits := at - start
	if digits == 0 || digits > 15 || (digits > 1 && input[start] == '0') {
		return 0, false
	}
	if at < len(input) {
		if next := input[at]; next == '.' || next == 'e' || next == 'E' || next-'0' <= 9 {
			return 0, false
		}
	}
	p.position = at
	if negative {
		return -value, true
	}
	return value, true
}

// Raw reads the next value as Skip does and is its text, for a reader that
// decodes it later or not at all.
func (d *Decoder) Raw() string {
	d.peek()
	start := d.parser.position
	d.parser.skip()
	return d.parser.input[start:d.parser.position]
}
