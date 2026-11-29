package main

// Barometric pressure (millibars) from the GOES-transmitter encoding.
func evaluate(in Value, ctx Context) Value {
	return (in / 0.59) + 903
}
