// Demo 4.1: a library on disk, used through the codelib commands.
package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// session runs codelib commands against one library folder, the way a
// person would at a terminal.
type session struct {
	t   *testing.T
	lib string
}

func newSession(t *testing.T) *session {
	return &session{t: t, lib: filepath.Join(t.TempDir(), "library")}
}

// ok runs a command that must succeed and returns its output.
func (s *session) ok(args ...string) string {
	s.t.Helper()
	out, err := s.run(args...)
	if err != nil {
		s.t.Fatalf("codelib %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

// fails runs a command that must fail and returns its output and error.
func (s *session) fails(args ...string) string {
	s.t.Helper()
	out, err := s.run(args...)
	if err == nil {
		s.t.Fatalf("codelib %s succeeded, want a failure\n%s", strings.Join(args, " "), out)
	}
	return out + err.Error()
}

func (s *session) run(args ...string) (string, error) {
	var out bytes.Buffer
	err := run(context.Background(), append([]string{"-lib", s.lib}, args...), &out)
	s.t.Logf("$ codelib %s\n%s", strings.Join(args, " "), out.String())
	return out.String(), err
}

// edit writes a file in a function's draft, as a person would in an editor.
func (s *session) edit(name, file, content string) {
	s.t.Helper()
	if err := os.WriteFile(filepath.Join(s.lib, name, "draft", file), []byte(content), 0o644); err != nil {
		s.t.Fatal(err)
	}
}

func contains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Errorf("output is missing %q", w)
		}
	}
}

const rhMax = `package main

// Report 100 % for readings a little over 100, and no value over 108 %.
func evaluate(in Value, ctx Context) Value {
	rh := in.Double()
	if rh > 108 {
		return Null()
	}
	if rh > 100 {
		return Double(100)
	}
	return in
}
`

const rhTests = `[
  { "name": "below the limit is unchanged", "input": { "double": 50 }, "want": { "double": 50 } },
  { "name": "clamps at 100", "input": { "double": 104 }, "want": { "double": 100 } },
  { "name": "above 108 is missing", "input": { "double": 108.1 }, "want": null }
]
`

// Create a gallery function from scratch, break it, see the test fail, fix
// it, save, and publish.
func TestWriteByHand(t *testing.T) {
	s := newSession(t)
	s.ok("new", "rh-max")
	contains(t, s.fails("test", "rh-max"), "no tests")

	s.edit("rh-max", "evaluate.go", rhMax)
	s.edit("rh-max", "tests.json", rhTests)
	contains(t, s.ok("test", "rh-max"), "3 passed, 0 failed")
	contains(t, s.ok("save", "rh-max", "-m", "first version"), "saved rh-max revision 1 (3 passed, 0 failed)")

	// Break it: clamp to the wrong value.
	s.edit("rh-max", "evaluate.go", strings.Replace(rhMax, "Double(100)", "Double(108)", 1))
	contains(t, s.fails("test", "rh-max"), "FAIL clamps at 100", "want   100 (DOUBLE)", "got    108 (DOUBLE)")
	contains(t, s.ok("save", "rh-max", "-m", "work in progress"), "saved rh-max revision 2 (2 passed, 1 failed)")
	contains(t, s.fails("publish", "rh-max"), "not published: revision 2 tests: 2 passed, 1 failed")

	// A typo does not compile, and is not saved.
	s.edit("rh-max", "evaluate.go", strings.Replace(rhMax, "return in", "return inn", 1))
	contains(t, s.fails("save", "rh-max"), "does not compile", "line 12: undefined: inn")

	// Fix it, save, and publish.
	s.edit("rh-max", "evaluate.go", rhMax)
	contains(t, s.ok("save", "rh-max", "-m", "fixed"), "saved rh-max revision 3 (3 passed, 0 failed)")
	contains(t, s.ok("publish", "rh-max"), "published rh-max revision 3")

	contains(t, s.ok("list"), "rh-max", "latest 3  published 3")
	show := s.ok("show", "rh-max")
	contains(t, show, "  revision 1", "  revision 2", "* revision 3", "work in progress", "fixed")

	// An earlier passing revision can still be published.
	contains(t, s.ok("publish", "rh-max", "-rev", "1"), "published rh-max revision 1")
}

// generate --accept saves the proposal as a revision with its origin; tests
// --regen writes a test script for it without showing the model the code.
func TestGenerateAccept(t *testing.T) {
	s := newSession(t)
	out := s.ok("generate", "--scripted", "../testdata/scripted/snippet-rating-curve", "--accept")
	contains(t, out, `Proposed function "rating-curve"`, "3 passed, 0 failed", "accepted as rating-curve revision 1 (3 passed, 0 failed)")
	origin, err := os.ReadFile(filepath.Join(s.lib, "rating-curve", "revisions", "1", "origin.json"))
	if err != nil {
		t.Fatal(err)
	}
	contains(t, string(origin), `"kind": "snippet"`, "def discharge(stage, Cr, zero_flow, exponent)")

	out = s.ok("tests", "rating-curve", "--regen", "--scripted", "../testdata/scripted/snippet-rating-curve")
	contains(t, out, "wrote", "tests.go: 4 passed, 0 failed")
	contains(t, s.ok("save", "rating-curve", "-m", "with a test script"), "saved rating-curve revision 2 (7 passed, 0 failed)")
	contains(t, s.ok("publish", "rating-curve"), "published rating-curve revision 2")

	// Answers that are not code cannot be accepted.
	contains(t, s.fails("generate", "--scripted", "../testdata/scripted/prompt-inches", "--accept"),
		"set the field mapping's input unit to inch", "nothing to accept: the proposal is unit_setting")
}

// The library also holds ingest transforms, tested with row cases.
func TestTransformByHand(t *testing.T) {
	s := newSession(t)
	s.ok("new", "drop-sentinel", "-type", "payload_transform")
	src, err := os.ReadFile("../../3-ingest/examples/drop-sentinel/transform.go")
	if err != nil {
		t.Fatal(err)
	}
	tests, err := os.ReadFile("../../3-ingest/examples/drop-sentinel/tests.json")
	if err != nil {
		t.Fatal(err)
	}
	s.edit("drop-sentinel", "transform.go", string(src))
	s.edit("drop-sentinel", "tests.json", string(tests))
	contains(t, s.ok("save", "drop-sentinel"), "saved drop-sentinel revision 1", "0 failed")
	contains(t, s.ok("publish", "drop-sentinel"), "published drop-sentinel revision 1")
}
