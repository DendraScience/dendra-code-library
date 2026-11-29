package main

import "testing"

func TestRatingCurve(t *testing.T) {
	g := buildGuest(t, ".")
	t.Cleanup(g.close)

	// One compile. Later writes are guest memory, not a rebuild.
	// Blob is "m" then "ok". shift's unit is at 0. site's text is at 1.
	const at int64 = 1_577_836_800_000
	g.writeAttrBytes(t, []byte{'m', 'o', 'k'})
	g.writeSlot(t, 0, kindDouble, 0, 0, 0, 2, 0)
	g.writeSlot(t, 1, kindDouble, 0, 0, 0, 1, 0)
	g.writeSlot(t, 2, kindDouble, 0, 0, 0, 1, 0)
	g.writeSlot(t, 3, kindValueWithUnit, 0, 0, 1, 0, 0)
	g.writeSlot(t, 4, kindString, 1, 2, 0, 0, 0)

	check := func(stage float64, time int64, ok int32, value float64, empty bool) {
		t.Helper()
		gotOK, got, gotEmpty := g.callDouble(t, stage, time)
		if gotOK != ok || gotEmpty != empty || (!empty && got != value) {
			t.Fatalf("stage %v time %d: ok=%d value=%v empty=%v, want ok=%d value=%v empty=%v",
				stage, time, gotOK, got, gotEmpty, ok, value, empty)
		}
	}

	// Cr=2, zero_flow=1, exponent=1, shift=0: 2 * (stage-1) ** 1
	check(2, at, 1, 2, false)
	check(3, at, 1, 4, false)
	check(5, at, 1, 8, false)

	check(2, at-1, 0, 0, true)
	check(2, at, 1, 2, false)

	if !g.mem.Write(g.attrStr+1, []byte("no")) {
		t.Fatal("write site")
	}
	check(2, at, 0, 0, true)
	if !g.mem.Write(g.attrStr+1, []byte("ok")) {
		t.Fatal("restore site")
	}

	// shift=1 adds 1 to the stage. zero_flow is still 1: 2 * ((2+1)-1) ** 1
	g.writeSlot(t, 3, kindValueWithUnit, 0, 0, 1, 1, 0)
	check(2, at, 1, 4, false)
	g.writeSlot(t, 3, kindValueWithUnit, 0, 0, 1, 0, 0)

	// Kind 2 and value 0 is a real coefficient: 2 * (2-0) ** 1
	g.writeSlot(t, 1, kindDouble, 0, 0, 0, 0, 0)
	check(2, at, 1, 4, false)
	g.writeSlot(t, 1, 0, 0, 0, 0, 0, 0)
	check(2, at, 0, 0, true)
}
