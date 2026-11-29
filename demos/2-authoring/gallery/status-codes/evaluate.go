package main

// Some soil moisture loggers write a number when the reading is good and a
// short code when it is not: "OVR" when the soil is saturated past the
// sensor's range, "ERR" or "NAN" when the reading failed. The table field
// holds either, so this function switches on the input's type. A failed
// reading is invalid.
func evaluate(in Value, ctx Context) Value {
	switch in.Type() {
	case FieldTypeDouble:
		return in
	case FieldTypeInteger:
		return Double(float64(in.Integer()))
	case FieldTypeString:
		if in.String() == "OVR" {
			return Double(100) // saturated: report the top of the range
		}
		log("status code " + in.String() + "; the reading failed")
	}
	return Invalid()
}
