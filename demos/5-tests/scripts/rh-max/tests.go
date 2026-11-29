package main

func tests(t *T) {
	t.Example("below the limit is unchanged", Double(50)).Want(Double(50))
	t.Example("clamps at 100", Double(104)).Want(Double(100))
	t.Example("108 still clamps", Double(108)).Want(Double(100))
	t.Example("above 108 is invalid", Double(108.1)).WantInvalid()
	t.Example("zero is a real value", Double(0)).Want(Double(0))

	t.Property("never above 100", Sweep(0, 120, 0.5), func(in, out Value) bool {
		return out.Invalid() || out.Double() <= 100
	})
	t.Property("invalid only above 108", Sweep(0, 120, 0.5), func(in, out Value) bool {
		return out.Invalid() == (in.Double() > 108)
	})
	t.Property("unchanged up to 100", Sweep(0, 100, 0.25), func(in, out Value) bool {
		return out.Double() == in.Double()
	})
}
