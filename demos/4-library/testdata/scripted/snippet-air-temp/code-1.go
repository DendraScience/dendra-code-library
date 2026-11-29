package main

// Air temperature (degC) corrected by the sensor's calibration offset.
//
// Readings below -40 are outside the sensor's range. Above 60 the sensor
// has failed.
func evaluate(in Value, ctx Context) Value {
	if in.Null() {
		return Null()
	}
	temp := in.Double()
	if temp > 60 {
		panic("sensor fault: above 60 C")
	}
	if temp < -40 {
		return Null()
	}
	return Double(temp + ctx.Attributes.Offset().Double())
}
