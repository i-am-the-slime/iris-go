package argonaut

import (
	"math"

	"github.com/i-am-the-slime/iris-go/foreignvalue"
	"github.com/i-am-the-slime/iris-go/object"
)

// Read is the Json of the next value a typed decoder comes to: a value whose
// type has a decoder the program wrote itself, which takes a Json. The cells
// of all the values one decoder reads come out of the same chunks.
func Read(d *foreignvalue.Decoder) Json {
	chunks, _ := d.Chunks.(*arena)
	if chunks == nil {
		chunks = &arena{}
		d.Chunks = chunks
	}
	return chunks.read(d)
}

// parseFast is the Json of a whole text, and whether it is JSON.
func parseFast(text string) (Json, bool) {
	return foreignvalue.Decode(text, func(d *foreignvalue.Decoder) Json {
		chunks := arena{}
		return chunks.read(d)
	})
}

type table = struct {
	Index object.Index
	Ints  int
	Keys  []string
	Vals  []Json
}

// An arena hands out the cells of parsed values from chunks, so that a parse
// allocates a few chunks rather than every number, string, array and object
// on its own. A cell keeps its whole chunk alive.
type arena struct {
	numbers []numberCell
	strings []stringCell
	arrays  []arrayCell
	tables  []table
	values  []Json
	keys    []string
	// pending are the members of the arrays and objects being read,
	// innermost last.
	pendingValues []Json
	pendingKeys   []string
	// shallow is whether the arrays and objects inside the one being read
	// stay text (`rawCell`).
	shallow bool
	raws    []rawCell
}

const (
	firstChunk = 16
	lastChunk  = 2048
)

// room is a chunk with room for n more cells: s itself, or a new one.
func room[T any](s []T, n int) []T {
	if cap(s)-len(s) >= n {
		return s
	}
	size := min(max(2*cap(s), firstChunk), lastChunk)
	return make([]T, 0, max(size, n))
}

func (a *arena) read(d *foreignvalue.Decoder) Json {
	switch d.Peek() {
	case '{', '[':
		if a.shallow {
			a.raws = room(a.raws, 1)
			a.raws = append(a.raws, rawCell{d.Raw()})
			return &a.raws[len(a.raws)-1]
		}
	}
	switch d.Peek() {
	case '{':
		return a.object(d)
	case '[':
		return a.array(d)
	case '"':
		a.strings = room(a.strings, 1)
		a.strings = append(a.strings, stringCell{d.String()})
		return &a.strings[len(a.strings)-1]
	case 't', 'f':
		return jsonBoolean(d.Boolean())
	case 'n':
		if d.Null() {
			return nil
		}
	}
	a.numbers = room(a.numbers, 1)
	a.numbers = append(a.numbers, numberCell{d.Number()})
	return &a.numbers[len(a.numbers)-1]
}

func (a *arena) array(d *foreignvalue.Decoder) Json {
	start := len(a.pendingValues)
	if d.Array() {
		for more := true; more; more = d.MoreElements() {
			value := a.read(d)
			a.pendingValues = append(a.pendingValues, value)
		}
	}
	a.arrays = room(a.arrays, 1)
	a.arrays = append(a.arrays, arrayCell{a.takeValues(start)})
	return &a.arrays[len(a.arrays)-1]
}

func (a *arena) object(d *foreignvalue.Decoder) Json {
	start := len(a.pendingKeys)
	if d.Object() {
		for more := true; more; more = d.MoreMembers() {
			key := d.Key()
			value := a.read(d)
			a.pendingKeys = append(a.pendingKeys, key)
			a.pendingValues = append(a.pendingValues, value)
		}
	}
	count := len(a.pendingKeys) - start
	keys := a.pendingKeys[start:]
	values := a.pendingValues[len(a.pendingValues)-count:]
	if repeats(keys) {
		// JSON.parse keeps a repeated key's first place and last value.
		table := object.FromEntries(keys, values)
		a.pendingKeys = a.pendingKeys[:start]
		clear(values)
		a.pendingValues = a.pendingValues[:len(a.pendingValues)-count]
		return jsonObject{table}
	}
	a.keys = room(a.keys, count)
	ownKeys := append(a.keys[len(a.keys):len(a.keys)], keys...)
	a.keys = a.keys[:len(a.keys)+count]
	a.pendingKeys = a.pendingKeys[:start]
	a.tables = room(a.tables, 1)
	a.tables = append(a.tables, table{})
	table := &a.tables[len(a.tables)-1]
	object.Adopt(table, ownKeys[:count:count], a.takeValues(len(a.pendingValues)-count))
	return jsonObject{table}
}

// takeValues moves the pending values from start on into a chunk.
func (a *arena) takeValues(start int) []Json {
	count := len(a.pendingValues) - start
	if count == 0 {
		return []Json{}
	}
	a.values = room(a.values, count)
	at := len(a.values)
	a.values = append(a.values, a.pendingValues[start:]...)
	clear(a.pendingValues[start:])
	a.pendingValues = a.pendingValues[:start]
	return a.values[at : at+count : at+count]
}

// repeats is whether a key comes twice.
func repeats(keys []string) bool {
	if len(keys) <= 16 {
		for i := 1; i < len(keys); i++ {
			for _, earlier := range keys[:i] {
				if earlier == keys[i] {
					return true
				}
			}
		}
		return false
	}
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if _, ok := seen[key]; ok {
			return true
		}
		seen[key] = struct{}{}
	}
	return false
}

// ReadMembers is Read of an object or array whose own members are values,
// but whose members that are arrays or objects stay text until something
// looks into them: a decoder the program wrote usually reads a few members
// and hands the rest to typed decoders, which read the text (`RawText`).
func ReadMembers(d *foreignvalue.Decoder) Json {
	chunks, _ := d.Chunks.(*arena)
	if chunks == nil {
		chunks = &arena{}
		d.Chunks = chunks
	}
	return chunks.readMembers(d)
}

func (a *arena) readMembers(d *foreignvalue.Decoder) Json {
	switch d.Peek() {
	case '{':
		a.shallow = true
		defer func() { a.shallow = false }()
		return a.object(d)
	case '[':
		a.shallow = true
		defer func() { a.shallow = false }()
		return a.array(d)
	}
	return a.read(d)
}

// A rawCell is an array or object of a shallow read, as its text, which is
// JSON. Looking into it reads it, shallowly again.
type rawCell struct{ text string }

func (*rawCell) json() {}

// resolve is the value itself in place of the text of a raw one.
func resolve(value Json) Json {
	if value == presentNull {
		return nil
	}
	raw, ok := value.(*rawCell)
	if !ok {
		return value
	}
	read, ok := foreignvalue.Decode(raw.text, func(d *foreignvalue.Decoder) Json {
		return (&arena{}).readMembers(d)
	})
	if !ok {
		panic("argonaut: a raw value that is not JSON")
	}
	return read
}

// RawText is the text of a value a shallow read left as text, which a typed
// decoder can read straight into its type.
func RawText(value Json) (string, bool) {
	raw, ok := value.(*rawCell)
	if !ok {
		return "", false
	}
	return raw.text, true
}

// ObjectTable is the table of an object, shared rather than copied: a
// `decodeJson` to `Object Json` has nothing to decode in its values.
func ObjectTable(value Json) (Object, bool) {
	object, ok := resolve(value).(jsonObject)
	return object.table, ok
}

// ReadMember is Read of one member of an object a program's own decoder
// looks up: a number, string, boolean or null itself, an array or object as
// its text, for the typed decoder the program hands it to.
func ReadMember(d *foreignvalue.Decoder) Json {
	chunks, _ := d.Chunks.(*arena)
	if chunks == nil {
		chunks = &arena{}
		d.Chunks = chunks
	}
	chunks.shallow = true
	value := chunks.read(d)
	chunks.shallow = false
	if value == nil {
		return presentNull
	}
	return value
}

// presentNull is a null member, which is there, unlike a member an object
// does not have. Looking into it, it is null.
var presentNull Json = &nullCell{}

type nullCell struct{}

func (*nullCell) json() {}

// Member is a member ReadMember read, and whether the object had it. The
// object stands in for the one the program's decoder would have looked up.
func Member[O any](value Json, _ O) (Json, bool) {
	return value, value != nil
}

// AsString is the string a Json is, for `decodeJson` to a String.
func AsString(value Json) (string, bool) {
	text, ok := resolve(value).(jsonString)
	if !ok {
		return "", false
	}
	return text.value, true
}

// AsNumber is the number a Json is, for `decodeJson` to a Number.
func AsNumber(value Json) (float64, bool) {
	number, ok := resolve(value).(jsonNumber)
	if !ok {
		return 0, false
	}
	return number.value, true
}

// AsInt is the number a Json is when Data.Int.fromNumber takes it, for
// `decodeJson` to an Int.
func AsInt(value Json) (int, bool) {
	number, ok := AsNumber(value)
	if !ok || number != math.Trunc(number) || number < math.MinInt || number >= -math.MinInt {
		return 0, false
	}
	return int(number), true
}

// AsBoolean is the boolean a Json is, for `decodeJson` to a Boolean.
func AsBoolean(value Json) (bool, bool) {
	boolean, ok := resolve(value).(jsonBoolean)
	return bool(boolean), ok
}

// IsKind is whether a Json is one of the kinds whose bits are set, in the
// order of `_caseJson`'s cases: null, boolean, number, string, array, object.
func IsKind(value Json, kinds int) bool {
	return kinds&(1<<rank(value)) != 0
}

// Decoded stands for a member a program's object decoder reads, that was
// decoded to the one type the decoder reads it as while the object was read.
var Decoded Json = &nullCell{}

// Kept is the value a member was decoded to early; the member goes along so
// that the code that would have decoded it still names it.
func Kept[T any](_ Json, value T) T {
	return value
}
