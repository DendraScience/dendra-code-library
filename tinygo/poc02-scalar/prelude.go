//go:build tinygo

package main

// evaluateBatch is reserved (open decision 11). Not implemented.
// evaluateDatapoints is reserved (Phase 6). Not implemented.

type Input struct {
	Type    int32 // metadata FieldType number
	Boolean bool
	Integer int64
	Double  float64
	String  string
	Time    int64 // unix milliseconds
}

type Context struct {
	TimeUnixMilli int64
}

// TinyGo lowers the five results to a leading i32 pointer on the WASM export.
// The host reads a 32-byte struct: ok at 0, outBits at 8, outNum at 16,
// outPtr at 24, outLen at 28.
//
//export evaluate
func exportEvaluate(typ int32, bits int64, num float64, strPtr uint32, strLen int32, timeUnixMilli int64) (ok int32, outBits int64, outNum float64, outPtr uint32, outLen int32) {
	v, good := evaluate(Input{Type: typ, Double: num}, Context{TimeUnixMilli: timeUnixMilli})
	if !good {
		return 0, 0, 0, 0, 0
	}
	return 1, 0, v, 0, 0
}
