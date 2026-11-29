package main

import "math"

// Discharge (m³/s) from stream stage (m) with a power-law rating curve:
// Cr × (stage − zero_flow) ^ exponent. Below zero flow there is no discharge
// to report, so the value is missing rather than zero.
func evaluate(in Value, ctx Context) Value {
	a := ctx.Attributes
	stage := in.Double()
	if stage < a.ZeroFlow().Double() {
		return Null()
	}
	return Double(a.Cr().Double() * math.Pow(stage-a.ZeroFlow().Double(), a.Exponent().Double()))
}
