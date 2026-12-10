package aff

import (
	"github.com/i-am-the-slime/iris-go/eventloop"
	"github.com/i-am-the-slime/iris-go/exception"
)

func init() {
	eventloop.SerializeTurns()
	eventloop.LetGoForCallsWith(letGoForCall)
}

// letGoForCall lets go of the global lock around a blocking call
// (eventloop.Unlocked) as a fiber does when it blocks: a fiber on a lent lock
// hands it back, so its starter or its drain goes on as at the fiber's next
// asynchronous step, and a fiber that holds the lock itself finishes the drain
// it runs in first. Taking the lock back makes the caller's fiber the running
// one again, in a drain of its own.
func letGoForCall() (takeBack func()) {
	f := current
	if !draining {
		f = nil
	}
	if f != nil {
		eventloop.Idle()
		f.giveUp()
	} else {
		eventloop.Release()
	}
	return func() {
		if f != nil {
			eventloop.Busy()
		}
		eventloop.Acquire()
		current = f
		if f != nil {
			draining = true
		}
	}
}

// killSignal unwinds an interrupted fiber. It is not an exception: catchError
// never sees it, bracket releases do.
type killSignal struct{}

// outcome is a finished fiber's result, type-erased (the typed Fiber record
// closures know its type).
type outcome struct {
	value   any
	failure *exception.Error
}

type completion struct {
	handler func(outcome)
	rethrow bool
	removed bool
}

// fiber is a running or finished Aff fiber. Every field belongs to whoever
// holds the global lock.
type fiber struct {
	interrupt *exception.Error
	masked    int
	started   bool
	done      bool
	result    outcome
	joiners   []*completion
	// blocked is the step the fiber waits for while it does not hold the
	// lock.
	blocked *asyncOp
	body    func() any
	// lender is the goroutine that handed the fiber the lock and waits for
	// it back: its starter, until the fiber first blocks or finishes, or the
	// drain or the kill that resumed it, until it blocks again. A fiber
	// without one holds the lock itself (RunHere, or after a blocking call)
	// and lets go of it once its drain is done.
	lender chan struct{}
	// lentByDrain is whether the lender is a drain of the run queue, which
	// resumes the queue's first fiber as soon as it has the lock back.
	lentByDrain bool
	// resume is where a parked fiber waits for the lock.
	resume chan struct{}
	// back is where the fiber waits for the lock it lent.
	back chan struct{}
	// supervisor collects the fibers this fiber forks, for `supervise`.
	supervisor *supervisor
	// unreported is whether the fiber failed with nobody to observe the
	// failure, which crashes the program unless a join or a kill observes
	// it before every fiber has gone as far as it can.
	unreported bool
}

func newFiber[A any](action func() A, sup *supervisor) *fiber {
	return &fiber{body: func() any { return action() }, supervisor: sup}
}

// current is the fiber that holds the global lock: the Aff code it runs
// receives no fiber. Every step that lets go of the lock sets it again once
// it has it back.
var current *fiber

// checkInterrupt unwinds a fiber killed while it was running or runnable.
func (f *fiber) checkInterrupt() {
	if f.interrupt != nil && f.masked == 0 {
		panic(killSignal{})
	}
}

// start runs a fiber's first steps now, on a goroutine of its own, and
// returns when it first blocks or finishes: the synchronous call of forkAff
// and launchAff in JavaScript. Outside a drain, the start is the first step
// of a new one, as Aff.js's `run` enqueues the fiber when its scheduler is
// not draining: everything the fiber's steps resume runs before start
// returns. A goroutine that does not hold the global lock, such as a Go.IO
// thread's, takes it for the start and lets go of it afterwards.
func (f *fiber) start() {
	if f.started {
		return
	}
	if !eventloop.HeldHere() {
		f.startWithoutTheLock()
		return
	}
	f.startHoldingTheLock()
}

func (f *fiber) startWithoutTheLock() {
	eventloop.Activate()
	eventloop.Acquire()
	f.startHoldingTheLock()
	eventloop.Release()
	eventloop.Deactivate()
}

func (f *fiber) startHoldingTheLock() {
	f.started = true
	eventloop.Activate()
	eventloop.Busy()
	if draining {
		self := current
		back := backChannel(self)
		f.lender, f.lentByDrain = back, false
		runOnWorker(f)
		<-back
		eventloop.Received()
		current = self
		return
	}
	back := make(chan struct{}, 1)
	draining = true
	f.lender, f.lentByDrain = back, true
	runOnWorker(f)
	<-back
	eventloop.Received()
	current = nil
	drainWith(back)
	draining = false
}

func (f *fiber) main() {
	eventloop.Received()
	result := f.runBody()
	f.finish(result)
	eventloop.Deactivate()
	eventloop.Idle()
	f.giveUp()
}

func (f *fiber) runBody() (result outcome) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if _, killed := recovered.(killSignal); killed {
				result = outcome{failure: f.interrupt}
				return
			}
			if failure, ok := exception.AsError(recovered); ok {
				result = outcome{failure: &failure}
				return
			}
			panic(recovered)
		}
	}()
	current = f
	if f.interrupt != nil {
		return outcome{failure: f.interrupt}
	}
	return outcome{value: f.body()}
}

// finish records the result and runs the completion handlers in
// registration order. A failure no joiner observes crashes the program like
// an uncaught JS exception, which `setTimeout` throws once Aff's scheduler
// has drained: once every fiber has gone as far as it can, unless a join or
// a kill observed it by then. A kill counts because a parallel branch can
// fail (its sibling failed and killed the AVar it puts into) before the fiber
// that kills it gets to, as yoga-om's ParOm does.
func (f *fiber) finish(result outcome) {
	f.done = true
	f.result = result
	joiners := f.joiners
	f.joiners = nil
	rethrow := true
	for _, joiner := range joiners {
		rethrow = rethrow && (joiner.removed || joiner.rethrow)
	}
	f.unreported = result.failure != nil && rethrow && f.interrupt == nil
	if f.unreported {
		eventloop.WhenIdle(f.report)
	} else if f.supervisor != nil {
		f.supervisor.remove(f)
	}
	for _, joiner := range joiners {
		if !joiner.removed {
			joiner.handler(result)
		}
	}
}

// report crashes the program with the fiber's failure, unless something
// observed it since the fiber finished.
func (f *fiber) report() {
	if f.unreported {
		f.observe()
		panic(*f.result.failure)
	}
}

// observe marks a finished fiber's failure as seen, so it does not crash
// the program; the fiber's supervisor forgets it only now, so that the kills
// of `supervise` still find it.
func (f *fiber) observe() {
	if f.unreported {
		f.unreported = false
		if f.supervisor != nil {
			f.supervisor.remove(f)
		}
	}
}

// onComplete registers a completion handler, or runs it at once on a
// finished fiber. It returns the handler's removal.
func (f *fiber) onComplete(handler func(outcome), rethrow bool) func() {
	if f.done {
		if !rethrow {
			f.observe()
		}
		handler(f.result)
		return func() {}
	}
	entry := &completion{handler: handler, rethrow: rethrow}
	f.joiners = append(f.joiners, entry)
	return func() { entry.removed = true }
}

// kill interrupts the fiber; `done` runs once it has finished unwinding. A
// kill observes the failure of a fiber that already finished. As in Aff.js, a
// fiber that waits for a step unwinds right away, before kill returns, even
// when the step completed and the fiber waits in the run queue.
func (f *fiber) kill(failure exception.Error, done func()) func() {
	if f.done {
		f.observe()
		done()
		return func() {}
	}
	cancel := f.onComplete(func(outcome) { done() }, false)
	if f.interrupt == nil {
		f.interrupt = &failure
	}
	if !f.started {
		f.started = true
		f.finish(outcome{failure: f.interrupt})
		return cancel
	}
	if op := f.blocked; op != nil && f.masked == 0 && op.state != canceled {
		op.runnable()
		op.state = canceled
		handTo(f, false)
	}
	return cancel
}

// killAndWait interrupts `target` and waits, uninterruptibly, until it has
// unwound.
func (f *fiber) killAndWait(target *fiber, failure exception.Error) {
	if target.done {
		target.observe()
		return
	}
	op := &asyncOp{inline: true}
	target.kill(failure, func() { op.complete(nil) })
	f.masked++
	defer func() { f.masked-- }()
	f.await(op, nil)
}

// supervisor tracks the live fibers forked under `supervise`.
type supervisor struct {
	live  map[*fiber]struct{}
	order []*fiber
}

func (s *supervisor) add(f *fiber) {
	if s.live == nil {
		s.live = map[*fiber]struct{}{}
	}
	s.live[f] = struct{}{}
	s.order = append(s.order, f)
}

func (s *supervisor) remove(f *fiber) {
	delete(s.live, f)
}

func (s *supervisor) liveFibers() []*fiber {
	var fibers []*fiber
	for _, f := range s.order {
		if _, ok := s.live[f]; ok {
			fibers = append(fibers, f)
		}
	}
	return fibers
}
