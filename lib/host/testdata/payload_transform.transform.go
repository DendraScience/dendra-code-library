package main

// Campbell loggers write -7999 when a sensor fails to read. Store those as
// no value instead of a number. A record where every reading is the sentinel
// carries nothing, so it is rejected.
const sentinel = -7999

func transform(in Row, ctx Context) (Row, bool) {
	readings, dropped := 0, 0
	for _, name := range in.Names() {
		v := in.Get(name)
		if v.Type() != FieldTypeDouble {
			continue
		}
		readings++
		if v.Double() == sentinel {
			in.Set(name, Null())
			dropped++
		}
	}
	if readings > 0 && dropped == readings {
		return in, false
	}
	return in, true
}
