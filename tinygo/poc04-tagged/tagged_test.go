package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEchoArms(t *testing.T) {
	g := buildGuest(t, ".")
	t.Cleanup(g.close)

	// 2020-01-01T00:00:00Z in the DATE arm. The record timestamp is different
	// so a prelude that copies inHeader.Time into the output fails.
	const dateMillis int64 = 1_577_836_800_000
	const recordMillis int64 = 1_600_000_000_000
	const integer int64 = -(1 << 40)

	yes := g.call(t, fieldTypeBoolean, 1, 0, "", recordMillis)
	if yes.err != nil || !yes.called || yes.ok != 1 || yes.bits != 1 {
		t.Fatalf("bool true: %+v", yes)
	}
	no := g.call(t, fieldTypeBoolean, 0, 0, "", recordMillis)
	if no.err != nil || !no.called || no.ok != 1 || no.bits != 0 {
		t.Fatalf("bool false: %+v", no)
	}
	n := g.call(t, fieldTypeInteger, integer, 0, "", recordMillis)
	if n.err != nil || n.ok != 1 || n.bits != integer {
		t.Fatalf("integer: %+v", n)
	}
	d := g.call(t, fieldTypeDouble, 0, 12.5, "", recordMillis)
	if d.err != nil || d.ok != 1 || d.num != 12.5 {
		t.Fatalf("double: %+v", d)
	}
	first := g.call(t, fieldTypeString, 0, 0, "alpha", recordMillis)
	if first.err != nil || first.ok != 1 || first.str != "alpha" {
		t.Fatalf("string alpha: %+v", first)
	}
	date := g.call(t, fieldTypeDate, dateMillis, 0, "", recordMillis)
	if date.err != nil || date.ok != 1 || date.bits != dateMillis {
		t.Fatalf("date: %+v", date)
	}
	second := g.call(t, fieldTypeString, 0, 0, "beta", recordMillis)
	if second.err != nil || second.ok != 1 || second.str != "beta" {
		t.Fatalf("string beta: %+v", second)
	}
	if first.str != "alpha" || second.str != "beta" {
		t.Fatalf("host copies %q %q", first.str, second.str)
	}

	miss := g.call(t, fieldTypeUnspecified, 0, 0, "", recordMillis)
	if miss.err != nil || !miss.called || miss.ok != 0 {
		t.Fatalf("unspecified: %+v", miss)
	}

	exact := strings.Repeat("z", inStrCap)
	fit := g.call(t, fieldTypeString, 0, 0, exact, recordMillis)
	if fit.err != nil || !fit.called || fit.ok != 1 || fit.str != exact {
		t.Fatalf("4096-byte string ok=%d called=%v err=%v len=%d", fit.ok, fit.called, fit.err, len(fit.str))
	}
	over := g.call(t, fieldTypeString, 0, 0, strings.Repeat("y", inStrCap+1), recordMillis)
	if over.called || over.err != nil || over.ok != 0 || over.str != "" {
		t.Fatalf("over-cap input: %+v", over)
	}
	if first.str != "alpha" || second.str != "beta" {
		t.Fatalf("host copies after later calls %q %q", first.str, second.str)
	}
}

func TestOutputOverCapTraps(t *testing.T) {
	dir := t.TempDir()
	pre, err := os.ReadFile("prelude.go")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "prelude.go"), pre, 0o644); err != nil {
		t.Fatal(err)
	}
	// string() copies through the 4096-byte wasm stack and traps before return.
	// unsafe.String shares the heap buffer so this guest can hand the prelude
	// 4097 bytes. The prelude panics instead of truncating.
	src := `//go:build tinygo

package main

import "unsafe"

var sink []byte

func evaluate(in Value, ctx Context) Value {
	sink = make([]byte, outStrCap+1)
	return String(unsafe.String(&sink[0], len(sink)))
}
`
	if err := os.WriteFile(filepath.Join(dir, "evaluate.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module guest\n\ngo 1.25.1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	g := buildGuest(t, dir)
	t.Cleanup(g.close)
	got := g.call(t, fieldTypeString, 0, 0, "", 0)
	if !got.called || got.err == nil || got.str != "" || got.ok != 0 {
		t.Fatalf("over-cap output: %+v", got)
	}
	if !strings.Contains(got.err.Error(), "unreachable") {
		t.Fatalf("over-cap output err=%s", got.err.Error())
	}
}
