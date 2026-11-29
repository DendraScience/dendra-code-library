package main

import "math"

func evaluate(in Value, ctx Context) Value {
    // If the input is missing, propagate the gap.
    if in.Null() {
        return Null()
    }
    // If the input is already marked invalid, keep it invalid.
    if in.Invalid() {
        return Invalid()
    }
    // Extract the numeric value. Double() also works for integer types.
    v := in.Double()
    // Values above 108 are considered invalid.
    if v > 108 {
        return Invalid()
    }
    // Clamp values to a maximum of 100.
    if v > 100 {
        v = 100
    }
    // Return the (possibly clamped) value as a DOUBLE.
    return Double(v)
}
