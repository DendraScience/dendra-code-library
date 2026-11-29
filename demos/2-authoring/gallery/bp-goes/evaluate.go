package main

// The GOES satellite transmitter only carries a small number, so the logger
// packs barometric pressure as (hPa − 903) × 0.59. This unpacks it back to hPa.
func evaluate(in Value, ctx Context) Value {
	return Double(in.Double()/0.59 + 903)
}
