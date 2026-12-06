// Package heapfloor paces the garbage collector of a compiled PureScript program: it keeps the
// collector from running before the heap reaches 32 MB, and lets a program that keeps more alive
// and allocates fast grow its heap further between collections than Go's default would.
//
// Functional code allocates many short-lived values while it often keeps little alive. Go
// collects when the heap has grown to twice what the last collection found alive, but at 4 MB
// at the earliest, so such a program collects every few megabytes, thousands of times a run, and
// each collection pays the fixed cost of waking every processor however little it finds. The
// floor of 32 MB makes that about eight times rarer. A higher floor buys little more: at 128 MB,
// list-heavy benchmarks ran at most 4 % faster, and every program that allocates 128 MB peaked
// at 130 MB or more, where 32 MB keeps them near 40 MB.
//
// A program that keeps a lot alive marks all of it in every collection, so collecting whenever
// the heap has doubled costs it a mark of its whole live heap for every live heap it allocates.
// Such a program gets headroom of up to twice its live heap, but never more than 128 MB beyond
// Go's default and never more than it allocates in 25 ms, so that a server that keeps much alive
// but allocates slowly keeps Go's pacing. On a linter that keeps 40 to 120 MB alive that took
// 12 % off its time and 19 % off its CPU time for 10 % more memory than Go's default.
//
// After each collection the next is set to come when the heap reaches live + headroom, with
//
//	headroom = max(32 MB - live, live, min(2 × live, 128 MB, 25 ms of allocation))
//
// The floor holds no memory of its own: only the program's garbage fills it.
//
// Every generated program imports this package, so the pacing is in place before main runs. A
// program run with GOGC or GOMEMLIMIT set has chosen its own pacing and gets none of this, and one
// run with GOOGOO_HEAP_FLOOR=off gets none either.
package heapfloor

import (
	"os"
	"runtime"
	"runtime/metrics"
	"time"
	_ "unsafe" // for go:linkname
)

// OptOut names the environment variable that turns the pacing off when set to "off".
const OptOut = "GOOGOO_HEAP_FLOOR"

const (
	// floorBytes is the heap size before which the collector does not collect.
	floorBytes = 32 << 20
	// extraHeadroomBytes bounds how far a large heap may grow beyond Go's default.
	extraHeadroomBytes = 128 << 20
	// allocationWindow bounds the headroom beyond Go's default by the garbage that a program
	// makes in this time.
	allocationWindow = 25 * time.Millisecond
	// rateSmoothing is how long the allocation rate takes to follow a change of pace.
	rateSmoothing = 100 * time.Millisecond
)

func init() {
	if pacingChosen() {
		return
	}
	setGCPercent(int32(percentForGoal(0, floorBytes)))
	runtime.SetFinalizer(&sentinel{}, retune)
}

// pacingChosen tells whether the environment chose the collector's pacing or turned the floor
// off.
func pacingChosen() bool {
	_, gogc := os.LookupEnv("GOGC")
	_, memoryLimit := os.LookupEnv("GOMEMLIMIT")
	return gogc || memoryLimit || os.Getenv(OptOut) == "off"
}

// headroomFor is how far the heap may grow past liveBytes before the next collection, for a
// program that allocates bytesPerSecond.
func headroomFor(liveBytes uint64, bytesPerSecond float64) uint64 {
	upToTheFloor := floorBytes - min(floorBytes, liveBytes)
	asGoDoes := liveBytes
	allocatedInTheWindow := uint64(bytesPerSecond * allocationWindow.Seconds())
	forALargeHeap := min(2*liveBytes, extraHeadroomBytes, allocatedInTheWindow)
	return max(upToTheFloor, asGoDoes, forALargeHeap)
}

// percentForGoal is the GOGC whose next collection, after one that found liveBytes alive, comes
// when the heap reaches goalBytes, or where Go's default puts it if that is later.
//
// Go collects at the larger of liveBytes × (1 + GOGC/100) and 4 MB × GOGC/100, so the GOGC is
// the smaller of the two that reach goalBytes.
func percentForGoal(liveBytes, goalBytes uint64) int {
	percent := goalBytes * goDefaultPercent / goMinimumHeapBytes
	if liveBytes > 0 {
		growth := goalBytes - min(goalBytes, liveBytes)
		percent = min(percent, growth*goDefaultPercent/liveBytes)
	}
	return int(max(percent, goDefaultPercent))
}

const (
	goDefaultPercent = 100
	// goMinimumHeapBytes is Go's earliest collection at GOGC=100. It grows with GOGC.
	goMinimumHeapBytes = 4 << 20
)

// sentinel is garbage the collector finds after every collection, which runs retune. It holds
// a pointer so that Go never packs it together with other small values, which would keep it
// alive with them.
type sentinel struct{ _ *sentinel }

var (
	heap = []metrics.Sample{
		{Name: "/gc/heap/live:bytes"},
		{Name: "/gc/heap/allocs:bytes"},
	}
	lastCollection           = time.Now()
	allocatedBeforeLast      uint64
	allocationBytesPerSecond float64
)

// retune paces the next collection by what the last one found alive and how fast the program
// allocates, and waits for the next.
func retune(found *sentinel) {
	metrics.Read(heap)
	liveBytes, allocatedBytes := heap[0].Value.Uint64(), heap[1].Value.Uint64()
	followAllocationRate(allocatedBytes)
	goalBytes := liveBytes + headroomFor(liveBytes, allocationBytesPerSecond)
	setGCPercent(int32(percentForGoal(liveBytes, goalBytes)))
	runtime.SetFinalizer(found, retune)
}

// followAllocationRate moves the allocation rate towards the rate since the last collection,
// all the way once rateSmoothing has passed, so that a burst between two close collections
// does not set the program's pace.
func followAllocationRate(allocatedBytes uint64) {
	now := time.Now()
	elapsed := now.Sub(lastCollection)
	if elapsed <= 0 {
		return
	}
	sinceLast := float64(allocatedBytes-allocatedBeforeLast) / elapsed.Seconds()
	weight := min(1, elapsed.Seconds()/rateSmoothing.Seconds())
	if allocationBytesPerSecond == 0 {
		weight = 1
	}
	allocationBytesPerSecond += (sinceLast - allocationBytesPerSecond) * weight
	lastCollection, allocatedBeforeLast = now, allocatedBytes
}

// setGCPercent is what debug.SetGCPercent calls, which the runtime provides under this name.
// Importing runtime/debug instead would link reflect into every program.
//
//go:linkname setGCPercent runtime/debug.setGCPercent
func setGCPercent(percent int32) int32
