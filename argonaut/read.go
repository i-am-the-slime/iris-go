package argonaut

import (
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
	Index map[string]int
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
