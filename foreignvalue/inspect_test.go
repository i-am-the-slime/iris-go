package foreignvalue

import (
	"testing"

	"github.com/i-am-the-slime/iris-go/object"
)

func record(keys []string, values []any) any {
	table := object.Empty[any]()
	for i, key := range keys {
		object.Poke(key, values[i], table)
	}
	return table
}

type tracedShape struct {
	tag  int
	side int
}

var _ = DataConstructorFields(func(value tracedShape) []any {
	if value.tag == 0 {
		return []any{"Empty"}
	}
	return []any{"Square", value.side}
})

func TestInspectWritesValuesAsConsoleLogDoes(t *testing.T) {
	cases := []struct {
		value    any
		expected string
	}{
		{"as it is", "as it is"},
		{[]any{"quoted", 1.5, true}, `[ "quoted", 1.5, true ]`},
		{[]int{}, "[]"},
		{struct{}{}, "undefined"},
		{Undefined, "undefined"},
		{nil, "null"},
		{record([]string{"a", "not an identifier"}, []any{1, []any{tracedShape{tag: 1, side: 2}}}),
			"{\n  a: 1,\n  \"not an identifier\": [\n    Square {\n      value0: 2,\n    }\n  ],\n}"},
		{tracedShape{}, "Empty {}"},
	}
	for _, c := range cases {
		if got := Inspect(c.value); got != c.expected {
			t.Errorf("got\n%s\nexpected\n%s", got, c.expected)
		}
	}
}
