package main

import "math"

// Add a dew point field, computed from air temperature (°C) and relative
// humidity (%) with the Magnus formula, so it is stored with the record.
func transform(in Row, ctx Context) (Row, bool) {
	t, rh := in.Get("AirTC_Avg"), in.Get("RH_Avg")
	if t.Null() || rh.Null() || rh.Double() <= 0 {
		in.Set("DewPoint_C", Null())
		return in, true
	}
	const b, c = 17.62, 243.12
	g := math.Log(rh.Double()/100) + b*t.Double()/(c+t.Double())
	in.Set("DewPoint_C", Double(c*g/(b-g)))
	return in, true
}
