package aff

import (
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/i-am-the-slime/iris-go/direct"
	"github.com/i-am-the-slime/iris-go/eventloop"
	"github.com/i-am-the-slime/iris-go/exception"
)

// A fiber in a blocking call, an Effect foreign function waiting for a process say, lets the
// other fibers run: the ticker counts while the call waits.
func TestOtherFibersRunWhileAFiberWaitsInABlockingCall(t *testing.T) {
	ticks := 0
	ticksDuringCall := 0
	launch(func() struct{} {
		ticker := ForkFiber(true, func() int {
			for range 10 {
				DelayDirect(nil, 5)
				ticks++
			}
			return 0
		})
		before := ticks
		eventloop.Unlocked(func() { time.Sleep(80 * time.Millisecond) })
		ticksDuringCall = ticks - before
		join(ticker)
		return struct{}{}
	})
	eventloop.Await()
	if ticksDuringCall < 5 {
		t.Fatalf("the ticker ticked %d times during the call, want at least 5", ticksDuringCall)
	}
}

// A forked fiber that blocks before its first asynchronous step hands the lock back to its
// starter, which goes on as it does when the child first suspends.
func TestAForkedFiberInABlockingCallLetsItsStarterGoOn(t *testing.T) {
	log := &trace{}
	release := make(chan struct{})
	launch(func() struct{} {
		child := ForkFiber(true, func() int {
			log.add("child")
			eventloop.Unlocked(func() { <-release })
			log.add("child resumed")
			return 1
		})
		log.add("parent")
		close(release)
		log.add("joined " + strconv.Itoa(join(child)))
		return struct{}{}
	})
	eventloop.Await()
	expect(t, log, "child,parent,child resumed,joined 1")
}

// The fiber that made the call is the running one again afterwards, though another ran during it.
func TestAFiberIsTheRunningOneAgainAfterABlockingCall(t *testing.T) {
	var caller, afterwards *Fiber
	launch(func() struct{} {
		caller = current
		ForkFiber(true, func() int {
			DelayDirect(nil, 1)
			return 0
		})
		eventloop.Unlocked(func() { time.Sleep(20 * time.Millisecond) })
		afterwards = current
		return struct{}{}
	})
	eventloop.Await()
	if afterwards != caller {
		t.Fatal("another fiber is the running one after the blocking call")
	}
}

// A call that panics still takes the lock back: the fibers keep counting without races.
func TestABlockingCallThatPanicsTakesTheLockBack(t *testing.T) {
	count := 0
	var outcome string
	launch(func() struct{} {
		counter := ForkFiber(true, func() int {
			for range 20 {
				DelayDirect(nil, 1)
				count++
			}
			return 0
		})
		outcome = direct.CatchError(func() string {
			eventloop.Unlocked(func() {
				time.Sleep(10 * time.Millisecond)
				panic(exception.Error{Message: "boom"})
			})
			return "returned"
		}, func(failure exception.Error) string { return "caught " + failure.Message })
		count++
		join(counter)
		return struct{}{}
	})
	eventloop.Await()
	if outcome != "caught boom" || count != 21 {
		t.Fatalf("outcome %q, count %d", outcome, count)
	}
}

// A goroutine that does not hold the lock, such as a Go.IO thread, just runs the call: the turn
// that holds the lock meanwhile keeps it, and no other turn runs until it ends.
func TestABlockingCallOnAGoroutineWithoutTheLockLeavesTheHoldersLockAlone(t *testing.T) {
	var overlapped bool
	onGoroutinesTakingTurns(func() {
		holding := make(chan struct{})
		called := make(chan struct{})
		var turns sync.WaitGroup
		inTurn := false
		turns.Go(func() {
			eventloop.Turn(func() {
				inTurn = true
				close(holding)
				<-called
				time.Sleep(20 * time.Millisecond)
				inTurn = false
			})
		})
		<-holding
		eventloop.Unlocked(func() {
			turns.Go(func() {
				eventloop.Turn(func() { overlapped = inTurn })
			})
			time.Sleep(20 * time.Millisecond)
		})
		close(called)
		turns.Wait()
	})
	if overlapped {
		t.Fatal("a turn ran while another held the lock")
	}
}

func TestOnlyTheGoroutineThatHoldsTheLockHoldsItHere(t *testing.T) {
	var onAThread, inATurn, inAFiber bool
	onGoroutinesTakingTurns(func() {
		onAThread = eventloop.HeldHere()
		eventloop.Turn(func() { inATurn = eventloop.HeldHere() })
		launchFromAnyGoroutine(func() struct{} {
			inAFiber = eventloop.HeldHere()
			return struct{}{}
		})
	})
	if onAThread || !inATurn || !inAFiber {
		t.Fatalf("held on a thread %v, in a turn %v, in a fiber %v", onAThread, inATurn, inAFiber)
	}
}
