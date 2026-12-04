package aff

import (
	"sync"

	"github.com/i-am-the-slime/iris-go/eventloop"
	"github.com/i-am-the-slime/iris-go/exception"
)

func init() {
	eventloop.SerializeTurns()
	eventloop.LetGoForCallsWith(letGoForCall)
}

// letGoForCall lets go of the global lock around a blocking call
// (eventloop.Unlocked) as a fiber does when it blocks: a fiber still on its
// starter's lent lock hands it back, so the starter goes on as it would at
// the fiber's first asynchronous step. Taking the lock back makes the caller's
// fiber the running one again.
func letGoForCall() (takeBack func()) {
	f := current
	if f != nil {
		eventloop.Idle()
	}
	if f != nil && f.lender != nil {
		f.letGo()
	} else {
		eventloop.Release()
	}
	return func() {
		if f != nil {
			eventloop.Busy()
		}
		eventloop.Acquire()
		current = f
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
	// lender is the goroutine that started the fiber and waits, holding the
	// lock for it, until the fiber first blocks or finishes.
	lender chan struct{}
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
// and launchAff in JavaScript. A goroutine that does not hold the global
// lock, such as a Go.IO thread's, takes it for the start and lets go of it
// afterwards.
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
	self := current
	f.started = true
	back := make(chan struct{})
	f.lender = back
	eventloop.Activate()
	eventloop.Busy()
	go f.main()
	<-back
	eventloop.Received()
	current = self
}

func (f *fiber) main() {
	eventloop.Received()
	result := f.runBody()
	f.finish(result)
	eventloop.Deactivate()
	eventloop.Idle()
	f.letGo()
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

// letGo hands the lock back to the fiber's lender, the first time, and
// releases it after that.
func (f *fiber) letGo() {
	if lender := f.lender; lender != nil {
		f.lender = nil
		eventloop.HandOver()
		lender <- struct{}{}
		return
	}
	eventloop.Release()
}

// finish records the result and runs the completion handlers in
// registration order. A failure no joiner observes crashes the program like
// an uncaught JS exception, which `setTimeout` throws once Aff's scheduler
// has drained: once every fiber has gone as far as it can, unless a join or
// a kill observed it by then. A kill counts because which runnable fiber
// goes next is up to Go's scheduler: a parallel branch can fail (its sibling
// failed and killed the AVar it puts into) before the fiber that would have
// killed it in JavaScript gets to, as yoga-om's ParOm does.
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
// kill observes the failure of a fiber that already finished.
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
	if f.blocked != nil && f.masked == 0 {
		f.blocked.cancel()
	}
	return cancel
}

// asyncOp is one step a fiber may block on (makeAff, delay, a join). Any
// goroutine may complete it; the first completion or cancellation wins.
type asyncOp struct {
	mu     sync.Mutex
	state  opState
	result any
	wake   chan struct{}
	// keepAlive is whether the program stays alive while the fiber waits,
	// as for a timer.
	keepAlive bool
}

type opState uint8

const (
	pending opState = iota
	waiting
	completed
	canceled
)

// complete resolves the step from any goroutine.
func (op *asyncOp) complete(result any) {
	op.settle(completed, result)
}

// cancel abandons the step for a fiber that is killed while it waits.
func (op *asyncOp) cancel() {
	op.settle(canceled, nil)
}

func (op *asyncOp) settle(state opState, result any) {
	op.mu.Lock()
	if op.state == completed || op.state == canceled {
		op.mu.Unlock()
		return
	}
	waiter := op.state == waiting
	op.state, op.result = state, result
	op.mu.Unlock()
	if waiter {
		if !op.keepAlive {
			eventloop.Activate()
		}
		eventloop.Busy()
		close(op.wake)
	}
}

// await blocks the fiber, without the lock, until `op` completes or the
// fiber is killed. A killed fiber runs `onCancel` (a finalizer,
// uninterruptible) and unwinds.
//
// A step that completed before the fiber had to block still ends the
// synchronous start of a fiber, as a callback the registration calls in
// JavaScript enqueues the resumption: the starter continues first.
func (f *fiber) await(op *asyncOp, onCancel func()) any {
	op.mu.Lock()
	if op.state == pending {
		op.state = waiting
		op.wake = make(chan struct{})
		op.mu.Unlock()
		f.blocked = op
		f.block(op)
		f.blocked = nil
		op.mu.Lock()
	} else if f.lender != nil {
		op.mu.Unlock()
		f.letGo()
		eventloop.Acquire()
		current = f
		op.mu.Lock()
	}
	wasCanceled := op.state == canceled
	op.mu.Unlock()
	if wasCanceled {
		if onCancel != nil {
			f.masked++
			func() {
				defer func() { f.masked-- }()
				onCancel()
			}()
		}
		panic(killSignal{})
	}
	f.checkInterrupt()
	return op.result
}

func (f *fiber) block(op *asyncOp) {
	if !op.keepAlive {
		eventloop.Deactivate()
	}
	eventloop.Idle()
	f.letGo()
	<-op.wake
	eventloop.Acquire()
	current = f
}

// killAndWait interrupts `target` and waits, uninterruptibly, until it has
// unwound.
func (f *fiber) killAndWait(target *fiber, failure exception.Error) {
	if target.done {
		target.observe()
		return
	}
	op := &asyncOp{}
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
