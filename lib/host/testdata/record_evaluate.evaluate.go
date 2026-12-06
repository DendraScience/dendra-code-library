package main

// Relative humidity sensors can read a little over 100 %. Standard practice
// is to report 100 % for those, and to treat anything over 108 % as a bad
// reading (invalid).
func evaluate(in Value, ctx Context) Value {
	rh := in.Double()
	if rh > 108 {
		return Invalid()
	}
	if rh > 100 {
		return Double(100)
	}
	return in
}
