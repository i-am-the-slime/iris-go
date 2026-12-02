package oamap

import (
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"

	"github.com/i-am-the-slime/iris-go/prim"
)

type pair struct {
	number int
	text   string
}

func hashPair(key pair) uint32 { return Combine(Int(key.number), String(key.text)) }

func comparePair(left pair, right pair) int {
	if left.number != right.number {
		return left.number - right.number
	}
	return prim.CompareString(left.text, right.text)
}

func TestAMapOfStringsAgreesWithAGoMapOfTheSameWrites(t *testing.T) {
	random := rand.New(rand.NewPCG(3, 4))
	words := []string{"ﬀ", "𝒜", "", "a", "zz"}
	m := NewStrings[int](0)
	model := map[string]int{}
	for step := range 5000 {
		key := words[random.IntN(len(words))] + strconv.Itoa(random.IntN(700))
		switch step % 4 {
		case 3:
			m.Delete(key)
			delete(model, key)
		default:
			m.Insert(key, step)
			model[key] = step
		}
		if step%997 == 0 {
			checkStrings(t, m, model)
		}
	}
	checkStrings(t, m, model)
	*m.Entry("added") += 2
	*m.Entry("added") += 3
	model["added"] += 5
	checkStrings(t, m, model)
	clone := m.Clone()
	m.Difference(clone)
	if m.Len() != 0 || clone.Len() != len(model) {
		t.Fatalf("difference with its clone left %d, clone %d", m.Len(), clone.Len())
	}
}

func checkStrings(t *testing.T, m *Map[string, int], model map[string]int) {
	t.Helper()
	want := slices.SortedFunc(maps.Keys(model), prim.CompareString)
	keys, values := m.Entries()
	if !slices.Equal(keys, want) {
		t.Fatalf("keys %v, want %v", keys, want)
	}
	for at, key := range keys {
		if values[at] != model[key] || m.Get(key) != model[key] || !m.Member(key) {
			t.Fatalf("%q holds %d, want %d", key, values[at], model[key])
		}
	}
	if len(want) > 1 {
		below, _, _ := m.AtMost(want[1], false)
		above, _, _ := m.AtLeast(want[0], false)
		if below != want[0] || above != want[1] {
			t.Fatalf("next to %q and %q: %q, %q", want[0], want[1], below, above)
		}
	}
}

func TestAMapOfPairsFindsAndSortsItsKeys(t *testing.T) {
	m := New[pair, int](hashPair, comparePair)
	for index := range 300 {
		m.Insert(pair{index % 7, "t" + strconv.Itoa(index%13)}, index)
	}
	m.Delete(pair{0, "t0"})
	keys, _ := m.Entries()
	if !slices.IsSortedFunc(keys, comparePair) || len(keys) != 90 {
		t.Fatalf("%d keys, sorted %v", len(keys), slices.IsSortedFunc(keys, comparePair))
	}
	if m.Member(pair{0, "t0"}) || !m.Member(pair{6, "t12"}) {
		t.Fatal("membership is wrong")
	}
}

func TestProductsArrangedByTheirFieldsSortAsTheirComparisonDoes(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6))
	words := []string{"ﬀ", "𝒜", "", "a", "zz", "tag_1", "tag_10"}
	for _, ordered := range []bool{true, false} {
		chosen := words
		if !ordered {
			chosen = words[2:]
		}
		text := func(key pair) string { return key.text }
		number := func(key pair) int64 { return int64(key.number) }
		m := NewProducts[pair, int](hashPair, comparePair, text, []func(pair) int64{number}, 0)
		for index := range 400 {
			key := pair{random.IntN(9) - 4, chosen[random.IntN(len(chosen))] + strconv.Itoa(random.IntN(5))}
			m.Insert(key, index)
		}
		keys, _ := m.Entries()
		if !slices.IsSortedFunc(keys, comparePair) {
			t.Fatalf("keys out of order: %v", keys)
		}
	}
}

func TestKeysThatDifferInALateByteLandApart(t *testing.T) {
	slots := map[uint32]bool{}
	for index := range 1000 {
		slots[String("k"+strconv.Itoa(index))&2047] = true
	}
	if len(slots) < 700 {
		t.Fatalf("1000 keys share %d of 2048 slots", len(slots))
	}
}

func TestALoopFromTheLastEntryMayDeleteTheEntryItIsGiven(t *testing.T) {
	m := NewStrings[int](0)
	model := map[string]int{}
	for number := range 1000 {
		key := "k" + strconv.Itoa(number*7919%1000)
		m.Insert(key, number)
		model[key] = number
	}
	visited := 0
	for key, value := range m.EachFromLast() {
		visited++
		if value%3 != 0 {
			m.Delete(key)
			delete(model, key)
		}
	}
	if visited != 1000 {
		t.Fatalf("visited %d entries, want 1000", visited)
	}
	checkStrings(t, m, model)
}

func TestAValueTakenAndPutBackAgreesWithAGoMapWhateverCameBetween(t *testing.T) {
	random := rand.New(rand.NewPCG(5, 6))
	m := NewStrings[int](0)
	pairs := New[pair, int](hashPair, comparePair)
	model := map[string]int{}
	counts := map[pair]int{}
	for step := range 5000 {
		key := "key" + strconv.Itoa(random.IntN(300))
		old, found := m.Take(key)
		if found != (model[key] != 0) || old != model[key] {
			t.Fatalf("took %d, %v under %q, want %d", old, found, key, model[key])
		}
		switch step % 5 {
		case 3:
			other := "key" + strconv.Itoa(random.IntN(300))
			m.Delete(other)
			delete(model, other)
		case 4:
			other := "key" + strconv.Itoa(random.IntN(300))
			m.Insert(other, step+1)
			model[other] = step + 1
		}
		// An equal String that is not the one taken is put back by a search.
		given := key
		if step%7 == 0 {
			given = string([]byte(key))
		}
		if !m.PutBack(given, old+step+1) {
			m.Insert(given, old+step+1)
		}
		model[key] = old + step + 1
		pair := pair{step % 50, key}
		counted, _ := pairs.Take(pair)
		if !pairs.PutBack(pair, counted+1) {
			pairs.Insert(pair, counted+1)
		}
		counts[pair]++
	}
	checkStrings(t, m, model)
	if m.PutBack("key1", 0) {
		t.Fatalf("put back a value nothing took")
	}
	for pair, count := range counts {
		if pairs.Get(pair) != count {
			t.Fatalf("%v counted %d, want %d", pair, pairs.Get(pair), count)
		}
	}
	if pairs.Len() != len(counts) {
		t.Fatalf("%d pairs, want %d", pairs.Len(), len(counts))
	}
}

func TestASmallMapAgreesWithAGoMapAsItGrowsPastSmallAndShrinksBack(t *testing.T) {
	random := rand.New(rand.NewPCG(7, 8))
	for _, size := range []int{0, 3, smallSize, smallSize + 1} {
		m := NewStrings[int](size)
		model := map[string]int{}
		for step := range 400 {
			key := "k" + strconv.Itoa(random.IntN(smallSize+3))
			switch random.IntN(5) {
			case 0:
				m.Delete(key)
				delete(model, key)
			case 1:
				*m.Entry(key) += step
				model[key] += step
			case 2:
				if value, found := m.Take(key); found && !m.PutBack(key, value+1) {
					t.Fatalf("%q was taken but not put back", key)
				}
				if _, found := model[key]; found {
					model[key]++
				}
			default:
				m.Insert(key, step)
				model[key] = step
			}
			if m.Len() != len(model) {
				t.Fatalf("size %d: %d entries, want %d", size, m.Len(), len(model))
			}
			checkStrings(t, m, model)
		}
	}
}
