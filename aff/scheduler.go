package aff

import (
	"github.com/i-am-the-slime/iris-go/eventloop"
)

// The scheduler is Aff.js's: a step that completes puts its fiber at the end
// of one run queue, and a drain of the queue resumes the fibers in order, one
// at a time, each until it blocks or finishes. A completion outside a drain
// (a timer, a callback from another goroutine, Effect code in `main` or in a
// turn) starts one, which ends once the queue is empty; a completion inside
// one, which is wherever a fiber runs, only queues the fiber. A fiber is a
// goroutine that waits for the lock in `resume`: the drain hands it the lock
// and waits for it back in a channel of its own.

// draining is whether a drain of the run queue is in progress. Every fiber
// runs inside one.
var draining bool

// runQueue holds the steps whose fibers wait to be resumed, in the order
// they completed.
var runQueue opQueue

type opQueue struct {
	ops  []*asyncOp
	head int
}

func (q *opQueue) push(op *asyncOp) {
	q.ops = append(q.ops, op)
}

func (q *opQueue) first() *asyncOp {
	if q.head == len(q.ops) {
		return nil
	}
	return q.ops[q.head]
}

func (q *opQueue) pop() *asyncOp {
	if q.head == len(q.ops) {
		q.ops, q.head = q.ops[:0], 0
		return nil
	}
	op := q.ops[q.head]
	q.ops[q.head] = nil
	q.head++
	q.compact()
	return op
}

// compact moves the waiting steps to the front once the taken ones fill half the slice: a queue
// that never runs empty, as under steady load where each resumed fiber queues the next step
// before the drain takes the last one, would otherwise append to an ever longer slice.
func (q *opQueue) compact() {
	if q.head < 64 || q.head*2 < len(q.ops) {
		return
	}
	n := copy(q.ops, q.ops[q.head:])
	clear(q.ops[n:])
	q.ops, q.head = q.ops[:n], 0
}

// asyncOp is one step a fiber may block on (makeAff, delay, a join). It
// changes only under the global lock: a goroutine that does not hold it
// completes the step on a later turn.
type asyncOp struct {
	state  opState
	result any
	// fiber is the fiber that waits for the step, once it does.
	fiber *fiber
	// queued is whether the step is in the run queue.
	queued bool
	// waiting is whether the fiber waits for the step not counted as busy
	// (nor as active, unless keepAlive): it did not complete before the
	// fiber blocked on it.
	waiting bool
	// keepAlive is whether the program stays alive while the fiber waits,
	// as for a timer.
	keepAlive bool
	// inline is whether the step is a parallel combinator's own, which
	// Aff.js decides with callbacks rather than an asynchronous step of a
	// fiber: decided before its fiber waits for it, the fiber goes on
	// without being queued.
	inline bool
}

type opState uint8

const (
	pending opState = iota
	completed
	canceled
)

// complete resolves the step from any goroutine; the first completion wins.
func (op *asyncOp) complete(result any) {
	if eventloop.HeldHereKnown() {
		op.completeHere(result)
		return
	}
	eventloop.Later(func() { op.completeHere(result) })
}

// completeHere resolves the step holding the global lock, as Aff.js's
// callback enqueues the fiber's resumption.
func (op *asyncOp) completeHere(result any) {
	if op.state != pending {
		return
	}
	op.state, op.result = completed, result
	if op.inline && op.fiber == nil {
		return
	}
	op.runnable()
	op.queued = true
	runQueue.push(op)
	if !draining {
		drain()
	}
}

// runnable counts a waiting fiber as busy again, before anything resumes it.
func (op *asyncOp) runnable() {
	if op.waiting {
		op.waiting = false
		if !op.keepAlive {
			eventloop.Activate()
		}
		eventloop.Busy()
	}
}

func drain() {
	self := current
	draining = true
	drainWith(make(chan struct{}, 1))
	draining = false
	current = self
}

// drainWith resumes the queued fibers in order, lending each the lock until
// it hands it back on `back`.
func drainWith(back chan struct{}) {
	for f := nextRunnable(); f != nil; f = nextRunnable() {
		f.lender, f.lentByDrain = back, true
		eventloop.HandOver()
		f.resume <- struct{}{}
		<-back
		eventloop.Received()
	}
}

// nextRunnable takes the next fiber to resume off the run queue.
func nextRunnable() *fiber {
	for op := runQueue.pop(); op != nil; op = runQueue.pop() {
		op.queued = false
		f := op.fiber
		// A step that was canceled since, or whose fiber went on without
		// it, resumes nothing.
		if op.state == completed && f != nil && f.blocked == op {
			return f
		}
	}
	return nil
}

// handTo lends the lock to a parked fiber, now, until it hands it back: kill
// runs the fiber it interrupts at once, as Aff.js's does.
func handTo(f *fiber, byDrain bool) {
	self := current
	back := backChannel(self)
	f.lender, f.lentByDrain = back, byDrain
	eventloop.HandOver()
	f.resume <- struct{}{}
	<-back
	eventloop.Received()
	current = self
}

// backChannel is where the running fiber, or a goroutine that is none, waits
// for the lock it lends.
func backChannel(self *fiber) chan struct{} {
	if self == nil {
		return make(chan struct{}, 1)
	}
	if self.back == nil {
		self.back = make(chan struct{}, 1)
	}
	return self.back
}

// await blocks the fiber until `op` completes or the fiber is killed. A
// killed fiber runs `onCancel` (a finalizer, uninterruptible) and unwinds.
//
// A step that completed before the fiber had to block still queues it, as a
// callback the registration calls in Aff.js enqueues the resumption: the
// fiber goes on only once the fibers queued before it have run, and once its
// starter has gone on.
func (f *fiber) await(op *asyncOp, onCancel func()) any {
	op.fiber = f
	if op.state == pending || op.queued {
		f.blocked = op
		f.park(op)
		f.blocked = nil
	}
	if op.state == canceled {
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

// park lets go of the lock until something resumes the fiber. A fiber whose
// step is first in the run queue goes on at once where its lender is the
// drain, which would resume it next.
func (f *fiber) park(op *asyncOp) {
	if op.state == pending {
		op.waiting = true
		if !op.keepAlive {
			eventloop.Deactivate()
		}
		eventloop.Idle()
	}
	if f.resume == nil {
		f.resume = make(chan struct{}, 1)
	}
	switch {
	case runQueue.first() == op && (f.lender == nil || f.lentByDrain):
		runQueue.pop()
		op.queued = false
		return
	case f.lender != nil:
		f.handBack()
	case runQueue.first() == nil:
		draining = false
		eventloop.Release()
	default:
		// The fiber holds the lock itself and its drain is not done: a
		// goroutine of its own finishes it, as the fiber must wait in
		// `resume` meanwhile.
		eventloop.HandOver()
		go drainOnAGoroutineOfItsOwn()
	}
	<-f.resume
	eventloop.Received()
	current = f
}

func drainOnAGoroutineOfItsOwn() {
	eventloop.Received()
	current = nil
	drainWith(make(chan struct{}, 1))
	draining = false
	eventloop.Release()
}

// handBack returns the lock to the fiber's lender. A drain's next fiber
// gets it straight away instead, on the drain's behalf: one goroutine
// switch per resumption rather than two.
func (f *fiber) handBack() {
	lender, byDrain := f.lender, f.lentByDrain
	f.lender, f.lentByDrain = nil, false
	if byDrain {
		if next := nextRunnable(); next != nil {
			next.lender, next.lentByDrain = lender, true
			eventloop.HandOver()
			next.resume <- struct{}{}
			return
		}
	}
	eventloop.HandOver()
	lender <- struct{}{}
}

// giveUp lets go of the lock for a fiber that finished or makes a blocking
// call: back to its lender, or, when it holds the lock itself, once its drain
// is done.
func (f *fiber) giveUp() {
	if f.lender != nil {
		f.handBack()
		return
	}
	drainWith(backChannel(f))
	draining = false
	eventloop.Release()
}
