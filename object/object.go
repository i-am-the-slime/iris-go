// Package object implements Foreign.Object and Foreign.Object.ST.
//
// An `Object a` (and an `STObject h a`, which unsafeFreeze hands back
// unchanged) is a pointer to a table whose fields match
// TypeDocs.objectGoType: Keys/Vals are parallel slices that hold entries in
// insertion order, and Index maps each key to its slot. A table of at most
// scanLimit keys may have no Index and is searched by scanning its keys,
// which is faster for so few than hashing and saves building a map (JSON
// documents hold many small objects). Ints counts the keys that are array
// indices ("0" to "4294967294", written canonically) and marks a table that
// Lend made, which shares its entries with another table until its first
// write. Every traversal visits entries in JavaScript's property order: the
// array-index keys by value, then the others in insertion order. Only a table
// that holds array-index keys pays for sorting them.
//
// Immutable operations never mutate a table they did not allocate, so the
// pure map functions share the key index with their source.
package object

import (
	"cmp"
	"iter"
	"math"
	"slices"
)

type table[A any] struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}

func of[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *table[A] {
	return (*table[A])(m)
}

func out[A any](t *table[A]) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	return (*struct {
		Index Index
		Ints  int
		Keys  []string
		Vals  []A
	})(t)
}

// Empty implements Foreign.Object.empty.
func Empty[A any]() *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	return out(&table[A]{})
}

// CopyST implements Foreign.Object._copyST (thawST / freezeST): an
// independent copy.
func CopyST[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	return out(of(m).clone())
}

// RunST implements Foreign.Object.runST.
func RunST[A any](action func() *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	return action()
}

// FmapObject implements Foreign.Object._fmapObject.
func FmapObject[A, B any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}, f func(A) B) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []B
} {
	src := of(m)
	vals := make([]B, len(src.Vals))
	for i, v := range src.Vals {
		vals[i] = f(v)
	}
	return out(sharing(src, vals))
}

// MapWithKey implements Foreign.Object._mapWithKey.
func MapWithKey[A, B any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}, f func(string, A) B) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []B
} {
	src := of(m)
	vals := make([]B, len(src.Vals))
	for i, v := range src.Vals {
		vals[i] = f(src.Keys[i], v)
	}
	return out(sharing(src, vals))
}

// FilterWithKey implements Foreign.Object.filterWithKey: a new object of the
// entries of m that keep holds for, which visits them in property order, as
// the library's fold that pokes them into a new object does. Its keys are
// already distinct, so they go in without a lookup, and its index is made
// once, at its final size.
func FilterWithKey[A any](keep func(string, A) bool, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	src := of(m)
	kept := &table[A]{
		Keys: make([]string, 0, len(src.Keys)),
		Vals: make([]A, 0, len(src.Keys)),
	}
	if !src.Index.built() || src.Ints >= oneArrayIndex {
		src.each(func(k string, v A) bool {
			if keep(k, v) {
				kept.Keys = append(kept.Keys, k)
				kept.Vals = append(kept.Vals, v)
			}
			return true
		})
		kept.indexAll()
		return out(kept)
	}
	hashes := make([]uint32, 0, len(src.Keys))
	for slot, k := range src.Keys {
		if keep(k, src.Vals[slot]) {
			kept.Keys = append(kept.Keys, k)
			kept.Vals = append(kept.Vals, src.Vals[slot])
			hashes = append(hashes, src.Index.hashes[slot])
		}
	}
	if len(kept.Keys) > scanLimit {
		kept.Index = reindexing(hashes, len(hashes))
	}
	return out(kept)
}

// Filter implements Foreign.Object.filter: FilterWithKey of a predicate that
// reads only the values.
func Filter[A any](keep func(A) bool, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	return FilterWithKey(func(_ string, v A) bool { return keep(v) }, m)
}

// Union implements Foreign.Object.union: a copy of right with left's entries
// poked into it in left's property order, made at once with room for both.
func Union[A any](left, right *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	l, r := of(left), of(right)
	capacity := len(l.Keys) + len(r.Keys)
	merged := &table[A]{
		Ints: r.Ints &^ lent,
		Keys: append(make([]string, 0, capacity), r.Keys...),
		Vals: append(make([]A, 0, capacity), r.Vals...),
	}
	if capacity > scanLimit {
		merged.Index = r.indexWithRoom(capacity)
	}
	if l.Index.built() {
		// Taking left's entries in the order they came rather than in property order moves only
		// its array-index keys, which property order sorts by value anyway, so they go in as
		// they lie, with the hashes left keeps.
		merged.setAllHashed(l.Keys, l.Index.hashes, l.Vals)
		return out(merged)
	}
	l.each(func(k string, v A) bool {
		merged.set(k, v)
		return true
	})
	return out(merged)
}

// FoldM implements Foreign.Object._foldM.
func FoldM[A, M, Z any](bind func(M) func(func(Z) M) M, f func(Z) func(string) func(A) M, mz M, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) M {
	acc := mz
	of(m).each(func(k string, v A) bool {
		acc = bind(acc)(func(z Z) M { return f(z)(k)(v) })
		return true
	})
	return acc
}

// FoldSCObject implements Foreign.Object._foldSCObject: the fold stops at the
// first Nothing. The Maybe is a generated ADT, so its tag says Nothing; the
// passed fromMaybe extracts a Just's value.
func FoldSCObject[A, Z any, MZ interface{ PsTag() string }](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}, z Z, f func(Z) func(string) func(A) MZ, fromMaybe func(Z) func(MZ) Z) Z {
	acc := z
	of(m).each(func(k string, v A) bool {
		next := f(acc)(k)(v)
		if next.PsTag() == "Nothing" {
			return false
		}
		acc = fromMaybe(acc)(next)
		return true
	})
	return acc
}

// All implements Foreign.Object.all.
func All[A any](f func(string, A) bool, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) bool {
	result := true
	of(m).each(func(k string, v A) bool {
		result = f(k, v)
		return result
	})
	return result
}

// Size implements Foreign.Object.size.
func Size[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) int {
	return int(len(m.Keys))
}

// Lookup implements Foreign.Object._lookup: the value at k, found when the
// object holds k.
func Lookup[A any](k string, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) (A, bool) {
	if i, ok := of(m).slot(k); ok {
		return m.Vals[i], true
	}
	var zero A
	return zero, false
}

// LookupST implements Foreign.Object._lookupST.
func LookupST[A any](k string, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) (A, bool) {
	return Lookup(k, m)
}

// ToArrayWithKey implements Foreign.Object.toArrayWithKey.
func ToArrayWithKey[A, B any](f func(string, A) B, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) []B {
	result := make([]B, 0, len(m.Keys))
	of(m).each(func(k string, v A) bool {
		result = append(result, f(k, v))
		return true
	})
	return result
}

// FromEntries builds an object from a record's labels and values in the
// record's assignment order (Foreign.Object.fromHomogeneous).
func FromEntries[A any](keys []string, vals []A) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	t := fresh[A](len(keys))
	for i, k := range keys {
		t.set(k, vals[i])
	}
	return out(t)
}

// Keys implements Foreign.Object.keys.
func Keys[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) []string {
	result := make([]string, 0, len(m.Keys))
	if m.Ints < oneArrayIndex {
		return append(result, m.Keys...)
	}
	of(m).each(func(k string, _ A) bool {
		result = append(result, k)
		return true
	})
	return result
}

// Entries ranges over m's keys and values in property order.
func Entries[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) iter.Seq2[string, A] {
	return of(m).each
}

// InPropertyOrder is a table whose Keys and Vals hold m's entries in property order, for a loop
// that reads them there: m itself unless it holds array-index keys, which come first, by value.
// Only its Keys and Vals are read.
func InPropertyOrder[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	if m.Ints < oneArrayIndex {
		return m
	}
	return out(of(m).reordered())
}

// New implements Foreign.Object.ST.new.
func New[A any]() *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	return out(fresh[A](0))
}

// NewWithCapacity is New with room for capacity entries, so that filling it
// with that many keys never grows its keys, values or index.
func NewWithCapacity[A any](capacity int) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	return out(fresh[A](capacity))
}

// PeekImpl implements Foreign.Object.ST.peekImpl.
func PeekImpl[A any](k string, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) (A, bool) {
	return Lookup(k, m)
}

// Poke implements Foreign.Object.ST.poke: an existing key keeps its position.
func Poke[A any](k string, v A, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	of(m).set(k, v)
	return m
}

// PokeAbsent is Poke of a key that m does not hold, which Slot has just
// told: it appends the entry without looking k up again.
func PokeAbsent[A any](k string, v A, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	of(m).add(k, v)
	return m
}

// Delete implements Foreign.Object.ST.delete.
func Delete[A any](k string, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	of(m).remove(k)
	return m
}

// Insert implements Foreign.Object.insert: a copy of m with k set to v; an
// existing key keeps its position.
func Insert[A any](k string, v A, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	src := of(m)
	if i, ok := src.slot(k); ok {
		vals := make([]A, len(src.Vals))
		copy(vals, src.Vals)
		vals[i] = v
		return out(sharing(src, vals))
	}
	c := src.clone()
	c.set(k, v)
	return out(c)
}

// Remove implements Foreign.Object.delete: a copy of m without k, or m
// itself when it has no k.
func Remove[A any](k string, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	src := of(m)
	if _, ok := src.slot(k); !ok {
		return m
	}
	c := src.clone()
	c.remove(k)
	return out(c)
}

// Lend hands an object to a loop that inserts into it in place: a table of
// its own that shares m's entries until its first write copies them, so m
// never changes. Ints marks a lent table. The object slot of a constructor
// the accumulator does not hold is nil and stays nil.
func Lend[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	if m == nil {
		return nil
	}
	return out(&table[A]{Index: m.Index, Ints: m.Ints | lent, Keys: m.Keys, Vals: m.Vals})
}

// InsertOwned is Insert into an object that nothing else holds, which Lend
// handed out: it writes into m and returns it.
func InsertOwned[A any](k string, v A, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	of(m).own().set(k, v)
	return m
}

// RemoveOwned is Remove from an object that nothing else holds, which Lend
// handed out: it removes k from m and returns it.
func RemoveOwned[A any](k string, m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	t := of(m)
	if _, ok := t.slot(k); ok {
		t.own().remove(k)
	}
	return m
}

// UnsafeFreeze implements Foreign.Object.ST.Unsafe.unsafeFreeze.
func UnsafeFreeze[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
} {
	return m
}

// UnsafeIndex implements Foreign.Object.Unsafe.unsafeIndex.
func UnsafeIndex[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}, k string) A {
	var zero A
	if i, ok := of(m).slot(k); ok {
		return m.Vals[i]
	}
	return zero
}

// scanLimit is the most keys a table without an Index holds.
const scanLimit = 8

// Slot is the position of key k in m's Keys and Vals.
func Slot[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}, k string) (int, bool) {
	return of(m).slot(k)
}

func (t *table[A]) slot(k string) (int, bool) {
	if t.Index.built() {
		return t.Index.find(t.Keys, k, hashOf(k))
	}
	for i, key := range t.Keys {
		if key == k {
			return i, true
		}
	}
	return 0, false
}

func fresh[A any](capacity int) *table[A] {
	t := &table[A]{
		Keys: make([]string, 0, capacity),
		Vals: make([]A, 0, capacity),
	}
	if capacity > scanLimit {
		t.Index = reindexing(make([]uint32, 0, capacity), capacity)
	}
	return t
}

// clone copies t's index whole, which is several times faster than
// inserting its keys one by one into a new index.
func (t *table[A]) clone() *table[A] {
	return &table[A]{
		Index: t.Index.clone(),
		Ints:  t.Ints &^ lent,
		Keys:  slices.Clone(t.Keys),
		Vals:  slices.Clone(t.Vals),
	}
}

// lent is the bit of Ints that marks a table Lend made, whose entries still
// belong to the table it was lent from. The other bits count the table's
// array-index keys, in steps of oneArrayIndex.
const (
	lent          = 1
	oneArrayIndex = 2
)

// own gives a lent table entries of its own, so that writes to it leave the
// table it was lent from unchanged.
func (t *table[A]) own() *table[A] {
	if t.Ints&lent == 0 {
		return t
	}
	*t = *t.clone()
	return t
}

// sharing is a table with t's keys and the given values.
func sharing[A, B any](t *table[A], vals []B) *table[B] {
	return &table[B]{Index: t.Index, Ints: t.Ints &^ lent, Keys: t.Keys, Vals: vals}
}

// set hashes k once, to look it up and to index it when it is new. It probes the index itself
// and puts a new key in the empty cell its probe stopped at, rather than asking the Index,
// which saves calls and a second probe on every write.
func (t *table[A]) set(k string, v A) {
	if !t.Index.built() {
		t.setScanned(k, v)
		return
	}
	h := hashOf(k)
	index := &t.Index
	if 2*(len(index.hashes)+1) > len(index.cells) {
		index.rehash(cellsFor(len(index.hashes) + 1))
	}
	cells, hashes, keys := index.cells, index.hashes, t.Keys
	mask := uint32(len(cells) - 1)
	at := h & mask
	for cell := cells[at]; cell != 0; cell = cells[at] {
		if slot := int(cell) - 1; hashes[slot] == h && keys[slot] == k {
			t.Vals[slot] = v
			return
		}
		at = (at + 1) & mask
	}
	index.hashes = append(hashes, h)
	cells[at] = uint32(len(index.hashes))
	if isArrayIndex(k) {
		t.Ints += oneArrayIndex
	}
	t.Keys = append(t.Keys, k)
	t.Vals = append(t.Vals, v)
}

// setScanned is set in a table without an index, which it gets once it holds more than
// scanLimit keys.
func (t *table[A]) setScanned(k string, v A) {
	if i, ok := t.slot(k); ok {
		t.Vals[i] = v
		return
	}
	t.add(k, v)
}

// setAllHashed is set of every entry of keys and vals, whose hashes come along with them, in
// one loop that keeps the table's slices in locals.
func (t *table[A]) setAllHashed(keys []string, hashes []uint32, vals []A) {
	index := &t.Index
	if 2*(len(index.hashes)+len(keys)) > len(index.cells) {
		index.rehash(cellsFor(len(index.hashes) + len(keys)))
	}
	cells, held, kept, values := index.cells, index.hashes, t.Keys, t.Vals
	mask := uint32(len(cells) - 1)
	ints := t.Ints
entries:
	for slot, k := range keys {
		h := hashes[slot]
		at := h & mask
		for cell := cells[at]; cell != 0; cell = cells[at] {
			if found := int(cell) - 1; held[found] == h && kept[found] == k {
				values[found] = vals[slot]
				continue entries
			}
			at = (at + 1) & mask
		}
		if isArrayIndex(k) {
			ints += oneArrayIndex
		}
		held, kept, values = append(held, h), append(kept, k), append(values, vals[slot])
		cells[at] = uint32(len(held))
	}
	index.hashes, t.Keys, t.Vals, t.Ints = held, kept, values, ints
}

// add appends an entry for a key that t does not hold.
func (t *table[A]) add(k string, v A) {
	if t.Index.built() {
		t.addHashed(k, hashOf(k), v)
		return
	}
	if isArrayIndex(k) {
		t.Ints += oneArrayIndex
	}
	t.Keys = append(t.Keys, k)
	t.Vals = append(t.Vals, v)
	if len(t.Keys) > scanLimit {
		t.Index = indexing(t.Keys, 2*len(t.Keys))
	}
}

// addHashed appends an entry for a key that t, which has an index, does not
// hold, and whose hash is h.
func (t *table[A]) addHashed(k string, h uint32, v A) {
	if isArrayIndex(k) {
		t.Ints += oneArrayIndex
	}
	t.Keys = append(t.Keys, k)
	t.Vals = append(t.Vals, v)
	t.Index.add(h)
}

// indexWithRoom is a copy of t's index, or a new one of its keys, with room
// for capacity entries.
func (t *table[A]) indexWithRoom(capacity int) Index {
	if !t.Index.built() {
		return indexing(t.Keys, capacity)
	}
	hashes := append(make([]uint32, 0, capacity), t.Index.hashes...)
	return reindexing(hashes, capacity)
}

// indexAll counts and indexes the distinct keys of a table built without
// either, as add would have one by one.
func (t *table[A]) indexAll() {
	for _, k := range t.Keys {
		if isArrayIndex(k) {
			t.Ints += oneArrayIndex
		}
	}
	if len(t.Keys) <= scanLimit {
		return
	}
	t.Index = indexing(t.Keys, len(t.Keys))
}

// order is the slots of t in property order: the array-index keys by value,
// then the other keys in insertion order.
func (t *table[A]) order() []int {
	type numbered struct {
		index uint32
		slot  int
	}
	indices := make([]numbered, 0, t.Ints/oneArrayIndex)
	others := make([]int, 0, len(t.Keys)-cap(indices))
	for slot, k := range t.Keys {
		if index, ok := arrayIndex(k); ok {
			indices = append(indices, numbered{index, slot})
		} else {
			others = append(others, slot)
		}
	}
	slices.SortFunc(indices, func(a, b numbered) int { return cmp.Compare(a.index, b.index) })
	slots := make([]int, 0, len(t.Keys))
	for _, entry := range indices {
		slots = append(slots, entry.slot)
	}
	return append(slots, others...)
}

// reordered is a table of t's keys and values in property order, without an index.
func (t *table[A]) reordered() *table[A] {
	slots := t.order()
	keys, vals := make([]string, len(slots)), make([]A, len(slots))
	for at, slot := range slots {
		keys[at], vals[at] = t.Keys[slot], t.Vals[slot]
	}
	return &table[A]{Keys: keys, Vals: vals}
}

// isArrayIndex tells whether JavaScript treats k as an array index, deciding
// most keys by their first byte.
func isArrayIndex(k string) bool {
	return len(k) > 0 && k[0]-'0' <= 9 && isArrayIndexOfDigits(k)
}

// isArrayIndexOfDigits is isArrayIndex of a key that starts with a digit, kept out of line so
// that isArrayIndex inlines where it decides most keys by their first byte.
//
//go:noinline
func isArrayIndexOfDigits(k string) bool {
	_, ok := arrayIndex(k)
	return ok
}

// arrayIndex is the value of a key that JavaScript treats as an array index:
// the canonical decimal form of an integer from 0 to 2^32 - 2.
func arrayIndex(k string) (uint32, bool) {
	if len(k) == 0 || len(k) > 10 || k[0] < '0' || k[0] > '9' || (k[0] == '0' && len(k) > 1) {
		return 0, false
	}
	var value uint64
	for i := 0; i < len(k); i++ {
		digit := k[i] - '0'
		if digit > 9 {
			return 0, false
		}
		value = value*10 + uint64(digit)
	}
	if value > math.MaxUint32-1 {
		return 0, false
	}
	return uint32(value), true
}

func (t *table[A]) remove(k string) {
	i, ok := t.slot(k)
	if !ok {
		return
	}
	if isArrayIndex(k) {
		t.Ints -= oneArrayIndex
	}
	copy(t.Keys[i:], t.Keys[i+1:])
	t.Keys = t.Keys[:len(t.Keys)-1]
	copy(t.Vals[i:], t.Vals[i+1:])
	var zero A
	t.Vals[len(t.Vals)-1] = zero
	t.Vals = t.Vals[:len(t.Vals)-1]
	if !t.Index.built() {
		return
	}
	t.Index = t.Index.without(i)
}

// each visits the entries in property order until yield returns false.
func (t *table[A]) each(yield func(string, A) bool) {
	if t.Ints >= oneArrayIndex {
		t.eachInPropertyOrder(yield)
		return
	}
	for i, k := range t.Keys {
		if !yield(k, t.Vals[i]) {
			return
		}
	}
}

func (t *table[A]) eachInPropertyOrder(yield func(string, A) bool) {
	for _, slot := range t.order() {
		if !yield(t.Keys[slot], t.Vals[slot]) {
			return
		}
	}
}

// Adopt makes m the table of keys and vals, which hold no key twice and which
// m takes over: a parser that builds its tables in chunks of its own fills
// them without copying the entries again.
func Adopt[A any](m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}, keys []string, vals []A) {
	t := of(m)
	t.Keys, t.Vals, t.Ints, t.Index = keys, vals, 0, Index{}
	for _, k := range keys {
		if isArrayIndex(k) {
			t.Ints += oneArrayIndex
		}
	}
	if len(keys) > scanLimit {
		t.Index = indexing(keys, len(keys))
	}
}

// WithValues is an object of source's keys, in its order, holding vals, one per key: a map over
// source that the program runs in a loop of its own. It shares source's keys and index.
func WithValues[B, A any](source *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}, vals []B) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []B
} {
	return out(sharing(of(source), vals))
}

// Keeping is an empty object with room for every entry of source, for a filter over source
// that the program runs in a loop of its own: Keep adds the entries it keeps, and Kept indexes
// them once they are all in.
func Keeping[B, A any](source *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []B
} {
	count := len(source.Keys)
	// Ints holds source's count until Kept counts the kept array-index keys, if source has any.
	kept := &table[B]{
		Ints: source.Ints &^ lent,
		Keys: make([]string, 0, count),
		Vals: make([]B, 0, count),
	}
	if source.Index.built() {
		kept.Index.hashes = make([]uint32, 0, count)
	}
	return out(kept)
}

// Keep adds source's entry at slot, holding v, to kept, which Keeping made for source. The
// entries go in the order they lie in source, which puts the kept keys in the same property
// order as visiting them in source's property order would.
func Keep[B, A any](kept *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []B
}, source *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []A
}, slot int, v B) {
	kept.Keys = append(kept.Keys, source.Keys[slot])
	kept.Vals = append(kept.Vals, v)
	if source.Index.built() {
		kept.Index.hashes = append(kept.Index.hashes, source.Index.hashes[slot])
	}
}

// Kept is kept once Keep has added every entry it keeps: indexed by the hashes its entries
// brought along, and counting its array-index keys.
func Kept[B any](kept *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []B
}) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []B
} {
	t := of(kept)
	hashes := t.Index.hashes
	t.Index = Index{}
	if t.Ints >= oneArrayIndex {
		t.Ints = 0
		for _, k := range t.Keys {
			if isArrayIndex(k) {
				t.Ints += oneArrayIndex
			}
		}
	}
	if len(t.Keys) > scanLimit {
		t.Index = reindexing(hashes, len(hashes))
	}
	return kept
}
