package prim

import (
	"slices"
	"testing"
)

func TestEachCodeUnitYieldsWhatStringToCharArrayHolds(t *testing.T) {
	for _, text := range []string{"", "plain", "12345", "café au lait", "a\U0001D49Cb", "\xff\xfe", "abé\U0001F600z"} {
		var positions []int
		var units []rune
		for position, unit := range EachCodeUnit(text) {
			positions = append(positions, position)
			units = append(units, unit)
		}
		want := StringToCharArray(text)
		if !slices.Equal(units, want) {
			t.Fatalf("%q: %v, want %v", text, units, want)
		}
		for at, position := range positions {
			if position != at {
				t.Fatalf("%q: position %d at %d", text, position, at)
			}
		}
	}
	stopped := 0
	for range EachCodeUnit("xéyz") {
		stopped++
		if stopped == 2 {
			break
		}
	}
	if stopped != 2 {
		t.Fatal("the loop did not stop")
	}
}
