package aff

import (
	"testing"

	"github.com/i-am-the-slime/iris-go/eventloop"
)

func TestAQueueThatNeverRunsEmptyStaysAsLongAsWhatWaitsInIt(t *testing.T) {
	var q opQueue
	q.push(&asyncOp{})
	for range 100_000 {
		q.push(&asyncOp{})
		q.pop()
	}
	if waiting := len(q.ops) - q.head; waiting != 1 {
		t.Fatalf("one step waits, the queue holds %d", waiting)
	}
	if cap(q.ops) > 1024 {
		t.Errorf("after 100 000 steps through a queue of one, its slice has room for %d", cap(q.ops))
	}
}

func TestForkedFibersOnReusedGoroutinesEachRunTheirOwnBody(t *testing.T) {
	sum := 0
	launch(func() struct{} {
		for index := range 10_000 {
			fiber := ForkFiber(true, func() int { return index })
			sum += fiber.result.value.(int)
		}
		return struct{}{}
	})
	eventloop.Await()
	if sum != 10_000*9_999/2 {
		t.Fatalf("the joined results sum to %d", sum)
	}
	if idle := len(idleWorkers); idle == 0 || idle > cap(idleWorkers) {
		t.Errorf("%d goroutines wait for the next fiber", idle)
	}
}
