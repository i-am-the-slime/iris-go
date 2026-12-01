package object

import (
	"strconv"
	"testing"
)

func TestIndexedTablesAgreeWithAMapThroughWritesDeletesAndCopies(t *testing.T) {
	m := New[int]()
	model := map[string]int{}
	state := uint64(7)
	next := func() int {
		state ^= state << 13
		state ^= state >> 7
		state ^= state << 17
		return int(state % 600)
	}
	for step := range 5000 {
		k := "k" + strconv.Itoa(next())
		switch next() % 4 {
		case 0:
			Delete(k, m)
			delete(model, k)
		default:
			Poke(k, step, m)
			model[k] = step
		}
		if step%500 == 0 {
			copied := CopyST(m)
			Poke("only-in-copy", 1, copied)
			if _, found := Lookup("only-in-copy", m); found {
				t.Fatal("a copy's write reached its source")
			}
		}
	}
	if Size(m) != len(model) {
		t.Fatalf("size %d, want %d", Size(m), len(model))
	}
	for k, v := range model {
		if got, found := Lookup(k, m); !found || got != v {
			t.Fatalf("%s = %d %v, want %d", k, got, found, v)
		}
	}
	for i := range 700 {
		k := "k" + strconv.Itoa(i)
		_, want := model[k]
		if _, found := Lookup(k, m); found != want {
			t.Fatalf("%s found %v, want %v", k, found, want)
		}
	}
	kept := FilterWithKey(func(k string, v int) bool { return v%2 == 0 }, m)
	merged := Union(kept, m)
	for k, v := range model {
		got, found := Lookup(k, kept)
		if found != (v%2 == 0) || (found && got != v) {
			t.Fatalf("filtered %s = %d %v", k, got, found)
		}
		if got, found := Lookup(k, merged); !found || got != v {
			t.Fatalf("merged %s = %d %v", k, got, found)
		}
	}
}
