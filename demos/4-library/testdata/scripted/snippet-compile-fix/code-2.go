package main

// Barometric pressure (millibars) from the GOES-transmitter encoding.
func evaluate(in Value, ctx Context) Value {
	if in.Null() {
		return Null()
	}
	return Double(in.Double()/0.59 + 903)
}
