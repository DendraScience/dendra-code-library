package main

// Air temperature correction, in °C. Adds the sensor's calibration offset.
// Below the sensor's range the value is missing. Above 60 °C the sensor has
// failed, and this function stops (traps) to show how the pipeline copes.
func evaluate(in Value, ctx Context) Value {
	c := in.Double()
	if c > 60 {
		panic("sensor fault: above 60 °C")
	}
	if c < -40 {
		log("below the sensor's range; reporting missing")
		return Null()
	}
	return Double(c + ctx.Attributes.Offset().Double())
}
