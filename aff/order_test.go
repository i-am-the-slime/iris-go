package aff

import (
	"strconv"
	"testing"

	"github.com/i-am-the-slime/iris-go/eventloop"
	"github.com/i-am-the-slime/iris-go/exception"
)

// The orders below are Aff.js's; each test runs its program repeatedly, as the order used to
// change from run to run.
const repetitions = 20

func TestEqualDelaysCompleteInTheOrderTheyWereScheduled(t *testing.T) {
	for range repetitions {
		log := &trace{}
		launch(func() struct{} {
			ParApplyDirect(func() func(struct{}) struct{} {
				DelayDirect(nil, 2)
				log.add("foo")
				return func(struct{}) struct{} { return struct{}{} }
			}, func() struct{} {
				DelayDirect(nil, 2)
				log.add("bar")
				return struct{}{}
			})
			return struct{}{}
		})
		eventloop.Await()
		expect(t, log, "foo,bar")
	}
}

func TestFibersResumeInTheOrderTheirStepsCompleted(t *testing.T) {
	for range repetitions {
		log := &trace{}
		callbacks := make([]func(outcome), 3)
		for index := range callbacks {
			launch(func() struct{} {
				makeAff(func(k func(outcome)) { callbacks[index] = k })
				log.add("resumed " + strconv.Itoa(index))
				return struct{}{}
			})
		}
		launch(func() struct{} {
			for _, index := range []int{2, 0, 1} {
				callbacks[index](outcome{value: 0})
			}
			log.add("completed all")
			return struct{}{}
		})
		eventloop.Await()
		expect(t, log, "completed all,resumed 2,resumed 0,resumed 1")
	}
}

func TestACompletionOutsideAFiberResumesTheFiberAtOnce(t *testing.T) {
	log := &trace{}
	var callback func(outcome)
	launch(func() struct{} {
		makeAff(func(k func(outcome)) { callback = k })
		log.add("resumed")
		return struct{}{}
	})
	log.add("main")
	callback(outcome{value: 0})
	log.add("main again")
	eventloop.Await()
	expect(t, log, "main,resumed,main again")
}

func TestKillingAFiberThatWaitsInTheRunQueueRunsItsCanceler(t *testing.T) {
	for range repetitions {
		log := &trace{}
		var callback func(outcome)
		waiting := launch(func() struct{} {
			MakeAffDirect(
				func(result outcome) bool { return false },
				func(result outcome) exception.Error { return exception.Error{} },
				func(result outcome) int { return 0 },
				func(k func(outcome)) func(exception.Error) {
					callback = k
					return func(exception.Error) { log.add("canceled") }
				})
			log.add("resumed")
			return struct{}{}
		})
		launch(func() struct{} {
			callback(outcome{value: 0})
			kill(waiting, exception.Error{Message: "kill"}, func() { log.add("killed") })
			log.add("killer goes on")
			return struct{}{}
		})
		eventloop.Await()
		expect(t, log, "canceled,killed,killer goes on")
	}
}

func TestASynchronousSuccessKillsTheOperandsAfterItBeforeTheyStart(t *testing.T) {
	for range repetitions {
		log := &trace{}
		operand := func(name string) func() string {
			return func() string {
				log.add(name)
				return name
			}
		}
		var result string
		launch(func() struct{} {
			result = ParAltDirect(func() string {
				return ParAltDirect(operand("foo"), operand("bar"))
			}, operand("baz"))
			return struct{}{}
		})
		eventloop.Await()
		expect(t, log, "foo")
		if result != "foo" {
			t.Fatalf("result = %q", result)
		}
	}
}
