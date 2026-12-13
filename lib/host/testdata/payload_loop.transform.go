package main

// This function does not return. payload_transform may loop, and the host
// stops it when the caller's context is cancelled. A record function cannot
// be written this way.
func transform(in Row, ctx Context) (Row, bool) {
	for {
	}
}
