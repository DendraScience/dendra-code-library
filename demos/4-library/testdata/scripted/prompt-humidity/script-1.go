package main

func tests(t *T) {
    t.Example("below 100 unchanged", Double(45.5)).Want(Double(45.5))
    t.Example("at 100 unchanged", Double(100)).Want(Double(100))
    t.Example("clamped to 100", Double(105)).Want(Double(100))
    t.Example("108 clamped to 100", Double(108)).Want(Double(100))
    t.Example("invalid above 108", Double(108.1)).WantInvalid()

    t.Property("clamp or invalid", Sweep(0, 120, 0.5), func(in, out Value) bool {
        if out.Invalid() {
            return in.Double() > 108
        }
        if out.Null() {
            return false
        }
        // output must never exceed 100
        if out.Double() > 100 {
            return false
        }
        // values <=100 are unchanged
        if in.Double() <= 100 {
            return out.Double() == in.Double()
        }
        // values between 100 and 108 (inclusive) are clamped to 100
        if in.Double() > 100 && in.Double() <= 108 {
            return out.Double() == 100
        }
        return false
    })
}
