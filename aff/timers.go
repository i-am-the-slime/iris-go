package aff

import (
	"container/heap"
	"sync"
	"time"

	"github.com/i-am-the-slime/iris-go/eventloop"
)

// Delays wait in one queue ordered by deadline, and by when they were
// scheduled for equal deadlines, as JavaScript's timers fire: one goroutine
// waits for the earliest, and, holding the global lock, completes every delay
// that is due in that order, each with a drain of its own, as each
// `setTimeout` callback runs Aff's scheduler.
type timer struct {
	due   time.Time
	seq   uint64
	op    *asyncOp
	index int
}

var timers = struct {
	sync.Mutex
	queue   timerQueue
	seq     uint64
	running bool
	// earlier wakes the goroutine when a delay is scheduled before the one
	// it waits for.
	earlier chan struct{}
}{earlier: make(chan struct{}, 1)}

// schedule completes `op` after `duration`.
func schedule(op *asyncOp, duration time.Duration) *timer {
	due := time.Now().Add(duration)
	timers.Lock()
	defer timers.Unlock()
	timers.seq++
	t := &timer{due: due, seq: timers.seq, op: op}
	heap.Push(&timers.queue, t)
	switch {
	case !timers.running:
		timers.running = true
		go fireTimers()
	case t.index == 0:
		select {
		case timers.earlier <- struct{}{}:
		default:
		}
	}
	return t
}

// unschedule cancels a delay that has not fired.
func unschedule(t *timer) {
	timers.Lock()
	defer timers.Unlock()
	if t.index >= 0 {
		heap.Remove(&timers.queue, t.index)
	}
}

func fireTimers() {
	wait := time.NewTimer(time.Hour)
	wait.Stop()
	for {
		timers.Lock()
		if len(timers.queue) == 0 {
			timers.running = false
			timers.Unlock()
			return
		}
		until := time.Until(timers.queue[0].due)
		timers.Unlock()
		if until > 0 {
			wait.Reset(until)
			select {
			case <-wait.C:
			case <-timers.earlier:
				wait.Stop()
			}
			continue
		}
		eventloop.Acquire()
		current = nil
		for t := nextDue(); t != nil; t = nextDue() {
			t.op.completeHere(nil)
		}
		eventloop.Release()
	}
}

func nextDue() *timer {
	timers.Lock()
	defer timers.Unlock()
	if len(timers.queue) == 0 || timers.queue[0].due.After(time.Now()) {
		return nil
	}
	return heap.Pop(&timers.queue).(*timer)
}

type timerQueue []*timer

func (q timerQueue) Len() int { return len(q) }

func (q timerQueue) Less(i, j int) bool {
	if q[i].due.Equal(q[j].due) {
		return q[i].seq < q[j].seq
	}
	return q[i].due.Before(q[j].due)
}

func (q timerQueue) Swap(i, j int) {
	q[i], q[j] = q[j], q[i]
	q[i].index, q[j].index = i, j
}

func (q *timerQueue) Push(x any) {
	t := x.(*timer)
	t.index = len(*q)
	*q = append(*q, t)
}

func (q *timerQueue) Pop() any {
	old := *q
	t := old[len(old)-1]
	old[len(old)-1] = nil
	t.index = -1
	*q = old[:len(old)-1]
	return t
}
