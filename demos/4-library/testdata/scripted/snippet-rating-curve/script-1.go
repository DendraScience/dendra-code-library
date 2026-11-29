package main

func tests(t *T) {
	t.Example("linear curve at 3 m", Double(3)).
		Attr("Cr", Double(2)).Attr("zero_flow", Double(1)).Attr("exponent", Double(1)).
		WantNear(Double(4), 1e-9)

	t.Property("missing below zero_flow", Sweep(0, 0.99, 0.01), func(in, out Value) bool {
		return out.Null()
	}).Attr("Cr", Double(4.2)).Attr("zero_flow", Double(1)).Attr("exponent", Double(1.6))

	t.Property("a value at and above zero_flow", Sweep(1, 5, 0.05), func(in, out Value) bool {
		return !out.Null()
	}).Attr("Cr", Double(4.2)).Attr("zero_flow", Double(1)).Attr("exponent", Double(1.6))

	t.Property("never negative", Sweep(1, 5, 0.05), func(in, out Value) bool {
		return out.Null() || out.Double() >= 0
	}).Attr("Cr", Double(4.2)).Attr("zero_flow", Double(1)).Attr("exponent", Double(1.6))
}
