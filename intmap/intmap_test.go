package intmap

import (
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// entriesOf answers the map's keys and values in ascending order of the keys, as All and
// Backward yield them.
func entriesOf(t *testing.T, m *Map[int, int]) ([]int, []int) {
	t.Helper()
	var keys, values, backward []int
	for key, value := range m.All() {
		keys, values = append(keys, key), append(values, value)
	}
	for key := range m.Backward() {
		backward = append(backward, key)
	}
	slices.Reverse(backward)
	if !slices.Equal(keys, backward) {
		t.Fatalf("All %v and Backward %v disagree", keys, backward)
	}
	return keys, values
}

func agrees(t *testing.T, label string, m *Map[int, int], model map[int]int) {
	t.Helper()
	wantKeys := slices.Sorted(maps.Keys(model))
	keys, values := entriesOf(t, m)
	if !slices.Equal(keys, wantKeys) || m.Len() != len(model) {
		t.Fatalf("%s: %d keys (len %d), want %d", label, len(keys), m.Len(), len(wantKeys))
	}
	for at, key := range keys {
		if values[at] != model[key] {
			t.Fatalf("%s: %d holds %d, want %d", label, key, values[at], model[key])
		}
		if value, found := m.Lookup(key); !found || value != model[key] || m.Get(key) != value {
			t.Fatalf("%s: lookup of %d", label, key)
		}
	}
}

func TestAMapAgreesWithAGoMapOfTheSameWrites(t *testing.T) {
	for _, spread := range []int{50, 5000, 1 << 40} {
		random := rand.New(rand.NewPCG(1, uint64(spread)))
		m, other := New[int, int](), New[int, int]()
		model, otherModel := map[int]int{}, map[int]int{}
		for step := range 5000 {
			key := random.IntN(spread) - spread/2
			switch step % 6 {
			case 0, 1:
				m.Insert(key, step)
				model[key] = step
			case 2:
				Add(m, key, step)
				model[key] += step
			case 3:
				m.Delete(key)
				delete(model, key)
			case 4:
				_, held := model[key]
				if value, found := m.Lookup(key); found != held || value != model[key] {
					t.Fatalf("spread %d: lookup of %d", spread, key)
				}
			default:
				other.Insert(key, step)
				otherModel[key] = step
			}
		}
		agrees(t, "writes", m, model)
		clone := m.Clone()
		m.Difference(other)
		for key := range otherModel {
			delete(model, key)
		}
		agrees(t, "difference", m, model)
		if clone.Len() < m.Len() {
			t.Fatalf("spread %d: the clone lost entries", spread)
		}
	}
}

func TestKeysThatSpreadAndFillInAgainAreSlotsAgain(t *testing.T) {
	m := New[int, int]()
	model := map[int]int{}
	m.Insert(4000, 1)
	m.Insert(0, 2)
	model[4000], model[0] = 1, 2
	if m.table == nil {
		t.Fatalf("two keys 4000 apart are slots")
	}
	for key := range 1100 {
		m.Insert(key*3, key)
		model[key*3] = key
	}
	if m.table != nil {
		t.Fatalf("1100 keys in 4000 are still a table")
	}
	agrees(t, "filled in", m, model)
}

func TestTheNearestEntriesAreFoundOnBothSides(t *testing.T) {
	for _, step := range []int{1, 7, 1 << 30} {
		m := New[int, int]()
		for key := range 40 {
			m.Insert(key*step, key)
		}
		if key, value, found := m.AtMost(10*step, false); !found || key != 9*step || value != 9 {
			t.Fatalf("step %d: below %d is %d", step, 10*step, key)
		}
		if key, _, found := m.AtLeast(10*step+1, true); !found || key != 11*step {
			t.Fatalf("step %d: at least %d is %d", step, 10*step+1, key)
		}
		if key, _, found := m.Min(); !found || key != 0 {
			t.Fatalf("step %d: min %d", step, key)
		}
		if key, _, found := m.Max(); !found || key != 39*step {
			t.Fatalf("step %d: max %d", step, key)
		}
	}
}

type colour uint8

func TestAMapOfConstructorsWalksThemInOrder(t *testing.T) {
	m := NewSpanning[colour, string](3)
	m.Insert(2, "blue")
	m.Insert(0, "red")
	keys, values := m.Entries()
	if !slices.Equal(keys, []colour{0, 2}) || !slices.Equal(values, []string{"red", "blue"}) {
		t.Fatalf("entries %v %v", keys, values)
	}
	if m.Member(1) || m.Get(1) != "" {
		t.Fatalf("an absent constructor is found")
	}
}

func TestAnEmptyMapAnswersNothing(t *testing.T) {
	var m *Map[int, int]
	if m.Member(3) || m.Get(3) != 0 || m.Len() != 0 {
		t.Fatalf("nil map answers")
	}
	m.Delete(3)
	if m.Clone().Len() != 0 {
		t.Fatalf("clone of nil")
	}
}

func TestWritesAfterLookupsAndDeletesOfTheTableKeepTheirKeys(t *testing.T) {
	m := New[int, int]()
	for key := range 100 {
		m.Insert(key*1000, key)
	}
	if m.table == nil {
		t.Fatalf("keys 1000 apart are slots")
	}
	m.Lookup(5000)
	m.Delete(0)
	m.Insert(5000, 50)
	m.Lookup(7000)
	m.Insert(8000, 80)
	m.Insert(7000, 70)
	if m.Get(5000) != 50 || m.Get(7000) != 70 || m.Get(8000) != 80 || m.Get(99000) != 99 {
		t.Fatalf("writes after lookups: %d %d %d %d", m.Get(5000), m.Get(7000), m.Get(8000), m.Get(99000))
	}
}

func TestAWalkThatDeletesOrOverwritesItsEntriesSeesEveryOne(t *testing.T) {
	for _, step := range []int{1, 1000} {
		m := New[int, int]()
		for key := range 300 {
			m.Insert(key*step, key)
		}
		seen := 0
		for key, value := range m.All() {
			seen++
			if value%2 == 0 {
				m.Delete(key)
			} else {
				m.Insert(key, -value)
			}
		}
		keys, values := entriesOf(t, m)
		if seen != 300 || len(keys) != 150 || values[0] != -1 || keys[149] != 299*step {
			t.Fatalf("step %d: saw %d, kept %d", step, seen, len(keys))
		}
	}
}

func TestKeysAtTheEndsOfIntAreKeptWithAnyOthers(t *testing.T) {
	extremes := []int{math.MaxInt, math.MinInt, math.MaxInt - 1, math.MinInt + 1, 0, -1, 1, 1 << 62, -(1 << 62)}
	for _, first := range extremes {
		for _, second := range extremes {
			for _, third := range extremes {
				m, model := New[int, int](), map[int]int{}
				for at, key := range []int{first, second, third} {
					m.Insert(key, at)
					model[key] = at
				}
				agrees(t, "extremes", m, model)
				for _, key := range extremes {
					if _, want := model[key]; m.Member(key) != want {
						t.Fatalf("%d, %d, %d: member %d", first, second, third, key)
					}
				}
			}
		}
	}
}
