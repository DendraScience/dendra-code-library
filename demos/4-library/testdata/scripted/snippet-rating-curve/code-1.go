package main

import "math"

// Discharge (m3/s) from stage (m) using a rating curve.
func evaluate(in Value, ctx Context) Value {
	if in.Null() {
		return Null()
	}
	stage := in.Double()
	zeroFlow := ctx.Attributes.ZeroFlow().Double()
	if stage < zeroFlow {
		return Null()
	}
	return Double(ctx.Attributes.Cr().Double() * math.Pow(stage-zeroFlow, ctx.Attributes.Exponent().Double()))
}
