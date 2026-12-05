package aff

import (
	"testing"
	"time"

	"github.com/i-am-the-slime/iris-go/eventloop"
	"github.com/i-am-the-slime/iris-go/exception"
)

// errorFailure stands in for the failure struct a generated program declares for `Either Error a`.
type errorFailure struct {
	Failed bool
	Left   exception.Error
}

type onCompleteRecord struct{ Handler func(func(int, errorFailure)) }

func TestMakeAffResultsResumesWithTheValueFromAnotherGoroutine(t *testing.T) {
	result := 0
	launch(func() struct{} {
		result = MakeAffResults(func(k func(int, errorFailure)) func(exception.Error) {
			done := eventloop.Hold()
			go func() {
				time.Sleep(5 * time.Millisecond)
				k(42, errorFailure{})
				done()
			}()
			return func(exception.Error) {}
		})
		return struct{}{}
	})
	eventloop.Await()
	if result != 42 {
		t.Fatalf("result = %d", result)
	}
}

func TestMakeAffResultsThrowsTheFailure(t *testing.T) {
	caught := ""
	launch(func() struct{} {
		defer func() { caught = recover().(exception.Error).Message }()
		MakeAffResults(func(k func(int, errorFailure)) func(exception.Error) {
			k(0, errorFailure{Failed: true, Left: exception.NewError("boom")})
			return func(exception.Error) {}
		})
		return struct{}{}
	})
	eventloop.Await()
	if caught != "boom" {
		t.Fatalf("caught %q", caught)
	}
}

func TestFiberFieldsResultsJoinAndKillTakeTheFailureApart(t *testing.T) {
	var log trace
	claimTheTestsLock()
	child := NewFiber(func() int { return 7 })
	failing := NewFiber(func() int { panic(exception.NewError("child failed")) })
	handler := func(c onCompleteRecord) func(func(int, errorFailure)) { return c.Handler }
	_, join, _, _, run := FiberFieldsResults(child, handler)
	_, joinFailing, _, _, _ := FiberFieldsResults(failing, handler)
	_, _, kill, _, _ := FiberFieldsResults(NewFiber(func() int { return 0 }), handler)
	join(func(value int, err errorFailure) {
		log.add("joined " + map[bool]string{false: "", true: "failed "}[err.Failed] + string(rune('0'+value)))
	})
	joinFailing(func(_ int, err errorFailure) { log.add("joined failed " + err.Left.Message) })
	kill(exception.NewError("stop"))(func(_ struct{}, err errorFailure) {
		log.add("killed " + map[bool]string{false: "cleanly", true: "failed"}[err.Failed])
	})
	run()
	eventloop.Await()
	expect(t, &log, "joined 7,joined failed child failed,killed cleanly")
}
