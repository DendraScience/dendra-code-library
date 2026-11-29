//go:build tinygo

package main

// This module echoes every FieldType arm, so the output type is not fixed here.
// A production function still returns one type. An unspecified input header
// arrives as Null(), and returning it is no sample.
func evaluate(in Value, ctx Context) Value {
	return in
}
