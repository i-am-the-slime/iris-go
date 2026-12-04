// Package eventloop is the little that remains of JavaScript's event loop in
// Go: one global lock, and a count of what keeps the program alive.
//
// The lock. A program that links aff, avar or promise calls SerializeTurns
// from their init, and from then on PureScript code that may share state with
// Aff fibers runs holding one global lock: the program's `main` holds it from
// the start, an Aff fiber holds it while it runs and lets go of it only while
// it blocks (a delay, a makeAff callback, a join, an AVar), and Go code on a
// goroutine of its own takes it with Turn, as Go.IO's liftEffect does. So two
// fibers never run PureScript code at the same time, and a Ref they share
// needs no lock of its own. Which of several runnable fibers runs first is up
// to Go's scheduler, not JavaScript's queue.
//
// Go.IO threads are real threads: their own PureScript code does not take the
// lock, only their liftEffect does. A Ref an IO thread touches outside
// liftEffect while Aff fibers use it is a data race the program asked for.
//
// A program that links none of them has no fibers to protect: Turn runs its
// callback right away on the caller's goroutine, so Go.IO threads run
// PureScript code in parallel, and a Ref they share needs an MVar or an
// atomic IORef instead.
//
// The count. Like node, a Go program that uses Aff ends once nothing can
// happen any more: Await, at the end of `main`, waits until no goroutine runs
// or waits to run PureScript code (an active fiber, a Turn, a Later
// callback) and no external event (a timer, a Go-native asynchronous
// operation, see Hold) is pending. A fiber blocked on something that nothing
// pending will complete does not count, as an AVar nobody fills does not
// keep node alive.
package eventloop

import (
	"sync"
	"sync/atomic"

	"github.com/i-am-the-slime/iris-go/exception"
)

// gil is the global lock. Its holder is not tied to a goroutine: a fiber
// that starts another lends it the lock until the child first blocks.
var gil sync.Mutex

var serialized bool

// SerializeTurns makes PureScript code take the global lock; the calling
// goroutine, the program's `main` at init, holds it from now on.
func SerializeTurns() {
	if serialized {
		return
	}
	serialized = true
	gil.Lock()
}

// Acquire takes the global lock, blocking until its holder lets go.
func Acquire() {
	if serialized {
		gil.Lock()
	}
}

// Release lets go of the global lock.
func Release() {
	if serialized {
		gil.Unlock()
	}
}

// active counts the goroutines that run or wait to run PureScript code, and
// the pending external events. The program's `main` starts as one.
var active atomic.Int64

var idle = struct {
	sync.Mutex
	cond sync.Cond
}{}

func init() {
	active.Store(1)
	idle.cond.L = &idle.Mutex
}

// Activate counts one more goroutine that runs or will run PureScript code,
// or one more pending event.
func Activate() {
	active.Add(1)
}

// Deactivate retires what Activate counted, waking Await once nothing is
// left.
func Deactivate() {
	if active.Add(-1) == 0 {
		idle.Lock()
		idle.cond.Broadcast()
		idle.Unlock()
	}
}

// Hold registers an outstanding external event (a timer, a Go-native
// asynchronous operation): like node's event loop, the program does not exit
// while one is pending. The returned function retires it and must be called
// exactly once, after the callback that completes the operation ran.
func Hold() func() {
	Activate()
	return Deactivate
}

// Turn runs a callback holding the global lock, for a goroutine that does
// not hold it, and returns once it is done, also when the callback panics
// into the caller.
func Turn(callback func()) {
	if !serialized {
		callback()
		return
	}
	Activate()
	gil.Lock()
	defer Deactivate()
	defer gil.Unlock()
	callback()
}

// Await is the end of a Go program's `main`: like node's event loop, it keeps
// the process alive until nothing can happen any more. The caller holds the
// global lock again when it returns.
func Await() {
	Release()
	Deactivate()
	idle.Lock()
	for active.Load() != 0 {
		idle.cond.Wait()
	}
	idle.Unlock()
	Activate()
	Acquire()
}

// later is the queue of Later's callbacks, which one goroutine at a time
// runs in order.
var later struct {
	sync.Mutex
	queue   []func()
	running bool
}

// Later runs a callback on a later turn, as JavaScript's
// `setTimeout(callback, 0)`: once the current holder of the global lock lets
// go of it. Callbacks run in the order they were scheduled; until they ran,
// the program keeps running.
func Later(callback func()) {
	Activate()
	later.Lock()
	later.queue = append(later.queue, callback)
	start := !later.running
	later.running = true
	later.Unlock()
	if start {
		go runLater()
	}
}

func runLater() {
	for {
		later.Lock()
		if len(later.queue) == 0 {
			later.running = false
			later.Unlock()
			return
		}
		callback := later.queue[0]
		later.queue[0] = nil
		later.queue = later.queue[1:]
		later.Unlock()
		Acquire()
		callback()
		Release()
		Deactivate()
	}
}

// ThrowLater rethrows an exception on a later turn, as JavaScript's
// `setTimeout(function () { throw error; }, 0)`: uncaught, it ends the
// program as a Go panic, which prints `panic: <message>` and exits with
// status 2.
func ThrowLater(failure exception.Error) {
	Later(func() { panic(failure) })
}

// NewWake and Schedule are the old baton's way to hand the lock on around a
// blocking call: `Release(); block(); wake := NewWake(); Schedule(wake);
// <-wake`. Schedule takes the global lock for the goroutine waiting on
// `wake`.
//
// Deprecated: use Release and Acquire.
func NewWake() chan struct{} {
	return make(chan struct{}, 1)
}

// Deprecated: use Acquire.
func Schedule(wake chan struct{}) {
	Acquire()
	wake <- struct{}{}
}
