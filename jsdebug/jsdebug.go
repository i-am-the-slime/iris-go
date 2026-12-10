// Package jsdebug implements the foreign imports of purescript-debug's Debug. The traced values
// arrive in Foreign's representation and are written as foreignvalue.Inspect writes them, which
// is close to what console.log writes in JavaScript.
package jsdebug

import (
	"time"

	"github.com/i-am-the-slime/iris-go/console"
	"github.com/i-am-the-slime/iris-go/foreignvalue"
	"github.com/i-am-the-slime/iris-go/prim"
)

// Trace is `console.log(value)`.
func Trace(value any) {
	console.Print(foreignvalue.Inspect(value))
}

// Spy is `console.log(tag + ":", value)`.
func Spy(tag string, value any) {
	console.Print(tag + ": " + foreignvalue.Inspect(value))
}

var origin = time.Now()

// Now is `performance.now()`: milliseconds since the program started, with a fraction.
func Now() float64 {
	return float64(time.Since(origin).Nanoseconds()) / 1e6
}

// Took writes how long traceTime's computation, started at a Now, took: `name took 1.25ms`.
func Took(name string, started float64) {
	console.Print(name + " took " + prim.NumberToString(Now()-started) + "ms")
}
