package heapfloor

import (
	"runtime"
	"testing"
)

func TestTheNextCollectionComesAtTheFloorOrAtTwiceTheLiveHeap(t *testing.T) {
	const mebibyte = 1 << 20
	cases := []struct {
		liveBytes   uint64
		nextAtBytes uint64
	}{
		{0, floorBytes},
		{1 * mebibyte, floorBytes},
		{32 * mebibyte, floorBytes},
		{48 * mebibyte, floorBytes},
		{64 * mebibyte, 128 * mebibyte},
		{200 * mebibyte, 400 * mebibyte},
	}
	for _, c := range cases {
		percent := uint64(percentFor(c.liveBytes))
		nextAt := max(c.liveBytes*(100+percent)/100, goMinimumHeapBytes*percent/100)
		if nextAt < c.nextAtBytes-mebibyte || nextAt > c.nextAtBytes+mebibyte {
			t.Errorf("%d bytes alive: GOGC=%d collects at %d bytes, want %d",
				c.liveBytes, percent, nextAt, c.nextAtBytes)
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
	const garbageBytes = 4 * floorBytes
	for range garbageBytes / 32 {
		kept = &[4]int{}
	}
	runtime.ReadMemStats(&after)
	// Go's default would collect some 120 times.
	if collections := after.NumGC - before.NumGC; collections > 8 {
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
