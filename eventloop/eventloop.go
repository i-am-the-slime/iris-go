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
// needs no lock of its own. Which of several runnable fibers runs first is
// decided by aff's run queue, as by Aff.js's scheduler; which of several
// goroutines that wait for the lock gets it first is up to Go.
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

// holder is the goroutine that holds the global lock, or 0 while the lock is
// free or on its way from one goroutine to another (see HandOver).
var holder atomic.Uintptr

// SerializeTurns makes PureScript code take the global lock; the calling
// goroutine, the program's `main` at init, holds it from now on.
func SerializeTurns() {
	if serialized {
		return
	}
	serialized = true
	gil.Lock()
	holder.Store(goroutine())
}

// Acquire takes the global lock, blocking until its holder lets go.
func Acquire() {
	if serialized {
		gil.Lock()
		holder.Store(goroutine())
	}
}

// Release lets go of the global lock.
func Release() {
	if serialized {
		holder.Store(0)
		gil.Unlock()
	}
}

// HandOver and Received pass the global lock from one goroutine to another
// without Release and Acquire, as a fiber's starter lends it to the fiber
// and the fiber hands it back: the giving goroutine calls HandOver before it
// lets the other one continue, which calls Received once it does.
func HandOver() {
	holder.Store(0)
}

func Received() {
	if serialized {
		holder.Store(goroutine())
	}
}

// HeldHere is whether the calling goroutine holds the global lock, as code
// that may run either on a fiber or on a goroutine of its own (a Go.IO
// thread) needs to know before it touches what the lock protects. Without
// Aff nothing needs the lock, and it is true. Where the holder is not tracked
// (see tracksHolder) it is true as well: there, such code must run holding
// the lock.
func HeldHere() bool {
	return !serialized || !tracksHolder || holder.Load() == goroutine()
}

// HeldHereKnown is whether the calling goroutine is known to hold the global
// lock: false where the holder is not tracked, so that code that may run on
// any goroutine, such as the completion of a makeAff callback, takes the safe
// way there.
func HeldHereKnown() bool {
	return serialized && tracksHolder && holder.Load() == goroutine()
}

// Unlocked runs a call that blocks for as long as it takes (it waits for a
// process, the network, standard input, a timer or a channel) without the
// global lock, so Aff fibers run while it waits, and takes the lock back
// before it returns, also when the call panics. An `Effect` foreign function
// wraps its blocking Go call in it. On a goroutine that does not hold the
// lock, such as a Go.IO thread, or in a program without Aff, it just runs the
// call.
func Unlocked(call func()) {
	if !tracksHolder || !serialized || holder.Load() != goroutine() {
		call()
		return
	}
	takeBack := letGoForCall()
	defer takeBack()
	call()
}

// letGoForCall lets go of the global lock for Unlocked and returns what takes
// it back.
var letGoForCall = func() (takeBack func()) {
	Release()
	return Acquire
}

// LetGoForCallsWith replaces how Unlocked lets go of the global lock and
// takes it back: aff hands a fiber's lent lock back to its starter, and
// makes the fiber the running one again afterwards.
func LetGoForCallsWith(letGo func() (takeBack func())) {
	letGoForCall = letGo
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
	busy.Store(1)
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

// busy counts the goroutines that run or wait to run the PureScript code of
// the program's `main` or of an Aff fiber: not a fiber that waits for a
// step to complete (a delay, a callback, a join, an AVar) or for a blocking
// call (see Unlocked), nor a pending event. It is what JavaScript drains
// before a `setTimeout` callback runs. The program's `main` starts as one.
var busy atomic.Int64

// whenIdle holds the callbacks waiting for busy to reach zero.
var whenIdle struct {
	sync.Mutex
	queue []func()
}

// Busy counts one more goroutine that runs or waits to run the code of
// `main` or of a fiber. A goroutine that wakes a fiber counts it before it
// lets it go on, so the count never reaches zero while one fiber's step
// makes another runnable.
func Busy() {
	busy.Add(1)
}

// Idle retires what Busy counted; once nothing is left, the callbacks
// WhenIdle holds are scheduled with Later.
func Idle() {
	if busy.Add(-1) == 0 {
		scheduleWhenIdle()
	}
}

// WhenIdle runs a callback holding the global lock once no goroutine runs or
// waits to run the code of `main` or of a fiber, so after every fiber that
// is runnable now, and every fiber those wake in turn, has gone as far as it
// can: as `setTimeout(callback, 0)` runs only once Aff's scheduler has
// drained. Until it ran, the program keeps running.
func WhenIdle(callback func()) {
	Activate()
	whenIdle.Lock()
	whenIdle.queue = append(whenIdle.queue, callback)
	whenIdle.Unlock()
	if busy.Load() == 0 {
		scheduleWhenIdle()
	}
}

func scheduleWhenIdle() {
	whenIdle.Lock()
	callbacks := whenIdle.queue
	whenIdle.queue = nil
	whenIdle.Unlock()
	for _, callback := range callbacks {
		Later(callback)
		Deactivate()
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
	holder.Store(goroutine())
	defer Deactivate()
	defer Release()
	callback()
}

// Await is the end of a Go program's `main`: like node's event loop, it keeps
// the process alive until nothing can happen any more. The caller holds the
// global lock again when it returns.
func Await() {
	Release()
	Idle()
	Deactivate()
	idle.Lock()
	for active.Load() != 0 {
		idle.cond.Wait()
	}
	idle.Unlock()
	Activate()
	Busy()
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
