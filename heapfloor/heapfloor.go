// Package heapfloor keeps the garbage collector of a compiled PureScript program from collecting
// before its heap reaches 128 MB.
//
// Functional code allocates many short-lived values while it often keeps little alive. Go
// collects when the heap has grown to twice what the last collection found alive, but at 4 MB
// at the earliest, so such a program collects every few megabytes, thousands of times a run, and
// each collection pays the fixed cost of waking every processor however little it finds.
//
// After each collection the floor sets GOGC so that the next one comes when the heap reaches
// 128 MB or twice the live heap, whichever is more. A program that keeps little alive collects
// about thirty-two times less often, and one that keeps 64 MB or more alive collects exactly as Go's
// default does. The floor holds no memory of its own: only the program's garbage fills it.
//
// Every generated program imports this package, so the floor is in place before main runs. A
// program run with GOGC or GOMEMLIMIT set has chosen its own pacing and gets no floor, and one
// run with GOOGOO_HEAP_FLOOR=off gets none either.
package heapfloor

import (
	"os"
	"runtime"
	"runtime/metrics"
	_ "unsafe" // for go:linkname
)

// floorBytes is the heap size before which the collector does not collect.
const floorBytes = 128 << 20

// OptOut names the environment variable that turns the floor off when set to "off".
const OptOut = "GOOGOO_HEAP_FLOOR"

func init() {
	if pacingChosen() {
		return
	}
	setGCPercent(int32(percentFor(0)))
	runtime.SetFinalizer(&sentinel{}, retune)
}

// pacingChosen tells whether the environment chose the collector's pacing or turned the floor
// off.
func pacingChosen() bool {
	_, gogc := os.LookupEnv("GOGC")
	_, memoryLimit := os.LookupEnv("GOMEMLIMIT")
	return gogc || memoryLimit || os.Getenv(OptOut) == "off"
}

// percentFor is the GOGC that makes the collection after one finding liveBytes alive come at
// the floor or at twice liveBytes, whichever is more.
func percentFor(liveBytes uint64) int {
	if liveBytes == 0 {
		return widestPercent
	}
	reachingTheFloor := int(floorBytes*100/liveBytes) - 100
	return min(max(reachingTheFloor, goDefaultPercent), widestPercent)
}

const (
	goDefaultPercent = 100
	// goMinimumHeapBytes is Go's earliest collection at GOGC=100. It grows with GOGC, so a
	// GOGC past widestPercent would put the earliest collection past the floor.
	goMinimumHeapBytes = 4 << 20
	widestPercent      = floorBytes / goMinimumHeapBytes * goDefaultPercent
)

// sentinel is garbage the collector finds after every collection, which runs retune. It holds
// a pointer so that Go never packs it together with other small values, which would keep it
// alive with them.
type sentinel struct{ _ *sentinel }

var liveHeap = []metrics.Sample{{Name: "/gc/heap/live:bytes"}}

// retune paces the next collection by what the last one found alive and waits for the next.
func retune(found *sentinel) {
	metrics.Read(liveHeap)
	setGCPercent(int32(percentFor(liveHeap[0].Value.Uint64())))
	runtime.SetFinalizer(found, retune)
}

// setGCPercent is what debug.SetGCPercent calls, which the runtime provides under this name.
// Importing runtime/debug instead would link reflect into every program.
//
//go:linkname setGCPercent runtime/debug.setGCPercent
func setGCPercent(percent int32) int32
