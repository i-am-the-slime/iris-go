// Package intmap is a Data.Map whose keys are Ints, Chars or the constructors of a type of plain
// constructors, that one owner changes in place, as the compiler's Go maps are changed.
//
// Keys that lie close together index a slice of values, as a Go program keeps an array of what it
// knows per small number: a lookup is a bounds check and a bit test, a write a store, and the keys
// in ascending order a walk over the set bits of a run of words. A type of plain constructors
// keeps its keys this way always, its constructors being the numbers 0 to n-1 in the order its
// derived Ord has them. Keys spread too far apart for the slice to stay small are a Go map
// instead, sorted once a walk asks for their order, and a slice again once they fill enough of
// the space between them. The words with a base follow intset.
package intmap

import (
	"iter"
	"math/bits"
	"slices"
)

// Key is what the keys can be: Ints, Chars and the tags of plain constructors.
type Key interface {
	~int | ~int32 | ~uint8 | ~uint16 | ~uint32
}

// Number is what Add adds.
type Number interface {
	~int | ~int32 | ~float64
}

// Map holds its entries in its slots or in a table, never both. The zero value is empty.
type Map[K Key, V any] struct {
	// values[i] holds the value of base+i, the zero value where there is none, so that an
	// absent key reads as zero without a test.
	values []V
	// present's bit i of word w tells that base+64*w+i is a key.
	present []uint64
	base    int
	count   int
	// low and high bound the keys the table took since it was last empty, which a delete leaves;
	// the slots' keys are bounded by their bits when the slots need to know.
	low, high int
	// table holds the entries while the keys spread too far for the slots, nil otherwise.
	table map[K]V
	// sortedKeys and sortedValues hold the table's entries in ascending order of their keys, nil
	// when a write made them stale.
	sortedKeys   []K
	sortedValues []V
}

// New answers an empty map.
func New[K Key, V any]() *Map[K, V] {
	return &Map[K, V]{}
}

// NewSpanning answers an empty map with a slot for each key from 0 to span-1, as a type of span
// plain constructors has.
func NewSpanning[K Key, V any](span int) *Map[K, V] {
	return &Map[K, V]{values: make([]V, span), present: make([]uint64, (span+63)>>6)}
}

// slotsReach bounds the keys the slots hold to those from -slotsReach to slotsReach-1, so that
// the spans between them and the bounds of the slots stay far from overflowing an int. The table
// holds keys beyond, such as top and bottom.
const slotsReach = 1 << 61

func withinSlotsReach(key int) bool {
	return uint(key+slotsReach) < 2*slotsReach
}

// minimumSlots is how many slots a map may span whatever its size.
const minimumSlots = 256

// slotsAllowed is how many slots a map of count keys may span before it becomes a table: four
// per key, so that a quarter of the slots holds a key at least.
func slotsAllowed(count int) int {
	return max(minimumSlots, 4*count)
}

func (m *Map[K, V]) Len() int {
	if m == nil {
		return 0
	}
	return m.count
}

func (m *Map[K, V]) Lookup(key K) (V, bool) {
	offset := uint(int(key) - m.base)
	if offset < uint(len(m.values)) && m.present[offset>>6]&(1<<(offset&63)) != 0 {
		return m.values[offset], true
	}
	return m.lookupFar(key)
}

// lookupFar looks a key up in the table; a key outside the slots is absent.
func (m *Map[K, V]) lookupFar(key K) (V, bool) {
	if m == nil {
		var zero V
		return zero, false
	}
	value, found := m.table[key]
	return value, found
}

func (m *Map[K, V]) Member(key K) bool {
	if m == nil {
		return false
	}
	offset := uint(int(key) - m.base)
	if offset < uint(len(m.values)) {
		return m.present[offset>>6]&(1<<(offset&63)) != 0
	}
	_, found := m.table[key]
	return found
}

// Get answers the key's value, the zero value when it is absent.
func (m *Map[K, V]) Get(key K) V {
	if m != nil {
		offset := uint(int(key) - m.base)
		if offset < uint(len(m.values)) {
			return m.values[offset]
		}
	}
	return m.getFar(key)
}

// getFar is Get of a key outside the slots.
func (m *Map[K, V]) getFar(key K) V {
	value, _ := m.lookupFar(key)
	return value
}

// Insert stores the value under the key.
func (m *Map[K, V]) Insert(key K, value V) {
	offset := uint(int(key) - m.base)
	if offset < uint(len(m.values)) {
		word := &m.present[offset>>6]
		m.count += int(^*word>>(offset&63)) & 1
		*word |= 1 << (offset & 63)
		m.values[offset] = value
		return
	}
	m.insertFar(key, value)
}

// insertFar is Insert of a key outside the slots: into slots grown to it, or the table.
func (m *Map[K, V]) insertFar(key K, value V) {
	if m.table == nil && m.reachKey(int(key)) {
		m.Insert(key, value)
		return
	}
	if m.table == nil {
		m.becomeTable()
	}
	m.tableInsert(key, value)
}

// Add adds the value to the key's, which an absent key holds as zero.
func Add[K Key, V Number](m *Map[K, V], key K, value V) {
	offset := uint(int(key) - m.base)
	if offset < uint(len(m.values)) {
		word := &m.present[offset>>6]
		m.count += int(^*word>>(offset&63)) & 1
		*word |= 1 << (offset & 63)
		m.values[offset] += value
		return
	}
	m.insertFar(key, m.getFar(key)+value)
}

// slotBounds answers the least and the greatest key of the slots, which hold one at least.
func (m *Map[K, V]) slotBounds() (int, int) {
	first := slices.IndexFunc(m.present, func(word uint64) bool { return word != 0 })
	last := len(m.present) - 1
	for m.present[last] == 0 {
		last--
	}
	low := m.base + 64*first + bits.TrailingZeros64(m.present[first])
	high := m.base + 64*last + 63 - bits.LeadingZeros64(m.present[last])
	return low, high
}

// bound widens low and high to a key the table just took.
func (m *Map[K, V]) bound(key int) {
	if m.count == 1 {
		m.low, m.high = key, key
		return
	}
	m.low, m.high = min(m.low, key), max(m.high, key)
}

// reachKey grows the slots to span a key outside them, unless the keys would spread too far
// for them: whether it did.
func (m *Map[K, V]) reachKey(key int) bool {
	if !withinSlotsReach(key) {
		return false
	}
	low, high := key, key
	if m.count > 0 {
		low, high = m.slotBounds()
		low, high = min(low, key), max(high, key)
	}
	if high-low+1 > slotsAllowed(m.count+1) {
		return false
	}
	m.reach(low, high, key)
	return true
}

// reach grows the slots to span the keys from low to high, the key among them, with room past
// the key for the keys that come after it, as far as the keys may spread.
func (m *Map[K, V]) reach(low int, high int, key int) {
	room := slotsAllowed(m.count + 1)
	span := max(len(m.values), 64)
	from, to := low&^63, high+1
	if len(m.values) > 0 {
		from, to = min(from, m.base), max(to, m.base+len(m.values))
	}
	switch {
	case key >= high:
		to = max(to, min(key+span, low+room))
	case key <= low:
		from = min(from, max(key-span, high+1-room)&^63)
	}
	size := (to - from + 63) &^ 63
	values, present := make([]V, size), make([]uint64, size>>6)
	if len(m.values) > 0 {
		shift := m.base - from
		copy(values[shift:], m.values)
		copy(present[shift>>6:], m.present)
	}
	m.values, m.present, m.base = values, present, from
}

// becomeTable moves the entries out of the slots into a table.
func (m *Map[K, V]) becomeTable() {
	if m.count > 0 {
		m.low, m.high = m.slotBounds()
	}
	table := make(map[K]V, m.count+1)
	for key, value := range m.All() {
		table[key] = value
	}
	m.values, m.present, m.base, m.table = nil, nil, 0, table
	m.stale()
}

// tableInsert is Insert into the table, which goes back into slots once its keys fill a quarter
// of the space between them, checked as their number doubles.
func (m *Map[K, V]) tableInsert(key K, value V) {
	before := len(m.table)
	m.table[key] = value
	m.stale()
	if len(m.table) == before {
		return
	}
	m.count++
	m.bound(int(key))
	if bits.OnesCount(uint(m.count)) == 1 && withinSlotsReach(m.low) && withinSlotsReach(m.high) &&
		m.high-m.low+1 <= slotsAllowed(m.count) {
		m.becomeSlots()
	}
}

// becomeSlots moves the entries of the table into slots that span them.
func (m *Map[K, V]) becomeSlots() {
	table := m.table
	m.table = nil
	m.stale()
	m.base = m.low &^ 63
	size := (m.high + 1 - m.base + 63) &^ 63
	m.values, m.present = make([]V, size), make([]uint64, size>>6)
	for key, value := range table {
		offset := int(key) - m.base
		m.values[offset] = value
		m.present[offset>>6] |= 1 << (offset & 63)
	}
}

func (m *Map[K, V]) Delete(key K) {
	if m == nil || m.count == 0 {
		return
	}
	offset := uint(int(key) - m.base)
	if offset < uint(len(m.values)) {
		word, bit := &m.present[offset>>6], uint64(1)<<(offset&63)
		if *word&bit != 0 {
			*word &^= bit
			m.values[offset] = *new(V)
			m.count--
		}
		return
	}
	if _, found := m.table[key]; found {
		delete(m.table, key)
		m.count--
		m.stale()
	}
}

// Clone answers a map of the same entries, which writes to either leave the other as it is.
func (m *Map[K, V]) Clone() *Map[K, V] {
	if m == nil {
		return New[K, V]()
	}
	clone := *m
	clone.values, clone.present = slices.Clone(m.values), slices.Clone(m.present)
	if m.table != nil {
		clone.table = make(map[K]V, len(m.table))
		for key, value := range m.table {
			clone.table[key] = value
		}
	}
	return &clone
}

// Difference deletes the keys of the other map.
func (m *Map[K, V]) Difference(other *Map[K, V]) {
	if m.Len() == 0 || other.Len() == 0 {
		return
	}
	if m == other {
		*m = Map[K, V]{}
		return
	}
	for key := range other.All() {
		m.Delete(key)
	}
}

// stale forgets the table's entries in order, which a write changed.
func (m *Map[K, V]) stale() {
	m.sortedKeys, m.sortedValues = nil, nil
}

// tableEntries answers the table's entries in ascending order of their keys, sorted by a digit of
// the keys at a time.
func (m *Map[K, V]) tableEntries() ([]K, []V) {
	if m.sortedKeys != nil {
		return m.sortedKeys, m.sortedValues
	}
	keys, values := make([]K, 0, len(m.table)), make([]V, 0, len(m.table))
	for key, value := range m.table {
		keys, values = append(keys, key), append(values, value)
	}
	lowest, highest := m.low, m.high
	span := uint64(highest - lowest)
	spareKeys, spareValues := make([]K, len(keys)), make([]V, len(keys))
	for shift := 0; shift < 64 && span>>shift != 0; shift += 8 {
		var starts [256]int
		for _, key := range keys {
			starts[byte(uint64(int(key)-lowest)>>shift)]++
		}
		total := 0
		for digit := range starts {
			starts[digit], total = total, total+starts[digit]
		}
		for at, key := range keys {
			digit := byte(uint64(int(key)-lowest) >> shift)
			spareKeys[starts[digit]], spareValues[starts[digit]] = key, values[at]
			starts[digit]++
		}
		keys, spareKeys = spareKeys, keys
		values, spareValues = spareValues, values
	}
	m.sortedKeys, m.sortedValues = keys, values
	return keys, values
}

// All yields the entries in ascending order of their keys. The loop may delete the entry it is
// given or store another value under its key, and is still given the entries after it.
func (m *Map[K, V]) All() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m == nil || m.count == 0 {
			return
		}
		if m.table != nil {
			keys, values := m.tableEntries()
			for at, key := range keys {
				if !yield(key, values[at]) {
					return
				}
			}
			return
		}
		for word := range m.present {
			set := m.present[word]
			for set != 0 {
				offset := 64*word + bits.TrailingZeros64(set)
				if !yield(K(m.base+offset), m.values[offset]) {
					return
				}
				set &= set - 1
			}
		}
	}
}

// Backward yields the entries in descending order of their keys.
func (m *Map[K, V]) Backward() iter.Seq2[K, V] {
	return func(yield func(K, V) bool) {
		if m == nil || m.count == 0 {
			return
		}
		if m.table != nil {
			keys, values := m.tableEntries()
			for at := len(keys) - 1; at >= 0; at-- {
				if !yield(keys[at], values[at]) {
					return
				}
			}
			return
		}
		for word := len(m.present) - 1; word >= 0; word-- {
			set := m.present[word]
			for set != 0 {
				bit := 63 - bits.LeadingZeros64(set)
				offset := 64*word + bit
				if !yield(K(m.base+offset), m.values[offset]) {
					return
				}
				set &^= 1 << bit
			}
		}
	}
}

// Entries answers the keys in ascending order and the values in theirs.
func (m *Map[K, V]) Entries() ([]K, []V) {
	keys, values := make([]K, 0, m.Len()), make([]V, 0, m.Len())
	for key, value := range m.All() {
		keys, values = append(keys, key), append(values, value)
	}
	return keys, values
}

func (m *Map[K, V]) Min() (K, V, bool) {
	for key, value := range m.All() {
		return key, value, true
	}
	var zero V
	return 0, zero, false
}

func (m *Map[K, V]) Max() (K, V, bool) {
	for key, value := range m.Backward() {
		return key, value, true
	}
	var zero V
	return 0, zero, false
}

// AtMost answers the entry of the greatest key at most the key, or below it when the key itself
// does not count.
func (m *Map[K, V]) AtMost(key K, counts bool) (K, V, bool) {
	limit := int(key)
	if !counts {
		limit--
	}
	for candidate, value := range m.Backward() {
		if int(candidate) <= limit {
			return candidate, value, true
		}
	}
	var zero V
	return 0, zero, false
}

// AtLeast answers the entry of the least key at least the key, or above it when the key itself
// does not count.
func (m *Map[K, V]) AtLeast(key K, counts bool) (K, V, bool) {
	limit := int(key)
	if !counts {
		limit++
	}
	for candidate, value := range m.All() {
		if int(candidate) >= limit {
			return candidate, value, true
		}
	}
	var zero V
	return 0, zero, false
}
