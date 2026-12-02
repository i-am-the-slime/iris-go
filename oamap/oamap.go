// Package oamap is a Data.Map of String or product keys that one owner changes in place, as the
// compiler's Go maps are changed: an open-addressed table of the entries' positions, the entries
// themselves kept together in the order they came, and their order by key sorted once a walk asks
// for it and kept until the next write.
//
// A key is hashed once by the hash it is made with, cheaper than Go's own for short Strings and
// for records of an Int and a String, and found by linear probing over the stored hashes. This
// follows gopurs's ordStrOAMap and ordTupleISOAMap (see THIRD_PARTY_NOTICES).
//
// A map of at most [smallSize] entries has no table: its keys are compared one after another,
// which costs less than hashing them, and it is made without the table's allocations. Objects
// such as `Map.fromFoldable [ "name" /\ name, "email" /\ email ]` are such maps.
package oamap

import (
	"iter"
	"slices"
	"unsafe"

	"github.com/i-am-the-slime/iris-go/prim"
)

// Map holds its entries at positions 0 to len(keys)-1; a slot holds a position plus one, or 0
// where it is empty. A map without slots is small ([smallSize]): it has no hashes either.
type Map[K comparable, V any] struct {
	hash func(K) uint32
	// strings tells that the keys are Strings, which String hashes without a call through hash.
	strings bool
	compare func(K, K) int
	// arrange sorts positions by their keys faster than compare does, when it is not nil.
	arrange func(keys []K, order []int32)
	keys    []K
	values  []V
	hashes  []uint32
	// slots hold an entry's hash in their high half and its position plus one in their low half.
	slots []uint64
	// order holds the positions in ascending order of their keys, nil when a write made it
	// stale.
	order []int32
	// taken is the position plus one of the entry the last Take found, 0 when there is none or a
	// Delete may have moved it, and takenKey the key it was found by: PutBack of that key stores
	// there without a search.
	taken    int
	takenKey K
}

// New answers an empty map whose keys hash and compare as given.
func New[K comparable, V any](hash func(K) uint32, compare func(K, K) int) *Map[K, V] {
	return &Map[K, V]{hash: hash, compare: compare}
}

// smallSize is the most entries a map holds without a table.
const smallSize = 8

// NewSized answers an empty map with room for as many entries.
func NewSized[K comparable, V any](hash func(K) uint32, compare func(K, K) int, size int) *Map[K, V] {
	m := New[K, V](hash, compare)
	if size <= smallSize {
		m.keys, m.values = make([]K, 0, size), make([]V, 0, size)
		return m
	}
	m.grow(size)
	return m
}

func (m *Map[K, V]) Len() int {
	if m == nil {
		return 0
	}
	return len(m.keys)
}

// find answers the slot of the key, or of the empty slot where it would go, and whether it is
// there.
func (m *Map[K, V]) find(key K, hash uint32) (int, bool) {
	mask := len(m.slots) - 1
	for slot := int(hash) & mask; ; slot = (slot + 1) & mask {
		held := m.slots[slot]
		if held == 0 {
			return slot, false
		}
		if uint32(held>>32) == hash && m.keys[position(held)-1] == key {
			return slot, true
		}
	}
}

// at answers the position of the key, and whether it is there.
func (m *Map[K, V]) at(key K) (int, bool) {
	if m.slots == nil {
		return m.smallFind(key)
	}
	slot, found := m.find(key, m.hashOf(key))
	return position(m.slots[slot]) - 1, found
}

// smallFind answers the position of the key in a small map, and whether it is there.
func (m *Map[K, V]) smallFind(key K) (int, bool) {
	for at := range m.keys {
		if m.keys[at] == key {
			return at, true
		}
	}
	return 0, false
}

func (m *Map[K, V]) Lookup(key K) (V, bool) {
	if m == nil || len(m.keys) == 0 {
		var none V
		return none, false
	}
	at, found := m.at(key)
	if !found {
		var none V
		return none, false
	}
	return m.values[at], true
}

// Take is Lookup of a value the program writes back under the same key, or drops with the map:
// it keeps the entry's position, so that PutBack of the key stores there without hashing the key
// again.
func (m *Map[K, V]) Take(key K) (V, bool) {
	if m == nil || len(m.keys) == 0 {
		var none V
		return none, false
	}
	at, found := m.at(key)
	if !found {
		m.taken = 0
		var none V
		return none, false
	}
	m.taken, m.takenKey = at+1, key
	return m.values[m.taken-1], true
}

func (m *Map[K, V]) Member(key K) bool {
	_, found := m.Lookup(key)
	return found
}

func (m *Map[K, V]) Get(key K) V {
	value, _ := m.Lookup(key)
	return value
}

// PutBack stores the value where the last Take found the key, when given the very key Take was,
// and answers whether it did: `if !m.PutBack(key, value) { m.Insert(key, value) }` writes back
// what Take found with one search. Small enough to inline, so that the value is stored where its
// type is known.
func (m *Map[K, V]) PutBack(key K, value V) bool {
	taken := m.taken
	if taken == 0 || !m.wasTaken(key) {
		return false
	}
	m.taken = 0
	m.values[taken-1] = value
	return true
}

// wasTaken tells whether the key is the one Take was given last: the very String, without
// reading its bytes, or an equal key of another type.
func (m *Map[K, V]) wasTaken(key K) bool {
	if m.strings {
		given, taken := *(*string)(unsafe.Pointer(&key)), *(*string)(unsafe.Pointer(&m.takenKey))
		return len(given) == len(taken) && unsafe.StringData(given) == unsafe.StringData(taken)
	}
	return key == m.takenKey
}

// Insert stores the value under the key.
func (m *Map[K, V]) Insert(key K, value V) {
	if m.slots == nil {
		if at, found := m.smallFind(key); found {
			m.values[at] = value
			return
		}
		if len(m.keys) < smallSize {
			m.keys = append(m.keys, key)
			m.values = append(m.values, value)
			m.order = nil
			return
		}
	}
	if 4*(len(m.keys)+1) > 3*len(m.slots) {
		m.grow(2 * (len(m.keys) + 1))
	}
	hash := m.hashOf(key)
	slot, found := m.find(key, hash)
	if found {
		m.values[position(m.slots[slot])-1] = value
		return
	}
	m.keys = append(m.keys, key)
	m.values = append(m.values, value)
	m.hashes = append(m.hashes, hash)
	m.slots[slot] = entry(hash, len(m.keys))
	m.order = nil
}

// Entry answers where the key's value is, stored as the zero value first when the key is new:
// `*m.Entry(key) += value` adds to it with one search.
func (m *Map[K, V]) Entry(key K) *V {
	if m.slots == nil {
		if at, found := m.smallFind(key); found {
			return &m.values[at]
		}
		if len(m.keys) < smallSize {
			var zero V
			m.keys = append(m.keys, key)
			m.values = append(m.values, zero)
			m.order = nil
			return &m.values[len(m.values)-1]
		}
	}
	if 4*(len(m.keys)+1) > 3*len(m.slots) {
		m.grow(2 * (len(m.keys) + 1))
	}
	hash := m.hashOf(key)
	slot, found := m.find(key, hash)
	if !found {
		var zero V
		m.keys = append(m.keys, key)
		m.values = append(m.values, zero)
		m.hashes = append(m.hashes, hash)
		m.slots[slot] = entry(hash, len(m.keys))
		m.order = nil
	}
	return &m.values[position(m.slots[slot])-1]
}

// grow makes room for as many entries, in a table at most three quarters full, and hashes
// the keys of a small map, which come into the table.
func (m *Map[K, V]) grow(entries int) {
	for len(m.hashes) < len(m.keys) {
		m.hashes = append(m.hashes, m.hashOf(m.keys[len(m.hashes)]))
	}
	size := 8
	for 3*size < 4*entries {
		size *= 2
	}
	if size <= len(m.slots) {
		return
	}
	m.slots = make([]uint64, size)
	mask := size - 1
	for at, hash := range m.hashes {
		slot := int(hash) & mask
		for m.slots[slot] != 0 {
			slot = (slot + 1) & mask
		}
		m.slots[slot] = entry(hash, at+1)
	}
	if cap(m.keys) < entries {
		m.keys = slices.Grow(m.keys, entries-len(m.keys))
		m.values = slices.Grow(m.values, entries-len(m.values))
		m.hashes = slices.Grow(m.hashes, entries-len(m.hashes))
	}
}

// Delete takes the key's entry out: the last entry moves into its position, and the slots after
// its own move back where their probes would find them.
func (m *Map[K, V]) Delete(key K) {
	if m == nil || len(m.keys) == 0 {
		return
	}
	m.taken = 0
	if m.slots == nil {
		m.smallDelete(key)
		return
	}
	slot, found := m.find(key, m.hashOf(key))
	if !found {
		return
	}
	at := position(m.slots[slot]) - 1
	m.vacate(slot)
	last := len(m.keys) - 1
	if at != last {
		moved, _ := m.find(m.keys[last], m.hashes[last])
		m.slots[moved] = entry(m.hashes[last], at+1)
		m.keys[at], m.values[at], m.hashes[at] = m.keys[last], m.values[last], m.hashes[last]
	}
	var noKey K
	var noValue V
	m.keys[last], m.values[last] = noKey, noValue
	m.keys, m.values, m.hashes = m.keys[:last], m.values[:last], m.hashes[:last]
	m.order = nil
}

// smallDelete is Delete in a small map, which has no slots to move.
func (m *Map[K, V]) smallDelete(key K) {
	at, found := m.smallFind(key)
	if !found {
		return
	}
	last := len(m.keys) - 1
	m.keys[at], m.values[at] = m.keys[last], m.values[last]
	var noKey K
	var noValue V
	m.keys[last], m.values[last] = noKey, noValue
	m.keys, m.values = m.keys[:last], m.values[:last]
	m.order = nil
}

// vacate empties the slot and moves back the slots after it whose probes passed it.
func (m *Map[K, V]) vacate(slot int) {
	mask := len(m.slots) - 1
	hole := slot
	for next := (hole + 1) & mask; m.slots[next] != 0; next = (next + 1) & mask {
		home := int(uint32(m.slots[next]>>32)) & mask
		// The entry at next may move to the hole when its home is not between them.
		if (next-home)&mask >= (next-hole)&mask {
			m.slots[hole] = m.slots[next]
			hole = next
		}
	}
	m.slots[hole] = 0
}

// Clone answers a map of the same entries, which writes to either leave the other as it is.
func (m *Map[K, V]) Clone() *Map[K, V] {
	return &Map[K, V]{
		hash:    m.hash,
		strings: m.strings,
		compare: m.compare,
		arrange: m.arrange,
		keys:    slices.Clone(m.keys),
		values:  slices.Clone(m.values),
		hashes:  slices.Clone(m.hashes),
		slots:   slices.Clone(m.slots),
		order:   m.order,
	}
}

// Difference deletes the keys of the other map.
func (m *Map[K, V]) Difference(other *Map[K, V]) {
	if m == other {
		m.keys, m.values, m.hashes, m.order = m.keys[:0], m.values[:0], m.hashes[:0], nil
		clear(m.slots)
		return
	}
	for _, key := range other.keys {
		m.Delete(key)
	}
}

// Each yields the entries in the order they came, which no program reads: for walks that answer
// the same in any order.
func (m *Map[K, V]) Each() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m == nil {
			return
		}
		for at, key := range m.keys {
			if !yield(key, m.values[at]) {
				return
			}
		}
	}
}

// EachFromLast yields the entries in no order of their keys, from the last position to the first,
// so that the loop may delete the entry it is given: Delete moves the last entry into its
// position, and the loop has passed that one already.
func (m *Map[K, V]) EachFromLast() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m == nil {
			return
		}
		for at := len(m.keys) - 1; at >= 0; at-- {
			if !yield(m.keys[at], m.values[at]) {
				return
			}
		}
	}
}

// sorted answers the positions in ascending order of their keys.
func (m *Map[K, V]) sorted() []int32 {
	if m.order == nil || len(m.order) != len(m.keys) {
		order := make([]int32, len(m.keys))
		for at := range order {
			order[at] = int32(at)
		}
		if m.arrange != nil {
			m.arrange(m.keys, order)
		} else {
			slices.SortFunc(order, func(left int32, right int32) int {
				return m.compare(m.keys[left], m.keys[right])
			})
		}
		m.order = order
	}
	return m.order
}

// All yields the entries in ascending order of their keys.
func (m *Map[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m == nil {
			return
		}
		for _, at := range m.sorted() {
			if !yield(m.keys[at], m.values[at]) {
				return
			}
		}
	}
}

// Backward yields the entries in descending order of their keys.
func (m *Map[K, V]) Backward() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m == nil {
			return
		}
		order := m.sorted()
		for index := len(order) - 1; index >= 0; index-- {
			if !yield(m.keys[order[index]], m.values[order[index]]) {
				return
			}
		}
	}
}

// Entries answers the keys in ascending order and the values in theirs. A small map answers its
// own arrays, sorted where they are, which its next write changes: the compiler asks for them
// where it turns the map into a tree or an object, and writes the map no more.
func (m *Map[K, V]) Entries() ([]K, []V) {
	if m != nil && m.slots == nil {
		return m.smallEntries()
	}
	keys := make([]K, 0, m.Len())
	values := make([]V, 0, m.Len())
	for key, value := range m.All() {
		keys, values = append(keys, key), append(values, value)
	}
	return keys, values
}

// smallEntries is Entries of a small map: its entries sorted by insertion where they are, which
// a small map may do, no slot holding their positions. A Take's position and the order are then
// forgotten.
func (m *Map[K, V]) smallEntries() ([]K, []V) {
	keys, values := slices.Clip(m.keys), slices.Clip(m.values)
	for at := 1; at < len(keys); at++ {
		key, value := keys[at], values[at]
		to := at
		for ; to > 0 && m.compare(key, keys[to-1]) < 0; to-- {
			keys[to], values[to] = keys[to-1], values[to-1]
		}
		keys[to], values[to] = key, value
	}
	m.taken, m.order = 0, nil
	return keys, values
}

func (m *Map[K, V]) Min() (K, V, bool) {
	for key, value := range m.All() {
		return key, value, true
	}
	var noKey K
	var noValue V
	return noKey, noValue, false
}

func (m *Map[K, V]) Max() (K, V, bool) {
	for key, value := range m.Backward() {
		return key, value, true
	}
	var noKey K
	var noValue V
	return noKey, noValue, false
}

// AtMost answers the entry of the greatest key at most the key, or below it when the key itself
// does not count.
func (m *Map[K, V]) AtMost(key K, counts bool) (K, V, bool) {
	order := m.sorted()
	// The first position whose key is above the key, or at least it when it does not count.
	above, _ := slices.BinarySearchFunc(order, key, func(at int32, key K) int {
		order := m.compare(m.keys[at], key)
		if order == 0 && counts {
			return -1
		}
		return order
	})
	if above == 0 {
		var noKey K
		var noValue V
		return noKey, noValue, false
	}
	at := order[above-1]
	return m.keys[at], m.values[at], true
}

// AtLeast answers the entry of the least key at least the key, or above it when the key itself
// does not count.
func (m *Map[K, V]) AtLeast(key K, counts bool) (K, V, bool) {
	order := m.sorted()
	from, _ := slices.BinarySearchFunc(order, key, func(at int32, key K) int {
		order := m.compare(m.keys[at], key)
		if order == 0 && !counts {
			return -1
		}
		return order
	})
	if from == len(order) {
		var noKey K
		var noValue V
		return noKey, noValue, false
	}
	at := order[from]
	return m.keys[at], m.values[at], true
}

// String hashes a String a word at a time, read where it lies, and mixes the result so that
// every bit of the slot it picks depends on every byte: keys that differ only in a late byte,
// as "k1" and "k9" do, land apart. Short Strings are read as two overlapping halves, as
// wyhash reads them.
func String(text string) uint32 {
	length := len(text)
	start := unsafe.Pointer(unsafe.StringData(text))
	hash := uint64(length) * 0x9e3779b97f4a7c15
	switch {
	case length >= 8:
		at := 0
		for ; at+8 <= length; at += 8 {
			hash = (hash ^ word64(start, at)) * 0xbf58476d1ce4e5b9
			hash ^= hash >> 31
		}
		if at < length {
			hash = (hash ^ word64(start, length-8)) * 0xbf58476d1ce4e5b9
		}
	case length >= 4:
		low, high := uint64(word32(start, 0)), uint64(word32(start, length-4))
		hash = (hash ^ (low | high<<32)) * 0xbf58476d1ce4e5b9
	case length > 0:
		bytes := uint64(text[0])<<16 | uint64(text[length>>1])<<8 | uint64(text[length-1])
		hash = (hash ^ bytes) * 0xbf58476d1ce4e5b9
	}
	hash ^= hash >> 33
	hash *= 0xff51afd7ed558ccd
	hash ^= hash >> 33
	return uint32(hash)
}

// word64 is the eight bytes from the offset, as the machine reads them.
func word64(start unsafe.Pointer, offset int) uint64 {
	return *(*uint64)(unsafe.Add(start, offset))
}

// word32 is the four bytes from the offset, as the machine reads them.
func word32(start unsafe.Pointer, offset int) uint32 {
	return *(*uint32)(unsafe.Add(start, offset))
}

// Int hashes an Int by multiplying it into its high bits.
func Int(value int) uint32 {
	hash := uint64(value) * 0x9e3779b97f4a7c15
	return uint32(hash >> 32)
}

// Combine mixes the hash of a further field into the hash of the fields before it.
func Combine(hash uint32, field uint32) uint32 {
	mixed := (uint64(hash)<<32 | uint64(field)) * 0x9e3779b97f4a7c15
	return uint32(mixed >> 32)
}

// NewStrings answers an empty map of String keys, which compare by their UTF-16 code units as
// JavaScript's do and sort by their first bytes before that.
func NewStrings[V any](size int) *Map[string, V] {
	m := NewSized[string, V](String, prim.CompareString, size)
	m.strings = true
	m.arrange = ArrangeStrings
	return m
}

// ArrangeStrings sorts positions by their String keys: up to 32 by prim.CompareString, more by
// the keys' first 8 bytes a byte at a time, which order them as their code units do while no
// byte reaches 0xEE, and each run of keys equal in those by prim.CompareString.
func ArrangeStrings(keys []string, order []int32) {
	if len(order) < 2 {
		return
	}
	byCodeUnits := func(left int32, right int32) int { return prim.CompareString(keys[left], keys[right]) }
	if len(order) <= 32 {
		slices.SortFunc(order, byCodeUnits)
		return
	}
	prefixes := make([]uint64, len(keys))
	for at, key := range keys {
		var prefix uint64
		for index := 0; index < 8 && index < len(key); index++ {
			if key[index] >= 0xEE {
				slices.SortFunc(order, byCodeUnits)
				return
			}
			prefix |= uint64(key[index]) << (56 - 8*index)
		}
		prefixes[at] = prefix
	}
	spare := make([]int32, len(order))
	for shift := 0; shift < 64; shift += 8 {
		var starts [256]int
		for _, at := range order {
			starts[byte(prefixes[at]>>shift)]++
		}
		if starts[byte(prefixes[order[0]]>>shift)] == len(order) {
			continue
		}
		total := 0
		for bucket := range starts {
			starts[bucket], total = total, total+starts[bucket]
		}
		for _, at := range order {
			bucket := byte(prefixes[at] >> shift)
			spare[starts[bucket]] = at
			starts[bucket]++
		}
		copy(order, spare)
	}
	for low := 0; low < len(order); {
		high := low + 1
		for high < len(order) && prefixes[order[high]] == prefixes[order[low]] {
			high++
		}
		if high-low > 1 {
			slices.SortFunc(order[low:high], byCodeUnits)
		}
		low = high
	}
}

// NewProducts answers an empty map of product keys with room for `size` entries, which sort by
// their leading Int fields and the first bytes of the String after them before their
// comparison ([ArrangeFields]).
func NewProducts[K comparable, V any](
	hash func(K) uint32,
	compare func(K, K) int,
	text func(K) string,
	fields []func(K) int64,
	size int,
) *Map[K, V] {
	m := NewSized[K, V](hash, compare, size)
	m.arrange = func(keys []K, order []int32) { ArrangeFields(keys, order, compare, text, fields) }
	return m
}

// ArrangeFields sorts positions by their product keys: by the leading Int fields a byte at a
// time, then each run of keys equal in them by the first 8 bytes of the String field after them,
// where `text` reads one and no byte reaches 0xEE, and by `compare` where those are equal too.
func ArrangeFields[K any](
	keys []K,
	order []int32,
	compare func(K, K) int,
	text func(K) string,
	fields []func(K) int64,
) {
	count := len(order)
	var prefixes []uint64
	if text != nil {
		prefixes = make([]uint64, len(keys))
	prefixing:
		for at, key := range keys {
			words := text(key)
			var prefix uint64
			for index := 0; index < 8 && index < len(words); index++ {
				if words[index] >= 0xEE {
					prefixes = nil
					break prefixing
				}
				prefix |= uint64(words[index]) << (56 - 8*index)
			}
			prefixes[at] = prefix
		}
	}
	// Within a run of keys equal in their Ints, the first bytes of their Strings come first.
	withinRuns := false
	before := func(left int32, right int32) int {
		if withinRuns && prefixes != nil && prefixes[left] != prefixes[right] {
			if prefixes[left] < prefixes[right] {
				return -1
			}
			return 1
		}
		return compare(keys[left], keys[right])
	}
	if count <= 32 || len(fields) == 0 {
		slices.SortFunc(order, before)
		return
	}
	spare := make([]int32, count)
	columns := make([][]uint64, len(fields))
	for field := len(fields) - 1; field >= 0; field-- {
		digits := make([]uint64, len(keys))
		for at, key := range keys {
			digits[at] = uint64(fields[field](key)) ^ 1<<63
		}
		columns[field] = digits
		lowest, highest := digits[order[0]], digits[order[0]]
		for _, at := range order {
			lowest, highest = min(lowest, digits[at]), max(highest, digits[at])
		}
		span := highest - lowest
		for shift := 0; shift < 64 && span>>shift != 0; shift += 8 {
			var starts [256]int
			for _, at := range order {
				starts[byte((digits[at]-lowest)>>shift)]++
			}
			total := 0
			for bucket := range starts {
				starts[bucket], total = total, total+starts[bucket]
			}
			for _, at := range order {
				bucket := byte((digits[at] - lowest) >> shift)
				spare[starts[bucket]] = at
				starts[bucket]++
			}
			copy(order, spare)
		}
	}
	sameFields := func(left int32, right int32) bool {
		for _, digits := range columns {
			if digits[left] != digits[right] {
				return false
			}
		}
		return true
	}
	withinRuns = true
	for low := 0; low < count; {
		high := low + 1
		for high < count && sameFields(order[low], order[high]) {
			high++
		}
		if high-low > 1 {
			slices.SortFunc(order[low:high], before)
		}
		low = high
	}
}

// entry is the slot of the entry at a position, of its hash.
func entry(hash uint32, position int) uint64 {
	return uint64(hash)<<32 | uint64(uint32(position))
}

// position is the position plus one that a slot holds.
func position(held uint64) int {
	return int(uint32(held))
}

// hashOf is the key's hash: String's of a String, without the call through hash.
func (m *Map[K, V]) hashOf(key K) uint32 {
	if m.strings {
		return String(*(*string)(unsafe.Pointer(&key)))
	}
	return m.hash(key)
}
