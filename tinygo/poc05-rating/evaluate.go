//go:build tinygo

package main

import "math"

// ratingNotBefore is 2020-01-01T00:00:00Z. An earlier record time is no sample.
// The attribute slots are not part of that check.
const ratingNotBefore int64 = 1_577_836_800_000

// dischargeUsingRatingsCurve from assemblyscript/assembly/index.ts,
// plus shift and site. shift is added to the stage when it is present.
// A missing zero_flow is Null(). A zero_flow of 0 is a real coefficient.
func evaluate(in Value, ctx Context) Value {
	if ctx.TimeUnixMilli < ratingNotBefore {
		return Null()
	}
	attrs := ctx.Attributes
	zero := attrs.ZeroFlow()
	if zero.Null() {
		return Null()
	}
	if attrs.Site().String() == "no" {
		return Null()
	}
	stage := in.Double()
	if shift := attrs.Shift(); !shift.Null() {
		stage += shift.Double()
	}
	return Double(attrs.Cr().Double() * math.Pow(stage-zero.Double(), attrs.Exponent().Double()))
}
