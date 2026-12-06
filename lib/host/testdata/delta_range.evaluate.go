package main

// span is a delta and band is a range. The weights put each magnitude in
// its own place, so a test can tell First from Second: swapping the two
// reads changes the result. offset is optional. When the datastream omits
// it, Null is true and First and Second are Null, not the number 0. The
// missing case checks that, and only a set offset adds its first magnitude.
func evaluate(in Value, ctx Context) Value {
	span := ctx.Attributes.Span()
	band := ctx.Attributes.Band()
	sum := in.Double()
	sum += 8 * span.First().Double()
	sum += 4 * span.Second().Double()
	sum += 2 * band.First().Double()
	sum += band.Second().Double()
	offset := ctx.Attributes.Offset()
	if offset.Null() {
		// A missing delta is not a pair of zeros. First and Second are
		// Null, so this does not add them.
		if !offset.First().Null() || !offset.Second().Null() {
			return Invalid()
		}
	} else {
		sum += offset.First().Double()
	}
	return Double(sum)
}
