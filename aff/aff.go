// Package aff implements Effect.Aff as plain blocking Go.
//
// An `Aff a` is represented like an `Effect a`: a `func() A` that performs
// its steps when called, on the goroutine of the fiber that runs it (see
// direct.go). Sequencing is a plain call. Errors are Go panics carrying
// exception.Error, the Effect.Exception representation. The foreigns that
// exchange an `Either Error a` with PureScript code receive its constructors
// and eliminators from the generated code, so this package never needs to
// know the Either's Go type.
//
// Every fiber is a goroutine that runs holding eventloop's global lock,
// which this package turns on from its init (eventloop.SerializeTurns), and
// lets go of it only while it blocks: delay sleeps, makeAff waits for its
// callback, a join for the fiber's end. Starting a fiber lends it the lock
// until it first blocks, as forkAff and launchAff run the fiber
// synchronously in JavaScript; after that, Aff.js's scheduler decides which
// fiber goes next: one run queue in the order steps complete, and timers in
// the order they expire (see scheduler.go and timers.go). A fiber's failure
// that no join observes crashes the program only once every fiber has gone
// as far as it can, and not when a kill observed it by then, as a killed
// parallel branch's failure must not (see finish). A `ParAff a` has the
// same representation as `Aff a` (`parallel` is unsafeCoerce): its
// combinators run their operands as child fibers.
package aff

import "github.com/i-am-the-slime/iris-go/exception"

// startAll starts the operands in order, as runPar does, until the combinator
// has its outcome: an operand that decided it synchronously killed the ones
// after it before they started.
func startAll(children []*fiber, op *asyncOp) {
	for _, child := range children {
		if op.state != pending {
			return
		}
		if !child.done {
			child.start()
		}
	}
}

func killAll(f *fiber, children []*fiber, failure exception.Error) {
	for _, child := range children {
		f.killAndWait(child, failure)
	}
}
