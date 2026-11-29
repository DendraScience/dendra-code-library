package main

func tests(t *T) {
	t.Example("linear curve at 3 m", Double(3)).
		Attr("Cr", Double(2)).Attr("zero_flow", Double(1)).Attr("exponent", Double(1)).
		Want(Double(4))
	t.Example("power curve at 2.5 m", Double(2.5)).
		Attr("Cr", Double(4.2)).Attr("zero_flow", Double(0.3)).Attr("exponent", Double(1.6)).
		WantNear(Double(14.829468), 1e-5)
	t.Example("at zero flow is zero discharge", Double(0.3)).
		Attr("Cr", Double(4.2)).Attr("zero_flow", Double(0.3)).Attr("exponent", Double(1.6)).
		Want(Double(0))

	t.Property("missing below zero flow", Sweep(0, 0.29, 0.01), func(in, out Value) bool {
		return out.Null()
	}).Attr("Cr", Double(4.2)).Attr("zero_flow", Double(0.3)).Attr("exponent", Double(1.6))

	t.Property("never negative", Sweep(0.3, 5, 0.05), func(in, out Value) bool {
		return !out.Null() && out.Double() >= 0
	}).Attr("Cr", Double(4.2)).Attr("zero_flow", Double(0.3)).Attr("exponent", Double(1.6))

	// Discharge grows with stage. Each input is compared with the last one seen.
	last := -1.0
	t.Property("increases with stage", Sweep(0.31, 5, 0.01), func(in, out Value) bool {
		ok := out.Double() > last
		last = out.Double()
		return ok
	}).Attr("Cr", Double(4.2)).Attr("zero_flow", Double(0.3)).Attr("exponent", Double(1.6))
}
