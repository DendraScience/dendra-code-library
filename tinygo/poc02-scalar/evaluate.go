//go:build tinygo

package main

func evaluate(in Input, ctx Context) (float64, bool) {
	return in.Double, true
}
