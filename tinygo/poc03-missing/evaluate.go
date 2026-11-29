//go:build tinygo

package main

// relativeHumidityEnforceMaximum from assemblyscript/assembly/index.ts.
// Above 108 there is no sample. Input 0 returns Double(0), a real zero.
func evaluate(in Value, ctx Context) Value {
	v := in.Double()
	if v > 108 {
		return Null()
	}
	if v > 100 {
		return Double(100)
	}
	return in
}
