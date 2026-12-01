package object

import "hash/maphash"

// Index finds the slot of a key in a table of more than scanLimit keys. It
// keeps each entry's hash, by slot, and an open-addressed array whose cells
// hold a hash and its slot plus one, or zero where they are empty, at the
// position the hash picks or the next free one after, so that a probe tells
// most keys apart without reading the entries. A table built from another one's
// entries takes their hashes along instead of hashing its keys again, and
// growing rehashes nothing.
//
// The zero Index indexes nothing: its table is scanned.
type Index struct {
	cells  []uint64
	hashes []uint32
}

var seed = maphash.MakeSeed()

func hashOf(k string) uint32 {
	return uint32(maphash.String(seed, k))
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
		slot := int(uint32(cell)) - 1
		if uint32(cell>>32) == h && keys[slot] == k {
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
	index.cells[at] = uint64(h)<<32 | uint64(slot+1)
}

// rehash places every entry again in count cells, from the hashes it keeps.
func (index *Index) rehash(count int) {
	index.cells = make([]uint64, count)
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
		cells:  append([]uint64(nil), index.cells...),
		hashes: append([]uint32(nil), index.hashes...),
	}
}

// without is the Index of the entries left once the one at slot is removed
// and the later ones move down a slot.
func (index Index) without(slot int) Index {
	hashes := append(index.hashes[:slot:slot], index.hashes[slot+1:]...)
	return reindexing(hashes, len(hashes))
}
