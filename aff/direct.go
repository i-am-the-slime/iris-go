package aff

import (
	"time"

	"github.com/i-am-the-slime/iris-go/eventloop"
	"github.com/i-am-the-slime/iris-go/exception"
)

// The direct-style Aff API: an `Aff a` is represented like an `Effect a`, a
// `func() A` that performs its steps when called, on the goroutine of the
// fiber that runs it. Such an action receives no fiber: the fiber holding the
// global lock is `current`.

// Fiber is a fiber handle for direct-style code.
type Fiber = fiber

// NewFiber implements Effect.Aff._makeFiber: a fiber that has not started.
func NewFiber[A any](action func() A) *Fiber {
	return newFiber(action, nil)
}

// Supervisor is Effect.Aff's `Supervisor`: the fibers forked, at any depth,
// under a supervised fiber that are still running.
type Supervisor = *supervisor

// NewSupervisedFiber implements Effect.Aff._makeSupervisedFiber: a fiber
// that has not started, and the supervisor its descendants register with.
func NewSupervisedFiber[A any](action func() A) (*Fiber, Supervisor) {
	sup := &supervisor{}
	return newFiber(action, sup), sup
}

// KillAllDirect implements Effect.Aff._killAll: every live supervised fiber
// is killed, in the order it was forked, and `done` runs once all have
// unwound, at once when there are none. The supervisor forgets them all. The
// returned canceler stops waiting for the kills.
func KillAllDirect(failure exception.Error, sup Supervisor, done func()) func(exception.Error) {
	fibers := sup.liveFibers()
	sup.live, sup.order = nil, nil
	if len(fibers) == 0 {
		done()
		return func(exception.Error) {}
	}
	remaining := len(fibers)
	cancelers := make([]func(), 0, len(fibers))
	for _, f := range fibers {
		cancelers = append(cancelers, f.kill(failure, func() {
			remaining--
			if remaining == 0 {
				done()
			}
		}))
	}
	return func(exception.Error) {
		for _, cancel := range cancelers {
			cancel()
		}
	}
}

// ForkFiber implements Effect.Aff._fork: the child inherits the running
// fiber's supervisor and, when immediate, runs until it first blocks.
func ForkFiber[A any](immediate bool, action func() A) *Fiber {
	parent := current
	child := newFiber(action, parent.supervisor)
	if parent.supervisor != nil {
		parent.supervisor.add(child)
	}
	if immediate {
		child.start()
	}
	return child
}

// FiberFields builds the fields of Effect.Aff's `Fiber a` record, ordered by
// label, for the caller's `Either Error a` (E), `Either Error Unit` (EU) and
// `OnComplete a` (O) representations.
func FiberFields[A, E, EU, O any](
	f *Fiber,
	left func(exception.Error) E,
	right func(A) E,
	unitRight EU,
	handler func(O) func(func(E)),
) (
	isSuspended func() bool,
	join func(func(E)) func(),
	kill func(exception.Error) func(func(EU)) func(),
	onComplete func(O) func(),
	run func(),
) {
	either := func(result outcome) E {
		if result.failure != nil {
			return left(*result.failure)
		}
		return right(result.value.(A))
	}
	isSuspended = func() bool { return !f.started }
	join = func(k func(E)) func() {
		cancel := f.onComplete(func(result outcome) { k(either(result)) }, false)
		f.start()
		return cancel
	}
	kill = func(failure exception.Error) func(func(EU)) func() {
		return func(k func(EU)) func() {
			return f.kill(failure, func() { k(unitRight) })
		}
	}
	onComplete = func(completion O) func() {
		return f.onComplete(func(outcome) { handler(completion)(func(E) {}) }, false)
	}
	run = f.start
	return
}

// MakeAffDirect implements Effect.Aff.makeAff for the caller's `Either Error a`
// representation E: the registration runs at once and the fiber blocks until
// its callback, called on any goroutine, delivers a result. Killing the
// blocked fiber runs the registration's canceler before it unwinds.
func MakeAffDirect[A, E any](
	isLeft func(E) bool,
	fromLeft func(E) exception.Error,
	fromRight func(E) A,
	register func(func(E)) func(exception.Error),
) A {
	f := current
	op := &asyncOp{}
	canceler := register(func(result E) { op.complete(result) })
	either := f.await(op, func() { canceler(*f.interrupt) }).(E)
	if isLeft(either) {
		panic(fromLeft(either))
	}
	return fromRight(either)
}

// MakeAffResults is MakeAffDirect for a callback that takes the `Right` value
// and the failure F apart, as `func(a A, err ErrorFailure)`.
func MakeAffResults[A any, F exception.Failure](register func(func(A, F)) func(exception.Error)) A {
	f := current
	op := &asyncOp{}
	canceler := register(func(value A, failure F) { op.complete(results[A, F]{value, failure}) })
	settled := f.await(op, func() { canceler(*f.interrupt) }).(results[A, F])
	if e, failed := exception.FailureOf(settled.failure); failed {
		panic(e)
	}
	return settled.value
}

// results are the two values a callback of MakeAffResults was called with.
type results[A, F any] struct {
	value   A
	failure F
}

// FiberFieldsResults is FiberFields for callbacks that take the `Right` value
// and the failure F apart, as `func(a A, err ErrorFailure)`, for the caller's
// `OnComplete a` representation O.
func FiberFieldsResults[A any, F exception.Failure, O any](
	f *Fiber,
	handler func(O) func(func(A, F)),
) (
	isSuspended func() bool,
	join func(func(A, F)) func(),
	kill func(exception.Error) func(func(struct{}, F)) func(),
	onComplete func(O) func(),
	run func(),
) {
	isSuspended = func() bool { return !f.started }
	join = func(k func(A, F)) func() {
		cancel := f.onComplete(func(result outcome) {
			if result.failure != nil {
				var none A
				k(none, exception.Failed[F](*result.failure))
				return
			}
			var succeeded F
			k(result.value.(A), succeeded)
		}, false)
		f.start()
		return cancel
	}
	kill = func(failure exception.Error) func(func(struct{}, F)) func() {
		return func(k func(struct{}, F)) func() {
			var succeeded F
			return f.kill(failure, func() { k(struct{}{}, succeeded) })
		}
	}
	onComplete = func(completion O) func() {
		return f.onComplete(func(outcome) { handler(completion)(func(A, F) {}) }, false)
	}
	run = f.start
	return
}

// DelayDirect implements Effect.Aff._delay, keeping the program alive while
// it waits; the Right constructor the JavaScript implementation receives is
// not used.
func DelayDirect(_ any, milliseconds float64) {
	f := current
	op := &asyncOp{keepAlive: true}
	t := schedule(op, time.Duration(milliseconds*float64(time.Millisecond)))
	f.await(op, func() { unschedule(t) })
}

// GeneralBracketDirect implements Effect.Aff.generalBracket, with the
// conditions record passed as its fields: acquisition and every release are
// uninterruptible, and exactly one release runs for the way the use ended.
// As in JavaScript, an error the release throws is dropped: the bracket ends
// the way its use did.
func GeneralBracketDirect[A, B any](
	acquire func() A,
	completed func(B) func(A),
	failed func(exception.Error) func(A),
	killed func(exception.Error) func(A),
	use func(A) B,
) B {
	f := current
	resource := uninterruptibleDirect(f, acquire)
	if f.interrupt != nil && f.masked == 0 {
		releaseDirect(f, func() { killed(*f.interrupt)(resource) })
		panic(killSignal{})
	}
	value, failure, isKilled := protectDirect(func() B { return use(resource) })
	switch {
	case isKilled:
		releaseDirect(f, func() { killed(*f.interrupt)(resource) })
		panic(killSignal{})
	case failure != nil:
		releaseDirect(f, func() { failed(*failure)(resource) })
		panic(*failure)
	}
	releaseDirect(f, func() { completed(value)(resource) })
	return value
}

func releaseDirect(f *fiber, release func()) {
	uninterruptibleDirect(f, func() struct{} {
		protectDirect(func() struct{} { release(); return struct{}{} })
		return struct{}{}
	})
}

func uninterruptibleDirect[A any](f *fiber, action func() A) A {
	f.masked++
	defer func() { f.masked-- }()
	return action()
}

func protectDirect[A any](action func() A) (value A, failure *exception.Error, killed bool) {
	defer func() {
		if recovered := recover(); recovered != nil {
			if _, ok := recovered.(killSignal); ok {
				killed = true
				return
			}
			if thrown, ok := exception.AsError(recovered); ok {
				failure = &thrown
				return
			}
			panic(recovered)
		}
	}()
	return action(), nil, false
}

// ParApplyDirect implements Effect.Aff._parAffApply: both operands run as
// child fibers, the function's first. The first failure kills the other
// operand and is rethrown once it has unwound.
func ParApplyDirect[A, B any](functions func() func(A) B, values func() A) B {
	f := current
	left := newFiber(functions, nil)
	right := newFiber(values, nil)
	op := &asyncOp{inline: true}
	remaining := 2
	settled := func(result outcome) {
		if result.failure != nil {
			op.complete(result)
			return
		}
		remaining--
		if remaining == 0 {
			op.complete(nil)
		}
	}
	left.onComplete(settled, false)
	right.onComplete(settled, false)
	children := []*fiber{left, right}
	startAll(children, op)
	result := f.await(op, func() { killAll(f, children, *f.interrupt) })
	if failed, ok := result.(outcome); ok {
		killAll(f, children, *failed.failure)
		panic(*failed.failure)
	}
	return left.result.value.(func(A) B)(right.result.value.(A))
}

// ParAltDirect implements Effect.Aff._parAffAlt: the first operand to
// succeed wins and the other is killed; when both fail, the later failure is
// rethrown.
func ParAltDirect[A any](first func() A, second func() A) A {
	f := current
	children := []*fiber{newFiber(first, nil), newFiber(second, nil)}
	op := &asyncOp{inline: true}
	failures := 0
	for _, child := range children {
		child.onComplete(func(result outcome) {
			if result.failure == nil {
				op.complete(result)
				return
			}
			failures++
			if failures == len(children) {
				op.complete(result)
			}
		}, false)
	}
	startAll(children, op)
	result := f.await(op, func() { killAll(f, children, *f.interrupt) }).(outcome)
	killAll(f, children, exception.Error{Message: "Alt: early exit"})
	if result.failure != nil {
		panic(*result.failure)
	}
	return result.value.(A)
}

// TraverseParArrayDirect is `traverse` over an array in the ParAff
// applicative, combined in the same balanced tree of parallel applications as
// JavaScript's `traverseArrayImpl`, so actions start in the same order and
// results keep source order.
func TraverseParArrayDirect[A, B any](f func(A) B, xs []A) []B {
	pure := func(value []B) func() []B { return func() []B { return value } }
	mapped := func(g func([]B) func([]B) []B, action func() []B) func() func([]B) []B {
		return func() func([]B) []B { return g(action()) }
	}
	single := func(x A) func() []B {
		return func() []B { return []B{f(x)} }
	}
	concat := func(left []B) func([]B) []B {
		return func(right []B) []B {
			return append(append(make([]B, 0, len(left)+len(right)), left...), right...)
		}
	}
	var build func(bot, top int) func() []B
	build = func(bot, top int) func() []B {
		switch top - bot {
		case 0:
			return pure([]B{})
		case 1:
			return single(xs[bot])
		default:
			pivot := bot + (top-bot)/4*2
			if top-bot < 4 {
				pivot = bot + 1
			}
			left, right := build(bot, pivot), build(pivot, top)
			return func() []B { return ParApplyDirect(mapped(concat, left), right) }
		}
	}
	return build(0, len(xs))()
}

// SequenceParArrayDirect is `sequence` over an array in the ParAff
// applicative.
func SequenceParArrayDirect[A any](actions []func() A) []A {
	return TraverseParArrayDirect(func(action func() A) A { return action() }, actions)
}

// RunHere runs an Aff to completion as a fiber on the calling goroutine,
// which does not hold the global lock, and returns its result; its failure
// is rethrown on the caller. It is launchAff from a Go callback that waits
// for the outcome anyway, such as an HTTP handler, minus the fiber's
// goroutine.
func RunHere[A any](action func() A) A {
	f := newFiber(action, nil)
	f.started = true
	f.joiners = []*completion{{handler: func(outcome) {}}}
	eventloop.Activate()
	eventloop.Busy()
	eventloop.Acquire()
	draining = true
	result := f.runBody()
	f.finish(result)
	eventloop.Idle()
	f.giveUp()
	eventloop.Deactivate()
	if result.failure != nil {
		panic(*result.failure)
	}
	value, _ := result.value.(A)
	return value
}
