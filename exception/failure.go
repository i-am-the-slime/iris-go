package exception

// Failure is a generated program's failure struct for `Either Error a`: the
// `Left` of an Either a Go function takes or returns apart from its `Right`,
// as `func(a A, err ErrorFailure)`, and whether there is one. Its zero value
// says there is none.
type Failure interface {
	~struct {
		Failed bool
		Left   Error
	}
}

// Failed is the failure F of the error.
func Failed[F Failure](e Error) F {
	return F(struct {
		Failed bool
		Left   Error
	}{Failed: true, Left: e})
}

// FailureOf is the error a failure F holds, and whether it holds one.
func FailureOf[F Failure](failure F) (Error, bool) {
	plain := struct {
		Failed bool
		Left   Error
	}(failure)
	return plain.Left, plain.Failed
}
