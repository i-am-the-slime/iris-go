package direct

import (
	"testing"

	"github.com/i-am-the-slime/iris-go/exception"
)

type eitherErrorInt struct {
	Tag   int
	Error exception.Error
	Int   int
}

var sink int

func BenchmarkTryAsStruct(b *testing.B) {
	for i := 0; i < b.N; i++ {
		e := CatchException(func(x exception.Error) eitherErrorInt {
			return eitherErrorInt{Tag: 0, Error: x}
		}, func() eitherErrorInt { return eitherErrorInt{Tag: 1, Int: i} })
		if e.Tag == 1 {
			sink += e.Int
		}
	}
}

func BenchmarkTryAsResults(b *testing.B) {
	for i := 0; i < b.N; i++ {
		v, err := CatchExceptionResults(func(x exception.Error) (int, errorFailure) {
			return 0, errorFailure{Failed: true, Left: x}
		}, func() (int, errorFailure) { return i, errorFailure{} })
		if !err.Failed {
			sink += v
		}
	}
}

func BenchmarkTryThrownAsStruct(b *testing.B) {
	for i := 0; i < b.N; i++ {
		e := CatchException(func(x exception.Error) eitherErrorInt {
			return eitherErrorInt{Tag: 0, Error: x}
		}, func() eitherErrorInt { panic(exception.Error{Message: "x"}) })
		sink += e.Tag
	}
}

func BenchmarkTryThrownAsResults(b *testing.B) {
	for i := 0; i < b.N; i++ {
		_, err := CatchExceptionResults(func(x exception.Error) (int, errorFailure) {
			return 0, errorFailure{Failed: true, Left: x}
		}, func() (int, errorFailure) { panic(exception.Error{Message: "x"}) })
		if err.Failed {
			sink++
		}
	}
}
