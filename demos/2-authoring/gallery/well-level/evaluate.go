package main

// Groundwater level in a well, as metres relative to the ground (negative is
// below ground). A pressure transducer hangs on a cable inside the well:
//
//	level = pressure × psi2meter + wellhead_height − cable_length + calibration
//
// psi2meter is the transducer's own pressure-to-water-column factor, set per
// site. calibration is optional; without it, no adjustment is made.
func evaluate(in Value, ctx Context) Value {
	a := ctx.Attributes
	level := in.Double()*a.Psi2meter().Double() + a.WellheadHeight().Double() - a.CableLength().Double()
	if cal := a.Calibration(); !cal.Null() {
		level += cal.Double()
	}
	return Double(level)
}
