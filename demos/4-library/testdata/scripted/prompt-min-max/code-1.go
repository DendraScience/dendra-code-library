package main

// Flag values outside a min and max as missing.
func evaluate(in Value, ctx Context) Value {
	if in.Null() {
		return Null()
	}
	v := in.Double()
	if v < ctx.Attributes.Min().Double() || v > ctx.Attributes.Max().Double() {
		return Null()
	}
	return in
}
