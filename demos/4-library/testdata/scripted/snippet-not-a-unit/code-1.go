package main

// Rain gauge with an imperial-diameter funnel, calibrated to metric.
func evaluate(in Value, ctx Context) Value {
	if in.Null() {
		return Null()
	}
	return Double(25.5 * in.Double())
}
