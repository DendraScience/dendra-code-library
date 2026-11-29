package main

// A sonic, laser, or radar range finder mounted above the ground measures
// the distance down to the water or snow surface. The level is the mounting
// height minus that distance. The height is a datastream attribute in
// metres; the host refuses a height recorded in any other unit.
func evaluate(in Value, ctx Context) Value {
	height := ctx.Attributes.Height()
	if height.Null() {
		return Null()
	}
	return Double(height.Double() - in.Double())
}
