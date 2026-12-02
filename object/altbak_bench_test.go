package object

import (
	"strconv"
	"testing"
)

// numberedKeys are "k0" to "k<count-1>" from the offset on, as altbak's Foreign.Object cases
// name their keys.
func numberedKeys(prefix string, offset int, count int) []string {
	keys := make([]string, count)
	for index := range keys {
		keys[index] = prefix + strconv.Itoa(index+offset)
	}
	return keys
}

func numberedObject(offset int, count int) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []int
} {
	m := NewWithCapacity[int](count)
	for index, key := range numberedKeys("k", offset, count) {
		Poke(key, index+1, m)
	}
	return m
}

func sumOf(m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []int
}) int {
	total := Size(m)
	for _, value := range InPropertyOrder(m).Vals {
		total += value
	}
	return total
}

func BenchmarkAltFromFoldable(b *testing.B) {
	keys := numberedKeys("k", 0, 1000)
	for b.Loop() {
		m := NewWithCapacity[int](len(keys))
		for index, key := range keys {
			Poke(key, index+1, m)
		}
		sumOf(m)
	}
}

func BenchmarkAltUnion(b *testing.B) {
	left, right := numberedObject(0, 1000), numberedObject(500, 1000)
	for b.Loop() {
		sumOf(Union(left, right))
	}
}

func BenchmarkAltMapFilter(b *testing.B) {
	m := numberedObject(0, 1000)
	for b.Loop() {
		sumOf(Filter(func(v int) bool { return v&1 == 0 }, FmapObject(m, func(v int) int { return v*3 + 1 })))
	}
}

func BenchmarkAltLookup(b *testing.B) {
	m := numberedObject(0, 1000)
	queries := make([]string, 1000)
	for index := range queries {
		if index%2 == 0 {
			queries[index] = "k" + strconv.Itoa(index)
		} else {
			queries[index] = "m" + strconv.Itoa(index)
		}
	}
	for b.Loop() {
		total := 0
		for _, query := range queries {
			value, _ := Lookup(query, m)
			total += value
		}
		_ = total
	}
}
