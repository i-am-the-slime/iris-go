package object

import (
	"reflect"
	"slices"
	"strconv"
	"testing"
)

func build(entries ...string) *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []string
} {
	m := New[string]()
	for _, k := range entries {
		Poke(k, k+"!", m)
	}
	return m
}

func TestKeysEnumerateArrayIndicesAscendingBeforeOtherKeysInInsertionOrder(t *testing.T) {
	m := build("b", "10", "a", "2", "01", "4294967295", "4294967294", "-1", "0", "1.5")
	got := Keys(m)
	want := []string{"0", "2", "10", "4294967294", "b", "a", "01", "4294967295", "-1", "1.5"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Keys = %v, want %v", got, want)
	}
	for _, k := range want {
		if value, _ := Lookup(k, m); value != k+"!" {
			t.Fatalf("Lookup %s = %q", k, value)
		}
	}
}

func TestArrayIndexKeysKeepTheirOrderThroughEveryWrite(t *testing.T) {
	small := FromEntries([]string{"b", "3", "1"}, []int{1, 2, 3})
	inserted := Insert("2", 4, small)
	if got := Keys(inserted); !reflect.DeepEqual(got, []string{"1", "2", "3", "b"}) {
		t.Fatalf("Insert Keys = %v", got)
	}
	if got := Keys(small); !reflect.DeepEqual(got, []string{"1", "3", "b"}) {
		t.Fatalf("source Keys = %v", got)
	}
	owned := Lend(inserted)
	for i := 20; i > 4; i-- {
		owned = InsertOwned(strconv.Itoa(i), i, owned)
	}
	owned = RemoveOwned("3", owned)
	want := []string{"1", "2"}
	for i := 5; i <= 20; i++ {
		want = append(want, strconv.Itoa(i))
	}
	want = append(want, "b")
	if got := Keys(owned); !reflect.DeepEqual(got, want) {
		t.Fatalf("owned Keys = %v", got)
	}
	for i, k := range owned.Keys {
		if slot, _ := Slot(owned, k); slot != i {
			t.Fatalf("Slot %s = %d, want %d", k, slot, i)
		}
	}
}

func TestPokeKeepsPositionAndDeleteReindexes(t *testing.T) {
	m := build("x", "y", "z")
	Poke("x", "again", m)
	Delete("y", m)
	Poke("y", "back", m)
	if got := Keys(m); !reflect.DeepEqual(got, []string{"x", "z", "y"}) {
		t.Fatalf("Keys = %v", got)
	}
	if got, _ := Lookup("x", m); got != "again" {
		t.Fatalf("Lookup x = %q", got)
	}
	if _, found := Lookup("y", Empty[string]()); found {
		t.Fatal("Lookup in an empty object found y")
	}
	if got, _ := Lookup("z", m); got != "z!" {
		t.Fatalf("Lookup z = %q", got)
	}
}

func TestCopyIsIndependentOfItsSource(t *testing.T) {
	m := build("a")
	c := CopyST(m)
	Poke("b", "b!", c)
	if Size(m) != 1 || Size(c) != 2 {
		t.Fatalf("sizes %d %d", Size(m), Size(c))
	}
}

func TestEmptyAcceptsReadsAndWrites(t *testing.T) {
	e := Empty[int]()
	if Size(e) != 0 || len(Keys(e)) != 0 {
		t.Fatal("empty is not empty")
	}
	Poke("k", 1, CopyST(e))
}

func TestFromEntriesKeepsAssignmentOrderAfterArrayIndices(t *testing.T) {
	m := FromEntries([]string{"zeta", "1", "alpha"}, []int{1, 2, 3})
	if got := Keys(m); !reflect.DeepEqual(got, []string{"1", "zeta", "alpha"}) {
		t.Fatalf("Keys = %v", got)
	}
	if got, _ := Lookup("alpha", m); got != 3 {
		t.Fatalf("Lookup alpha = %d", got)
	}
}

func TestTablesFindKeysBeforeAndAfterTheyOutgrowScanning(t *testing.T) {
	m := New[int]()
	keys := []string{}
	for i := range 3 * scanLimit {
		key := string(rune('a' + i))
		keys = append(keys, key)
		Poke(key, i, m)
		if m.Index.built() != (len(m.Keys) > scanLimit) {
			t.Fatalf("with %d keys Index is %v", len(m.Keys), m.Index)
		}
		for j, earlier := range keys {
			if got, found := Lookup(earlier, m); !found || got != j {
				t.Fatalf("after %d pokes %s = %d", i+1, earlier, got)
			}
		}
	}
	if got := Keys(m); !reflect.DeepEqual(got, keys) {
		t.Fatalf("Keys = %v", got)
	}
}

func TestScannedTablesDeleteAndCopy(t *testing.T) {
	m := FromEntries([]string{"x", "y", "z", "y"}, []int{1, 2, 3, 4})
	if m.Index.built() || !reflect.DeepEqual(m.Keys, []string{"x", "y", "z"}) || UnsafeIndex(m, "y") != 4 {
		t.Fatalf("FromEntries = %+v", *m)
	}
	c := CopyST(m)
	Delete("x", c)
	if _, found := Slot(c, "x"); found || UnsafeIndex(c, "z") != 3 || UnsafeIndex(m, "x") != 1 {
		t.Fatalf("copy %+v, source %+v", *c, *m)
	}
}

func entries(m *struct {
	Index Index
	Ints  int
	Keys  []string
	Vals  []string
}) []string {
	return ToArrayWithKey(func(k, v string) string { return k + "=" + v }, m)
}

func TestInsertAndRemoveLeaveTheirSourceUnchanged(t *testing.T) {
	small := build("a", "b")
	large := build("a", "b", "c", "d", "e", "f", "g", "h", "i", "j")
	for _, m := range []*struct {
		Index Index
		Ints  int
		Keys  []string
		Vals  []string
	}{small, large} {
		before := entries(m)
		replaced := Insert("a", "new", m)
		added := Insert("z", "z!", m)
		removed := Remove("b", m)
		if got := entries(m); !reflect.DeepEqual(got, before) {
			t.Fatalf("source changed to %v", got)
		}
		if got := entries(replaced)[0]; got != "a=new" {
			t.Fatalf("replaced first entry = %v", got)
		}
		if got := Keys(added); got[len(got)-1] != "z" || len(got) != len(before)+1 {
			t.Fatalf("added keys = %v", got)
		}
		if got := Keys(removed); len(got) != len(before)-1 || slices.Contains(got, "b") {
			t.Fatalf("removed keys = %v", got)
		}
		if Remove("missing", m) != m {
			t.Fatal("removing a missing key copied the object")
		}
	}
}

func TestOwnedWritesToALentObjectLeaveTheLenderUnchanged(t *testing.T) {
	lender := build("a", "b", "c", "d", "e", "f", "g", "h", "i", "j")
	mapped := FmapObject(lender, func(v string) string { return v + "?" })
	before := entries(lender)
	borrowed := Lend(mapped)
	for _, k := range []string{"a", "k", "l"} {
		borrowed = InsertOwned(k, k+"*", borrowed)
	}
	borrowed = RemoveOwned("b", borrowed)
	if got := entries(lender); !reflect.DeepEqual(got, before) {
		t.Fatalf("lender changed to %v", got)
	}
	if got := Keys(mapped); len(got) != 10 || got[1] != "b" {
		t.Fatalf("mapped keys changed to %v", got)
	}
	want := []string{"a=a*", "c=c!?", "d=d!?", "e=e!?", "f=f!?", "g=g!?", "h=h!?", "i=i!?", "j=j!?", "k=k*", "l=l*"}
	if got := entries(borrowed); !reflect.DeepEqual(got, want) {
		t.Fatalf("borrowed = %v", got)
	}
}

func TestOwnedInsertsGrowInLinearTime(t *testing.T) {
	m := Lend(Empty[int]())
	keys := make([]string, 20000)
	for i := range keys {
		keys[i] = string(rune('a'+i%26)) + string(rune(i))
	}
	allocations := testing.AllocsPerRun(1, func() {
		m = Lend(Empty[int]())
		for i, k := range keys {
			m = InsertOwned(k, i, m)
		}
	})
	if allocations > 200 {
		t.Fatalf("%v allocations for %d inserts", allocations, len(keys))
	}
	if int(Size(m)) != len(keys) {
		t.Fatalf("size = %d", Size(m))
	}
}

func BenchmarkInsertOwned(b *testing.B) {
	keys := make([]string, 10000)
	for i := range keys {
		keys[i] = string(rune('a'+i%26)) + string(rune(i))
	}
	for b.Loop() {
		m := Lend(Empty[int]())
		for i, k := range keys {
			m = InsertOwned(k, i, m)
		}
	}
}

func TestPokeAbsentAppendsWhatSlotDidNotFind(t *testing.T) {
	m := NewWithCapacity[string](3)
	for _, k := range []string{"b", "7", "a", "b", "7"} {
		if slot, found := Slot(m, k); found {
			m.Vals[slot] += "+"
		} else {
			PokeAbsent(k, k, m)
		}
	}
	if got, want := entries(m), []string{"7=7+", "b=b+", "a=a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("entries = %v, want %v", got, want)
	}
}

func TestNewWithCapacityFillsWithoutGrowing(t *testing.T) {
	keys := make([]string, 1000)
	for i := range keys {
		keys[i] = "key" + strconv.Itoa(i)
	}
	var m *struct {
		Index Index
		Ints  int
		Keys  []string
		Vals  []int
	}
	allocations := testing.AllocsPerRun(10, func() {
		m = NewWithCapacity[int](len(keys))
		for i, k := range keys {
			Poke(k, i, m)
		}
	})
	if allocations > 12 {
		t.Fatalf("%v allocations to fill a table made for %d keys", allocations, len(keys))
	}
	if value, _ := Lookup("key999", m); value != 999 {
		t.Fatalf("key999 = %d", value)
	}
}

func TestCopiesOfIndexedTablesKeepTheirOwnIndex(t *testing.T) {
	m := New[int]()
	for i := range 20 {
		Poke(strconv.Itoa(100+i), i, m)
	}
	copied := CopyST(m)
	Poke("new", 20, copied)
	Delete("100", copied)
	if _, found := Lookup("new", m); found {
		t.Fatal("the source holds the copy's new key")
	}
	if value, _ := Lookup("119", copied); value != 19 {
		t.Fatalf("copied 119 = %d", value)
	}
	if value, _ := Lookup("100", m); value != 0 || Size(m) != 20 {
		t.Fatalf("source 100 = %d, size %d", value, Size(m))
	}
}

func TestLendingTheEmptySlotOfAnotherConstructorKeepsItEmpty(t *testing.T) {
	var absent *struct {
		Index Index
		Ints  int
		Keys  []string
		Vals  []int
	}
	if Lend(absent) != nil {
		t.Fatal("Lend(nil) is not nil")
	}
}

func TestInPropertyOrderListsArrayIndicesAscendingBeforeOtherKeysInInsertionOrder(t *testing.T) {
	m := build("b", "10", "a", "2", "c")
	ordered := InPropertyOrder(m)
	want := []string{"2", "10", "b", "a", "c"}
	if !reflect.DeepEqual(ordered.Keys, want) {
		t.Fatalf("InPropertyOrder Keys = %v, want %v", ordered.Keys, want)
	}
	for slot, k := range ordered.Keys {
		if ordered.Vals[slot] != k+"!" {
			t.Fatalf("InPropertyOrder Vals[%d] = %q", slot, ordered.Vals[slot])
		}
	}
	plain := build("b", "a", "c")
	if InPropertyOrder(plain) != plain {
		t.Fatalf("InPropertyOrder copied an object without array-index keys")
	}
}

func TestUnionOfIndexedObjectsKeepsLeftValuesAndRightOrder(t *testing.T) {
	left, right := map[string]int{}, map[string]int{}
	leftKeys, rightKeys := []string{}, []string{}
	for i := 0; i < 20; i++ {
		leftKeys = append(leftKeys, "k"+strconv.Itoa(i))
		rightKeys = append(rightKeys, "k"+strconv.Itoa(i+10))
	}
	leftKeys = append(leftKeys, "3", "1")
	rightKeys = append(rightKeys, "2", "1")
	for at, k := range leftKeys {
		left[k] = at
	}
	for at, k := range rightKeys {
		right[k] = 100 + at
	}
	leftVals, rightVals := []int{}, []int{}
	for _, k := range leftKeys {
		leftVals = append(leftVals, left[k])
	}
	for _, k := range rightKeys {
		rightVals = append(rightVals, right[k])
	}
	merged := Union(FromEntries(leftKeys, leftVals), FromEntries(rightKeys, rightVals))
	want := []string{"1", "2", "3"}
	want = append(want, rightKeys[:20]...)
	want = append(want, leftKeys[:10]...)
	if got := Keys(merged); !reflect.DeepEqual(got, want) {
		t.Fatalf("Union Keys = %v, want %v", got, want)
	}
	for _, k := range want {
		value, _ := Lookup(k, merged)
		expected, fromLeft := left[k]
		if !fromLeft {
			expected = right[k]
		}
		if value != expected {
			t.Fatalf("Union %s = %d, want %d", k, value, expected)
		}
	}
}

func TestKeepingKeptAndWithValuesRunAFilterAndAMapInTheProgramsOwnLoop(t *testing.T) {
	keys := []string{"b", "7", "a", "3"}
	for i := 0; i < 20; i++ {
		keys = append(keys, "k"+strconv.Itoa(i))
	}
	vals := make([]int, len(keys))
	for at := range vals {
		vals[at] = at
	}
	source := FromEntries(keys, vals)
	tripled := make([]int, len(source.Vals))
	for slot, value := range source.Vals {
		tripled[slot] = value * 3
	}
	mapped := WithValues(source, tripled)
	kept := Keeping[string](mapped)
	for slot, value := range mapped.Vals {
		if value%2 == 0 {
			Keep(kept, mapped, slot, strconv.Itoa(value))
		}
	}
	filtered := Kept(kept)
	want := []string{"b", "a", "k0", "k2", "k4", "k6", "k8", "k10", "k12", "k14", "k16", "k18"}
	if got := Keys(filtered); !reflect.DeepEqual(got, want) {
		t.Fatalf("Kept Keys = %v, want %v", got, want)
	}
	if value, found := Lookup("k18", filtered); !found || value != "66" {
		t.Fatalf("Lookup k18 = %q, %v", value, found)
	}
	if _, found := Lookup("k1", filtered); found {
		t.Fatalf("Lookup k1 found a dropped entry")
	}
	odd := Keeping[int](mapped)
	for slot, value := range mapped.Vals {
		if value%2 == 1 {
			Keep(odd, mapped, slot, value)
		}
	}
	if got := Keys(Kept(odd)); !reflect.DeepEqual(got[:3], []string{"3", "7", "k1"}) {
		t.Fatalf("Kept Keys of odd values = %v", got)
	}
}
