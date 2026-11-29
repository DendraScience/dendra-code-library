package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHumidity(t *testing.T) {
	g := buildGuest(t, ".")
	t.Cleanup(g.close)

	// One instance. 108.1 is empty because ok == 0, not because the float is 0.
	// Input 0 is a stored zero.
	cases := []struct {
		in    float64
		ok    int32
		value float64
		empty bool
	}{
		{50, 1, 50, false},
		{104, 1, 100, false},
		{108, 1, 100, false},
		{108.1, 0, 0, true},
		{0, 1, 0, false},
	}
	for _, tc := range cases {
		ok, value, empty := g.callDouble(t, tc.in)
		if ok != tc.ok || empty != tc.empty || (!tc.empty && value != tc.value) {
			t.Fatalf("evaluate(%v) ok=%d value=%v empty=%v, want ok=%d value=%v empty=%v",
				tc.in, ok, value, empty, tc.ok, tc.value, tc.empty)
		}
	}
}

func TestNaNIsEmpty(t *testing.T) {
	dir := guestDir(t, `//go:build tinygo

package main

import "math"

func evaluate(in Value, ctx Context) Value {
	return Double(math.NaN())
}
`)
	g := buildGuest(t, dir)
	t.Cleanup(g.close)
	ok, _, empty := g.callDouble(t, 1)
	if ok != 1 {
		t.Fatalf("guest ok=%d, want 1", ok)
	}
	if !empty {
		t.Fatal("NaN was stored")
	}
}

// A double function that returns an Integer sample traps in the prelude.
// The host never reads a view that the declared output type did not select.
func TestWrongOutputTypeTraps(t *testing.T) {
	dir := guestDir(t, `//go:build tinygo

package main

func evaluate(in Value, ctx Context) Value {
	return Integer(1)
}
`)
	g := buildGuest(t, dir)
	t.Cleanup(g.close)
	if !g.mem.Write(g.in, make([]byte, inHeaderSize)) ||
		!g.mem.WriteUint32Le(g.in+offType, uint32(fieldTypeDouble)) {
		t.Fatal("write input header")
	}
	_, err := g.eval.Call(g.ctx)
	if err == nil || !strings.Contains(err.Error(), "unreachable") {
		t.Fatalf("wrong output type err=%v, want unreachable", err)
	}
}

func guestDir(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	pre, err := os.ReadFile("prelude.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "prelude.go"), pre, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "evaluate.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module guest\n\ngo 1.25.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}
