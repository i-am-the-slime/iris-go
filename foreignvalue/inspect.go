package foreignvalue

import (
	"math"
	"strconv"

	"github.com/i-am-the-slime/iris-go/object"
	"github.com/i-am-the-slime/iris-go/prim"
)

// Inspect writes a Foreign the way Bun's console.log writes a value, for purescript-debug's
// trace and spy: a string as it is, other values as Bun formats them, objects over indented
// lines with a trailing comma and arrays of primitives on one line, `[ 1, 2, 3 ]`, and to any
// depth, as node's util.inspect with `depth: null` does.
//
// A value of a data type is its constructor's name and an object of its fields,
// `Just { value0: 3 }`, as JavaScript writes an instance of the constructor's class. A record's
// fields come in label order, where JavaScript keeps the order the record was built in.
func Inspect(value any) string {
	if text, ok := value.(string); ok && !isUndefined(text) {
		return text
	}
	inspector := &inspector{}
	inspector.value(value, 0)
	return string(inspector.out)
}

type inspector struct{ out []byte }

func (in *inspector) value(value any, depth int) {
	switch v := value.(type) {
	case nil:
		in.out = append(in.out, "null"...)
	case struct{}:
		// Unit, which is undefined in JavaScript.
		in.out = append(in.out, "undefined"...)
	case bool:
		in.out = strconv.AppendBool(in.out, v)
	case float64:
		in.number(v)
	case int:
		in.out = strconv.AppendInt(in.out, int64(v), 10)
	case int32:
		in.out = strconv.AppendInt(in.out, int64(v), 10)
	case string:
		if isUndefined(v) {
			in.out = append(in.out, "undefined"...)
			return
		}
		in.out = appendJSONString(in.out, v)
	case bigInt:
		in.out = v.Append(in.out, 10)
		in.out = append(in.out, 'n')
	case date:
		if iso, valid := v.ToJSON(); valid {
			in.out = append(in.out, iso...)
		} else {
			in.out = append(in.out, "Invalid Date"...)
		}
	case []any:
		in.array(len(v), depth, func(i int) any { return v[i] })
	case []string:
		in.array(len(v), depth, func(i int) any { return v[i] })
	case []float64:
		in.array(len(v), depth, func(i int) any { return v[i] })
	case []int:
		in.array(len(v), depth, func(i int) any { return v[i] })
	case []int32:
		in.array(len(v), depth, func(i int) any { return v[i] })
	case []bool:
		in.array(len(v), depth, func(i int) any { return v[i] })
	case objectTable:
		keys, values := []string{}, []any{}
		for key, member := range object.Entries(v) {
			keys = append(keys, key)
			values = append(values, member)
		}
		in.object(keys, values, depth)
	default:
		if isFunction(value) {
			in.out = append(in.out, "[Function]"...)
			return
		}
		name, fields, _ := dataConstructor(value)
		if name != "" {
			in.out = append(in.out, name...)
			in.out = append(in.out, ' ')
		}
		keys := make([]string, len(fields))
		for i := range fields {
			keys[i] = "value" + strconv.Itoa(i)
		}
		in.object(keys, fields, depth)
	}
}

// number writes a Number as console.log does: as toString, but -0 with its sign.
func (in *inspector) number(n float64) {
	if n == 0 && math.Signbit(n) {
		in.out = append(in.out, "-0"...)
		return
	}
	in.out = prim.AppendNumberString(in.out, n)
}

// array writes primitives on one line, `[ 1, 2 ]`, and other elements on an indented line of
// their own, separated by commas.
func (in *inspector) array(n int, depth int, element func(int) any) {
	if n == 0 {
		in.out = append(in.out, "[]"...)
		return
	}
	flat := true
	for i := range n {
		flat = flat && primitive(element(i))
	}
	if flat {
		in.out = append(in.out, "[ "...)
		for i := range n {
			if i > 0 {
				in.out = append(in.out, ", "...)
			}
			in.value(element(i), depth+1)
		}
		in.out = append(in.out, " ]"...)
		return
	}
	in.out = append(in.out, '[')
	in.newline(depth + 1)
	for i := range n {
		if i > 0 {
			in.out = append(in.out, ", "...)
		}
		in.value(element(i), depth+1)
	}
	in.newline(depth)
	in.out = append(in.out, ']')
}

// object writes each member on its own line, `key: value,`, a key that is not an identifier
// quoted.
func (in *inspector) object(keys []string, values []any, depth int) {
	if len(keys) == 0 {
		in.out = append(in.out, "{}"...)
		return
	}
	in.out = append(in.out, '{')
	for i, key := range keys {
		in.newline(depth + 1)
		if identifier(key) {
			in.out = append(in.out, key...)
		} else {
			in.out = appendJSONString(in.out, key)
		}
		in.out = append(in.out, ": "...)
		in.value(values[i], depth+1)
		in.out = append(in.out, ',')
	}
	in.newline(depth)
	in.out = append(in.out, '}')
}

func (in *inspector) newline(depth int) {
	in.out = append(in.out, '\n')
	for range depth {
		in.out = append(in.out, "  "...)
	}
}

func primitive(value any) bool {
	switch value.(type) {
	case nil, struct{}, bool, float64, int, int32, string, bigInt:
		return true
	}
	return false
}

func identifier(key string) bool {
	if key == "" || (key[0] >= '0' && key[0] <= '9') {
		return false
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if !(c == '_' || c == '$' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return false
		}
	}
	return true
}
