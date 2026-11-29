package main

// Relative humidity (%), clamped at 100. Over 108 is a bad reading.
func evaluate(in Value, ctx Context) Value {
	if in.Null() {
		return Null()
	}
	rh := in.Double()
	if rh > 100 {
		return Double(100)
	}
	if rh > 108 {
		return Null()
	}
	return in
}
