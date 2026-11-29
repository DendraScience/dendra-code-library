package main

// A temperature sensor read slightly low until it was recalibrated on
// 2024-06-01. Records before that date get the correction from the
// calibration report; records after it are already right.
const recalibratedAt int64 = 1717200000000 // 2024-06-01T00:00:00Z

func evaluate(in Value, ctx Context) Value {
	if ctx.TimeUnixMilli < recalibratedAt {
		return Double(in.Double()*1.02 + 0.1)
	}
	return in
}
