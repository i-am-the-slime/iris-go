// Package formatters implements the foreign imports of purescript-formatters.
package formatters

import "github.com/i-am-the-slime/iris-go/prim"

// ShowNumberAsInt implements Data.Formatter.Number.showNumberAsInt, `Math.round(n).toString()`:
// the nearest integer, ties toward positive infinity, written as JavaScript writes a Number, so
// without ".0", in exponent form from 1e21 on, and NaN and Infinity by name.
func ShowNumberAsInt(n float64) string {
	return prim.NumberToString(prim.NumberRound(n))
}
