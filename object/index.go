package object

import (
	"hash/maphash"
	"unsafe"
)

// Index finds the slot of a key in a table of more than scanLimit keys. It
// keeps each entry's hash, by slot, and an open-addressed array whose cells
// hold a slot plus one, or zero where they are empty, at the position the
// slot's hash picks or the next free one after, so that a probe tells most
// keys apart by their hashes without reading the entries. A cell is four bytes,
// so that a new table's cells are little memory to fill. A table built from another one's
// entries takes their hashes along instead of hashing its keys again, and
// growing rehashes nothing.
//
// The zero Index indexes nothing: its table is scanned.
type Index struct {
	cells  []uint32
	hashes []uint32
}

// seed starts every hash at a value of this process's own, so that keys from outside cannot be
// picked to land in the same cells.
var seed = maphash.Comparable(maphash.MakeSeed(), 0)

// hashOf hashes a key a word at a time, read where it lies, as gopurs's hashObjectKey does (see
// THIRD_PARTY_NOTICES): a key of at most 8 bytes in one read of its two overlapping halves and
// one multiplication, cheaper than maphash's call for the short keys objects hold. The last step
// folds the high half into the low one, so the cell a hash picks depends on every byte.
func hashOf(k string) uint32 {
	length := len(k)
	if length > 8 {
		return hashOfLong(k)
	}
	start := unsafe.Pointer(unsafe.StringData(k))
	hash := seed ^ uint64(length)*0x9e3779b97f4a7c15
	switch {
	case length >= 4:
		low := uint64(*(*uint32)(start))
		high := uint64(*(*uint32)(unsafe.Add(start, length-4)))
		hash ^= low | high<<32
	case length > 0:
		hash ^= uint64(k[0])<<16 | uint64(k[length>>1])<<8 | uint64(k[length-1])
	}
	hash = (hash ^ hash>>30) * 0xbf58476d1ce4e5b9
	return uint32(hash ^ hash>>32)
}

// hashOfLong is hashOf of a key of more than 8 bytes, kept out of line so that hashOf inlines.
//
//go:noinline
func hashOfLong(k string) uint32 {
	length := len(k)
	start := unsafe.Pointer(unsafe.StringData(k))
	hash := seed ^ uint64(length)*0x9e3779b97f4a7c15
	for at := 0; at <= length-8; at += 8 {
		hash = (hash ^ *(*uint64)(unsafe.Add(start, at))) * 0x9e3779b97f4a7c15
	}
	hash = (hash ^ *(*uint64)(unsafe.Add(start, length-8))) * 0x9e3779b97f4a7c15
	hash = (hash ^ hash>>30) * 0xbf58476d1ce4e5b9
	return uint32(hash ^ hash>>32)
}

func (index *Index) built() bool {
	return index.cells != nil
}

// find is the slot of k, whose hash is h, among keys.
func (index *Index) find(keys []string, k string, h uint32) (int, bool) {
	mask := uint32(len(index.cells) - 1)
	for at := h & mask; ; at = (at + 1) & mask {
		cell := index.cells[at]
		if cell == 0 {
			return 0, false
		}
		slot := int(cell) - 1
		if index.hashes[slot] == h && keys[slot] == k {
			return slot, true
		}
	}
}

// add indexes the entry just appended at the end of the keys, whose hash is h.
func (index *Index) add(h uint32) {
	index.hashes = append(index.hashes, h)
	if 2*len(index.hashes) > len(index.cells) {
		index.rehash(cellsFor(len(index.hashes)))
		return
	}
	index.place(len(index.hashes)-1, h)
}

func (index *Index) place(slot int, h uint32) {
	mask := uint32(len(index.cells) - 1)
	at := h & mask
	for index.cells[at] != 0 {
		at = (at + 1) & mask
	}
	index.cells[at] = uint32(slot + 1)
}

// rehash places every entry again in count cells, from the hashes it keeps.
func (index *Index) rehash(count int) {
	index.cells = make([]uint32, count)
	for slot, h := range index.hashes {
		index.place(slot, h)
	}
}

// cellsFor is the number of cells for count entries: a power of two at least
// twice count, so that most keys are found at the first cell they look at.
func cellsFor(count int) int {
	cells := 16
	for cells < 2*count+2 {
		cells <<= 1
	}
	return cells
}

// indexing is an Index of keys made at once, with room for capacity entries.
func indexing(keys []string, capacity int) Index {
	hashes := make([]uint32, len(keys), max(capacity, len(keys)))
	for slot, k := range keys {
		hashes[slot] = hashOf(k)
	}
	return reindexing(hashes, capacity)
}

// reindexing is an Index of entries whose hashes are already known.
func reindexing(hashes []uint32, capacity int) Index {
	index := Index{hashes: hashes}
	index.rehash(cellsFor(max(capacity, len(hashes))))
	return index
}

func (index Index) clone() Index {
	if !index.built() {
		return Index{}
	}
	return Index{
		cells:  append([]uint32(nil), index.cells...),
		hashes: append([]uint32(nil), index.hashes...),
	}
}

// without is the Index of the entries left once the one at slot is removed
// and the later ones move down a slot.
func (index Index) without(slot int) Index {
	hashes := append(index.hashes[:slot:slot], index.hashes[slot+1:]...)
	return reindexing(hashes, len(hashes))
}
