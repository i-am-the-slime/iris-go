package intset

import (
	"maps"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// keysOf answers the set's keys in ascending order, as All and Backward yield them.
func keysOf(t *testing.T, s *Set) []int {
	t.Helper()
	var forward, backward []int
	for key := range s.All() {
		forward = append(forward, key)
	}
	for key := range s.Backward() {
		backward = append(backward, key)
	}
	slices.Reverse(backward)
	if !slices.Equal(forward, backward) {
		t.Fatalf("All %v and Backward %v disagree", forward, backward)
	}
	return forward
}

func TestASetAgreesWithAGoMapOfTheSameWrites(t *testing.T) {
	for _, spread := range []int{50, 5000, 1 << 40} {
		random := rand.New(rand.NewPCG(1, uint64(spread)))
		set, other := New(), New()
		model, otherModel := map[int]struct{}{}, map[int]struct{}{}
		for step := range 3000 {
			key := random.IntN(spread) - spread/2
			switch step % 5 {
			case 0, 1, 2:
				set.Insert(key, struct{}{})
				model[key] = struct{}{}
			case 3:
				set.Delete(key)
				delete(model, key)
			default:
				other.Insert(key, struct{}{})
				otherModel[key] = struct{}{}
			}
		}
		clone := set.Clone()
		set.Difference(other)
		for key := range otherModel {
			delete(model, key)
		}
		want := slices.Sorted(maps.Keys(model))
		if got := keysOf(t, set); !slices.Equal(got, want) || set.Len() != len(want) {
			t.Fatalf("spread %d: keys %v, want %v", spread, got, want)
		}
		for _, key := range want {
			if !set.Member(key) || clone.Member(key) != true {
				t.Fatalf("spread %d: %d missing", spread, key)
			}
		}
		if len(want) > 0 {
			least, _, _ := set.Min()
			greatest, _, _ := set.Max()
			if least != want[0] || greatest != want[len(want)-1] {
				t.Fatalf("spread %d: least %d greatest %d", spread, least, greatest)
			}
			below, _, found := set.AtMost(want[len(want)-1], false)
			if len(want) > 1 && (!found || below != want[len(want)-2]) {
				t.Fatalf("spread %d: below the greatest %d", spread, below)
			}
		}
	}
}

func TestAnEmptySetHasNoKeys(t *testing.T) {
	var empty *Set
	if empty.Len() != 0 || empty.Member(3) || len(keysOf(t, New())) != 0 {
		t.Fatal("an empty set holds keys")
	}
	if _, _, found := New().Min(); found {
		t.Fatal("an empty set has a least key")
	}
}

func TestUnionAndIntersectionAgreeWithGoMaps(t *testing.T) {
	for _, spread := range []int{40, 3000, 1 << 40} {
		random := rand.New(rand.NewPCG(2, uint64(spread)))
		left, right := New(), New()
		leftModel, rightModel := map[int]struct{}{}, map[int]struct{}{}
		for range 800 {
			key := random.IntN(spread) - spread/3
			left.Insert(key, struct{}{})
			leftModel[key] = struct{}{}
			key = random.IntN(spread) + spread/4
			right.Insert(key, struct{}{})
			rightModel[key] = struct{}{}
		}
		shared := left.Intersection(right)
		var wantShared []int
		for key := range leftModel {
			if _, found := rightModel[key]; found {
				wantShared = append(wantShared, key)
			}
		}
		slices.Sort(wantShared)
		if got := keysOf(t, shared); !slices.Equal(got, wantShared) || shared.Len() != len(wantShared) {
			t.Fatalf("spread %d: intersection %v, want %v", spread, got, wantShared)
		}
		left.Union(right)
		maps.Copy(leftModel, rightModel)
		want := slices.Sorted(maps.Keys(leftModel))
		if got := keysOf(t, left); !slices.Equal(got, want) || left.Len() != len(want) {
			t.Fatalf("spread %d: union has %d keys, want %d", spread, left.Len(), len(want))
		}
	}
}

func TestKeysAtTheEndsOfIntAreKeptWithAnyOthers(t *testing.T) {
	extremes := []int{math.MaxInt, math.MinInt, math.MaxInt - 1, math.MinInt + 1, 0, -1, 1, 1 << 62, -(1 << 62)}
	for _, first := range extremes {
		for _, second := range extremes {
			for _, third := range extremes {
				set, model := New(), map[int]struct{}{}
				for _, key := range []int{first, second, third} {
					set.Insert(key, struct{}{})
					model[key] = struct{}{}
				}
				if keys := keysOf(t, set); !slices.Equal(keys, slices.Sorted(maps.Keys(model))) {
					t.Fatalf("%d, %d, %d: keys %v", first, second, third, keys)
				}
				for _, key := range extremes {
					if _, want := model[key]; set.Member(key) != want {
						t.Fatalf("%d, %d, %d: member %d", first, second, third, key)
					}
				}
				union := New()
				union.Insert(first, struct{}{})
				union.Union(set)
				if keys := keysOf(t, union); !slices.Equal(keys, slices.Sorted(maps.Keys(model))) {
					t.Fatalf("%d, %d, %d: union %v", first, second, third, keys)
				}
			}
		}
	}
}
