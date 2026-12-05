package exception

import "testing"

type errorFailure struct {
	Failed bool
	Left   Error
}

func TestAFailureHoldsTheErrorItFailedWith(t *testing.T) {
	e, failed := FailureOf(Failed[errorFailure](NewError("boom")))
	if !failed || e.Message != "boom" {
		t.Fatalf("got %v %v", e, failed)
	}
}

func TestTheZeroFailureHoldsNoError(t *testing.T) {
	if _, failed := FailureOf(errorFailure{}); failed {
		t.Fatal("the zero failure failed")
	}
}
