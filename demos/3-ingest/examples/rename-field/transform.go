package main

// A logger program update renamed the air temperature column. Rename it back
// as records arrive, so the table, and every datastream mapped to it, keeps
// one field name across the change.
func transform(in Row, ctx Context) (Row, bool) {
	in.Rename("AirTemp_C_Avg", "AirTC_Avg")
	return in, true
}
