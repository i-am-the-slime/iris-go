// Package intset is a set of Ints, a Data.Set Int or a Data.Map Int Unit, that one owner changes
// in place, as the compiler's Go maps are changed.
//
// Keys that lie close together are the bits of a run of words: membership is a bit test, the
// keys in ascending order a walk over the set bits, and union, intersection and difference a word
// at a time. Keys spread too far apart for the words to stay small are a Go map instead, and
// sorted once a walk asks for their order. The words follow gopurs's ordIntFlat bit set (see
// THIRD_PARTY_NOTICES).
package intset

import (
	"math/bits"
	"slices"
)

// Set holds its keys as words or as a table, never both. The zero value is empty.
type Set struct {
	// words[w]'s bit b holds base + 64*w + b; it is nil while the keys are a table.
	words []uint64
	base  int
	count int
	// table holds the keys when they spread too far for the words.
	table map[int]struct{}
	// sorted holds the table's keys in ascending order, nil when a write made it stale.
	sorted []int
}

// wordsReach bounds the keys the words hold to those from -wordsReach to wordsReach-1, so that
// the spans between them and the bounds of the words stay far from overflowing an int. The table
// holds keys beyond, such as top and bottom.
const wordsReach = 1 << 61

func withinWordsReach(key int) bool {
	return uint(key+wordsReach) < 2*wordsReach
}

// minimumWords is how many words a set may span whatever its size: 64 words span 4096 keys.
const minimumWords = 64

// New answers an empty set.
func New() *Set {
	return &Set{}
}

// wordsAllowed is how many words a set of count keys may span before it becomes a table: about
// a word per key, so that a word holds a key on average.
func wordsAllowed(count int) int {
	return max(minimumWords, count)
}

func (s *Set) Len() int {
	if s == nil {
		return 0
	}
	return s.count
}

func (s *Set) Member(key int) bool {
	if s == nil {
		return false
	}
	if s.table != nil {
		_, found := s.table[key]
		return found
	}
	offset := key - s.base
	if offset < 0 {
		return false
	}
	word := offset >> 6
	return word < len(s.words) && s.words[word]&(1<<(offset&63)) != 0
}

func (s *Set) Lookup(key int) (struct{}, bool) {
	return struct{}{}, s.Member(key)
}

func (s *Set) Get(int) struct{} {
	return struct{}{}
}

// Insert adds the key; the value is Unit.
func (s *Set) Insert(key int, _ struct{}) {
	offset := uint(key - s.base)
	if offset < uint(len(s.words))*64 {
		word, bit := &s.words[offset>>6], uint64(1)<<(offset&63)
		if *word&bit == 0 {
			*word |= bit
			s.count++
		}
		return
	}
	s.insertFar(key)
}

// insertFar adds a key outside the words, or to the table.
func (s *Set) insertFar(key int) {
	if s.table != nil {
		if _, found := s.table[key]; !found {
			s.table[key] = struct{}{}
			s.count++
			s.sorted = nil
		}
		return
	}
	if len(s.words) == 0 && withinWordsReach(key) {
		s.base = key &^ 63
		s.words = append(s.words[:0], 0)
	}
	offset := key - s.base
	if offset < 0 || offset>>6 >= len(s.words) {
		if !withinWordsReach(key) || !s.reach(key) {
			s.becomeTable()
			s.Insert(key, struct{}{})
			return
		}
		offset = key - s.base
	}
	word, bit := offset>>6, uint64(1)<<(offset&63)
	if s.words[word]&bit == 0 {
		s.words[word] |= bit
		s.count++
	}
}

// reach grows the words to span the key, unless they would span too many: whether they do.
func (s *Set) reach(key int) bool {
	low := min(s.base, key&^63)
	high := max(s.base+64*len(s.words), (key&^63)+64)
	span := (high - low) >> 6
	if span > wordsAllowed(s.count+1) {
		return false
	}
	if low == s.base && span <= cap(s.words) {
		s.words = s.words[:span]
		return true
	}
	grown := make([]uint64, span, span+span/2)
	copy(grown[(s.base-low)>>6:], s.words)
	s.words, s.base = grown, low
	return true
}

func (s *Set) becomeTable() {
	table := make(map[int]struct{}, s.count+1)
	for key := range s.All() {
		table[key] = struct{}{}
	}
	s.words, s.table, s.sorted = nil, table, nil
}

func (s *Set) Delete(key int) {
	if s == nil || s.count == 0 {
		return
	}
	if s.table != nil {
		if _, found := s.table[key]; found {
			delete(s.table, key)
			s.count--
			s.sorted = nil
		}
		return
	}
	offset := key - s.base
	if offset < 0 || offset>>6 >= len(s.words) {
		return
	}
	word, bit := offset>>6, uint64(1)<<(offset&63)
	if s.words[word]&bit != 0 {
		s.words[word] &^= bit
		s.count--
	}
}

// Clone answers a set of the same keys that writes to either leave the other as it is.
func (s *Set) Clone() *Set {
	if s == nil {
		return New()
	}
	clone := &Set{base: s.base, count: s.count}
	if s.table != nil {
		clone.table = make(map[int]struct{}, len(s.table))
		for key := range s.table {
			clone.table[key] = struct{}{}
		}
		clone.sorted = s.sorted
		return clone
	}
	clone.words = slices.Clone(s.words)
	return clone
}

// Difference deletes the keys of the other set.
func (s *Set) Difference(other *Set) {
	if s == nil || other == nil || other.count == 0 || s.count == 0 {
		return
	}
	if s == other {
		*s = Set{}
		return
	}
	if s.table != nil || other.table != nil {
		for key := range other.All() {
			s.Delete(key)
		}
		return
	}
	low := max(s.base, other.base)
	high := min(s.base+64*len(s.words), other.base+64*len(other.words))
	for at := low; at < high; at += 64 {
		mine := &s.words[(at-s.base)>>6]
		removed := *mine & other.words[(at-other.base)>>6]
		*mine &^= removed
		s.count -= bits.OnesCount64(removed)
	}
}

// keys answers the table's keys in ascending order.
func (s *Set) keys() []int {
	if s.sorted == nil {
		sorted := make([]int, 0, len(s.table))
		for key := range s.table {
			sorted = append(sorted, key)
		}
		slices.Sort(sorted)
		s.sorted = sorted
	}
	return s.sorted
}

// All yields the keys in ascending order, each with Unit.
func (s *Set) All() func(yield func(int, struct{}) bool) {
	return func(yield func(int, struct{}) bool) {
		if s == nil || s.count == 0 {
			return
		}
		if s.table != nil {
			for _, key := range s.keys() {
				if !yield(key, struct{}{}) {
					return
				}
			}
			return
		}
		for word, set := range s.words {
			for set != 0 {
				bit := bits.TrailingZeros64(set)
				if !yield(s.base+64*word+bit, struct{}{}) {
					return
				}
				set &= set - 1
			}
		}
	}
}

// Backward yields the keys in descending order, each with Unit.
func (s *Set) Backward() func(yield func(int, struct{}) bool) {
	return func(yield func(int, struct{}) bool) {
		if s == nil || s.count == 0 {
			return
		}
		if s.table != nil {
			keys := s.keys()
			for at := len(keys) - 1; at >= 0; at-- {
				if !yield(keys[at], struct{}{}) {
					return
				}
			}
			return
		}
		for word := len(s.words) - 1; word >= 0; word-- {
			set := s.words[word]
			for set != 0 {
				bit := 63 - bits.LeadingZeros64(set)
				if !yield(s.base+64*word+bit, struct{}{}) {
					return
				}
				set &^= 1 << bit
			}
		}
	}
}

// Entries answers the keys in ascending order and as many Units.
func (s *Set) Entries() ([]int, []struct{}) {
	keys := make([]int, 0, s.Len())
	for key := range s.All() {
		keys = append(keys, key)
	}
	return keys, make([]struct{}, len(keys))
}

func (s *Set) Min() (int, struct{}, bool) {
	for key := range s.All() {
		return key, struct{}{}, true
	}
	return 0, struct{}{}, false
}

func (s *Set) Max() (int, struct{}, bool) {
	for key := range s.Backward() {
		return key, struct{}{}, true
	}
	return 0, struct{}{}, false
}

// AtMost answers the greatest key at most the key, or below it when the key itself does not
// count.
func (s *Set) AtMost(key int, counts bool) (int, struct{}, bool) {
	if !counts {
		key--
	}
	for candidate := range s.Backward() {
		if candidate <= key {
			return candidate, struct{}{}, true
		}
	}
	return 0, struct{}{}, false
}

// AtLeast answers the least key at least the key, or above it when the key itself does not
// count.
func (s *Set) AtLeast(key int, counts bool) (int, struct{}, bool) {
	if !counts {
		key++
	}
	for candidate := range s.All() {
		if candidate >= key {
			return candidate, struct{}{}, true
		}
	}
	return 0, struct{}{}, false
}

// Union adds the keys of the other set, a word at a time where both are words that together
// span few enough.
func (s *Set) Union(other *Set) {
	if other == nil || other.count == 0 || s == other {
		return
	}
	if s.count == 0 && s.table == nil {
		*s = *other.Clone()
		return
	}
	if s.table == nil && other.table == nil {
		low := min(s.base, other.base)
		high := max(s.base+64*len(s.words), other.base+64*len(other.words))
		if span := (high - low) >> 6; span <= wordsAllowed(s.count+other.count) {
			if low != s.base || span > len(s.words) {
				grown := make([]uint64, span)
				copy(grown[(s.base-low)>>6:], s.words)
				s.words, s.base = grown, low
			}
			count := 0
			offset := (other.base - s.base) >> 6
			for at, word := range other.words {
				s.words[offset+at] |= word
			}
			for _, word := range s.words {
				count += bits.OnesCount64(word)
			}
			s.count = count
			return
		}
	}
	for key := range other.All() {
		s.Insert(key, struct{}{})
	}
}

// Intersection answers a new set of the keys both hold.
func (s *Set) Intersection(other *Set) *Set {
	made := New()
	if s.Len() == 0 || other.Len() == 0 {
		return made
	}
	if s.table == nil && other.table == nil {
		low := max(s.base, other.base)
		high := min(s.base+64*len(s.words), other.base+64*len(other.words))
		if low >= high {
			return made
		}
		made.base = low
		made.words = make([]uint64, (high-low)>>6)
		for at := range made.words {
			word := s.words[(low-s.base)>>6+at] & other.words[(low-other.base)>>6+at]
			made.words[at] = word
			made.count += bits.OnesCount64(word)
		}
		return made
	}
	smaller, larger := s, other
	if larger.Len() < smaller.Len() {
		smaller, larger = larger, smaller
	}
	for key := range smaller.All() {
		if larger.Member(key) {
			made.Insert(key, struct{}{})
		}
	}
	return made
}
