package main

func tests(t *T) {
	t.Example("level is height minus range", Double(1.25)).
		Attr("height", Double(3.5)).
		Want(Double(2.25))
	t.Example("range equal to height is level zero", Double(3.5)).
		Attr("height", Double(3.5)).
		Want(Double(0))

	t.Property("level plus range is the height", Sweep(0, 3.5, 0.05), func(in, out Value) bool {
		d := out.Double() + in.Double() - 3.5
		return d < 1e-9 && d > -1e-9
	}).Attr("height", Double(3.5))
}
