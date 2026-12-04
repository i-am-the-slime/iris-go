package aff

import (
	"runtime"
	"sync"
	"testing"

	"github.com/i-am-the-slime/iris-go/eventloop"
	"github.com/i-am-the-slime/iris-go/exception"
)

// Request goroutines run fibers, as go-http's server does, either launched from a turn or
// RunHere on the request's goroutine, alongside plain turns: some fibers finish at once, the
// others suspend on a step another goroutine completes and resume later, between other
// goroutines' code. PureScript code never overlaps: the race detector sees the plain counter and
// the occupancy flag only ever handed on through the global lock.
func TestFibersOfManyGoroutinesNeverOverlap(t *testing.T) {
	const goroutines, requestsEach = 32, 300
	count := 0
	occupied := false
	step := func() {
		if occupied {
			panic("two goroutines run PureScript code at once")
		}
		occupied = true
		count++
		runtime.Gosched()
		occupied = false
	}
	handler := func(suspends bool) func() struct{} {
		return func() struct{} {
			step()
			if suspends {
				resolvedOnAnotherGoroutine(0)
				step()
			}
			return struct{}{}
		}
	}
	request := func(g, n int) {
		suspends := (g+n)%3 == 0
		switch (g + n) % 2 {
		case 0:
			eventloop.Turn(func() {
				step()
				launch(handler(suspends))
				step()
			})
		default:
			RunHere(handler(suspends))
			eventloop.Turn(step)
			eventloop.Turn(step)
		}
	}
	onGoroutinesTakingTurns(func() {
		var requests sync.WaitGroup
		for g := range goroutines {
			requests.Go(func() {
				for n := range requestsEach {
					request(g, n)
				}
			})
		}
		requests.Wait()
	})
	want := 0
	for g := range goroutines {
		for n := range requestsEach {
			want += 3
			if (g+n)%3 == 0 {
				want++
			}
		}
	}
	if count != want {
		t.Fatalf("count = %d, want %d", count, want)
	}
}

func TestRunHereReturnsTheResultOfAFiberThatSuspended(t *testing.T) {
	var result int
	onGoroutinesTakingTurns(func() {
		result = RunHere(func() int { return resolvedOnAnotherGoroutine(20) + sleepThen(22, 1) })
	})
	if result != 42 {
		t.Fatalf("result = %d", result)
	}
}

func TestRunHereRethrowsTheFibersFailureOnTheCaller(t *testing.T) {
	var recovered any
	onGoroutinesTakingTurns(func() {
		defer func() { recovered = recover() }()
		RunHere(func() int {
			resolvedOnAnotherGoroutine(0)
			panic(exception.Error{Message: "boom"})
		})
	})
	if failure, ok := recovered.(exception.Error); !ok || failure.Message != "boom" {
		t.Fatalf("recovered %v", recovered)
	}
}

func TestRunHereLendsTheLockToTheFibersItForks(t *testing.T) {
	log := &trace{}
	onGoroutinesTakingTurns(func() {
		RunHere(func() struct{} {
			child := ForkFiber(true, func() int {
				log.add("child")
				resolvedAtOnce(0)
				log.add("child resumed")
				return 1
			})
			log.add("parent")
			join(child)
			log.add("joined")
			return struct{}{}
		})
	})
	expect(t, log, "child,parent,child resumed,joined")
}

func BenchmarkTurn(b *testing.B) {
	onGoroutinesTakingTurns(func() {
		for b.Loop() {
			eventloop.Turn(func() {})
		}
	})
}

func BenchmarkTurnsFromParallelGoroutines(b *testing.B) {
	count := 0
	onGoroutinesTakingTurns(func() {
		b.RunParallel(func(goroutine *testing.PB) {
			for goroutine.Next() {
				eventloop.Turn(func() { count++ })
			}
		})
	})
}

// The shape of a go-http request: a fiber that finishes at once, launched from a turn.
func BenchmarkTurnsLaunchingFibersFromParallelGoroutines(b *testing.B) {
	count := 0
	onGoroutinesTakingTurns(func() {
		b.RunParallel(func(goroutine *testing.PB) {
			for goroutine.Next() {
				eventloop.Turn(func() {
					launch(func() struct{} {
						count++
						return struct{}{}
					})
				})
			}
		})
	})
}

// The same request, its fiber run on the request's goroutine.
func BenchmarkRunHereFromParallelGoroutines(b *testing.B) {
	count := 0
	onGoroutinesTakingTurns(func() {
		b.RunParallel(func(goroutine *testing.PB) {
			for goroutine.Next() {
				RunHere(func() struct{} {
					count++
					return struct{}{}
				})
			}
		})
	})
}

// onGoroutinesTakingTurns runs `body` on a goroutine of its own while a fiber waits for it, so
// the goroutines it starts take turns of the event loop as a server's handlers do.
func onGoroutinesTakingTurns(body func()) {
	launch(func() struct{} {
		makeAff(func(k func(outcome)) {
			done := eventloop.Hold()
			go func() {
				defer done()
				defer k(outcome{value: 0})
				body()
			}()
		})
		return struct{}{}
	})
	eventloop.Await()
}

// Go.IO threads launch fibers without the global lock, as an HTTP handler's liftEffect
// (launchAff_ …) does: each launch takes the lock for the fiber's first steps, so fibers never
// overlap with each other or with turns, and the program waits for the ones that suspended.
func TestFibersLaunchedFromGoroutinesWithoutTheLockNeverOverlap(t *testing.T) {
	const goroutines, launchesEach = 16, 200
	count := 0
	occupied := false
	step := func() {
		if occupied {
			panic("two goroutines run PureScript code at once")
		}
		occupied = true
		count++
		runtime.Gosched()
		occupied = false
	}
	onGoroutinesTakingTurns(func() {
		var threads sync.WaitGroup
		for g := range goroutines {
			threads.Go(func() {
				for n := range launchesEach {
					launchFromAnyGoroutine(func() struct{} {
						step()
						if (g+n)%3 == 0 {
							sleepThen(0, 1)
							step()
						}
						return struct{}{}
					})
					eventloop.Turn(step)
				}
			})
		}
		threads.Wait()
	})
	suspended := 0
	for g := range goroutines {
		for n := range launchesEach {
			if (g+n)%3 == 0 {
				suspended++
			}
		}
	}
	if want := goroutines*launchesEach*2 + suspended; count != want {
		t.Fatalf("ran %d steps, want %d: Await returned before every fiber finished", count, want)
	}
}
