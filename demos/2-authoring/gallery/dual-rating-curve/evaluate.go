package main

import "math"

// Discharge from stage with two rating curves: one for high flow above the
// stage threshold, one for low flow at or below it. Below zero flow there is
// no discharge to report.
func evaluate(in Value, ctx Context) Value {
	a := ctx.Attributes
	stage := in.Double()
	depth := stage - a.ZeroFlow().Double()
	if depth < 0 {
		return Null()
	}
	if stage > a.StreamThreshold().Double() {
		return Double(a.CrH().Double() * math.Pow(depth, a.ExponentH().Double()))
	}
	return Double(a.CrL().Double() * math.Pow(depth, a.ExponentL().Double()))
}
