package main

// Water level from a range finder: the sensor's mounting height above the
// ground minus the measured range.
func evaluate(in Value, ctx Context) Value {
	height := ctx.Attributes.Height()
	if in.Null() || height.Null() {
		return Null()
	}
	return Double(height.Double() - in.Double())
}
