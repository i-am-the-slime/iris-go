package heapfloor

import (
	"runtime"
	"testing"
)

const mebibyte = 1 << 20

// collectsAt is where Go puts the next collection after one that found liveBytes alive, at the
// given GOGC.
func collectsAt(liveBytes uint64, percent int) uint64 {
	p := uint64(percent)
	return max(liveBytes*(100+p)/100, goMinimumHeapBytes*p/100)
}

func TestTheNextCollectionComesAtTheHeadroomPastTheLiveHeap(t *testing.T) {
	const fast = 10_000 * mebibyte // 250 MB in 25 ms
	const slow = 40 * mebibyte     // 1 MB in 25 ms
	cases := []struct {
		liveBytes      uint64
		bytesPerSecond float64
		nextAtBytes    uint64
	}{
		{0, fast, 32 * mebibyte},
		{1 * mebibyte, fast, 32 * mebibyte},
		{1 * mebibyte, slow, 32 * mebibyte},
		{10 * mebibyte, fast, 32 * mebibyte},
		{10 * mebibyte, slow, 32 * mebibyte},
		{40 * mebibyte, fast, 120 * mebibyte},
		{40 * mebibyte, slow, 80 * mebibyte},
		{100 * mebibyte, fast, 228 * mebibyte},
		{100 * mebibyte, slow, 200 * mebibyte},
		{300 * mebibyte, fast, 600 * mebibyte},
	}
	for _, c := range cases {
		goal := c.liveBytes + headroomFor(c.liveBytes, c.bytesPerSecond)
		nextAt := collectsAt(c.liveBytes, percentForGoal(c.liveBytes, goal))
		if nextAt+mebibyte < c.nextAtBytes || nextAt > c.nextAtBytes+mebibyte {
			t.Errorf("%d MB alive at %.0f MB/s: collects at %d MB, want %d MB",
				c.liveBytes/mebibyte, c.bytesPerSecond/mebibyte, nextAt/mebibyte, c.nextAtBytes/mebibyte)
		}
	}
}

func TestTheGoalIsNeverEarlierThanGosDefault(t *testing.T) {
	for _, liveBytes := range []uint64{0, mebibyte, 3 * mebibyte, 64 * mebibyte} {
		if percent := percentForGoal(liveBytes, liveBytes); percent != goDefaultPercent {
			t.Errorf("%d bytes alive with no headroom: GOGC=%d, want %d", liveBytes, percent, goDefaultPercent)
		}
	}
}

var kept *[4]int

func TestASmallLiveHeapCollectsOncePerFloorOfGarbage(t *testing.T) {
	if pacingChosen() {
		t.Skip("GOGC, GOMEMLIMIT or " + OptOut + " chose the pacing")
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	const garbageBytes = 8 * floorBytes
	for range garbageBytes / 32 {
		kept = &[4]int{}
	}
	runtime.ReadMemStats(&after)
	// Go's default would collect some 60 times.
	if collections := after.NumGC - before.NumGC; collections > 12 {
		t.Errorf("%d collections for %d MB of garbage", collections, garbageBytes>>20)
	}
}

func TestGOOGOO_HEAP_FLOORoffTurnsTheFloorOff(t *testing.T) {
	t.Setenv(OptOut, "off")
	if !pacingChosen() {
		t.Error(OptOut + "=off left the floor on")
	}
}

func TestGOGCChoosesThePacing(t *testing.T) {
	t.Setenv("GOGC", "100")
	if !pacingChosen() {
		t.Error("GOGC=100 left the floor on")
	}
}

func TestGOMEMLIMITChoosesThePacing(t *testing.T) {
	t.Setenv("GOMEMLIMIT", "1GiB")
	if !pacingChosen() {
		t.Error("GOMEMLIMIT=1GiB left the floor on")
	}
}
