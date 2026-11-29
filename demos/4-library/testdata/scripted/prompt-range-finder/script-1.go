package main

func tests(t *T) {
	t.Example("height minus range", Double(1.25)).Attr("height", Double(3.5)).WantNear(Double(2.25), 1e-9)

	t.Property("level plus range is the height (3.5 m)", Sweep(0, 3.5, 0.05), func(in, out Value) bool {
		d := out.Double() + in.Double() - 3.5
		return !out.Null() && d < 1e-9 && d > -1e-9
	}).Attr("height", Double(3.5))

	t.Property("level plus range is the height (5 m)", Sweep(0, 5, 0.05), func(in, out Value) bool {
		d := out.Double() + in.Double() - 5
		return !out.Null() && d < 1e-9 && d > -1e-9
	}).Attr("height", Double(5))
}
