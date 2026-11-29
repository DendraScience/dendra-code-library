// Demo 3: room for ingest transforms.
package ingest_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/cases"
	"github.com/dendrascience/dendra-code-library/lib/compile"
	"github.com/dendrascience/dendra-code-library/lib/contract"
	"github.com/dendrascience/dendra-code-library/lib/host"
	"github.com/dendrascience/dendra-code-library/lib/kit"
)

// 3.1: a module loaded under the wrong profile fails with a clear message.
// Example: a record function attached to an integration.
func TestWrongProfileIsRefused(t *testing.T) {
	k := kit.New(t)
	con, r, err := k.Compiler.CompileDir(k.Ctx, "../2-authoring/gallery/rh-max")
	if err != nil || !r.OK() {
		t.Fatalf("%v %s", err, r.Summary())
	}
	asTransform := contract.Contract{Type: "payload_transform"}
	_, err = k.Host.Load(k.Ctx, r.WASM, asTransform)
	var pe *host.ProfileError
	if !errors.As(err, &pe) || pe.Got != abi.ProfileRecordEvaluate {
		t.Fatalf("loading a record function as a transform: %v", err)
	}
	t.Logf("%v", err)

	// The other way round: a transform attached as a datastream function.
	_, tr, err := k.Compiler.CompileDir(k.Ctx, "examples/rename-field")
	if err != nil || !tr.OK() {
		t.Fatalf("%v %s", err, tr.Summary())
	}
	_, err = k.Host.Load(k.Ctx, tr.WASM, con)
	if err == nil {
		t.Fatal("a transform loaded as record_evaluate")
	}
	t.Logf("%v", err)
}

// A module built before dendra_profile existed is refused with a message
// that says what to do.
func TestModuleWithoutProfile(t *testing.T) {
	k := kit.New(t)
	dir := "../../tinygo/poc03-missing"
	out := filepath.Join(t.TempDir(), "old.wasm")
	args := append([]string{"build", "-o", out}, compile.Flags...)
	cmd := exec.Command(k.Compiler.TinyGo, append(args, ".")...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build poc03: %v\n%s", err, b)
	}
	wasm, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	_, err = k.Host.Load(k.Ctx, wasm, contract.Contract{Type: "record_evaluate", OutputType: "DOUBLE"})
	if err == nil || !strings.Contains(err.Error(), "dendra_profile") {
		t.Fatalf("old module: %v", err)
	}
	t.Logf("%v", err)
}

// A table never stores Invalid(), so a transform that writes one into a row
// stops with a reason instead of the field quietly becoming Null().
func TestTransformCannotStoreInvalid(t *testing.T) {
	k := kit.New(t)
	con := contract.Contract{Type: "payload_transform"}
	src := `package main

func transform(in Row, ctx Context) (Row, bool) {
	if in.Get("T").Double() == -7999 {
		in.Set("T", Invalid())
	}
	return in, true
}
`
	r, err := k.Compiler.Compile(k.Ctx, con, []byte(src))
	if err != nil || !r.OK() {
		t.Fatalf("%v %s", err, r.Summary())
	}
	tr, err := k.Load(t, r.WASM, con).NewTransform(k.Ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	_, _, err = tr.Run(host.Row{{Name: "T", Value: abi.Double(-7999)}}, 0)
	if err == nil || !strings.Contains(err.Error(), "a table can't store it") {
		t.Fatalf("got %v, want the transform to stop because a table can't store Invalid()", err)
	}
	t.Logf("%v", err)
	_, _, err = tr.Run(host.Row{{Name: "T", Value: abi.Invalid()}}, 0)
	if err == nil || !strings.Contains(err.Error(), "never carries a special value") {
		t.Fatalf("got %v, want an inbound Invalid() refused", err)
	}
}

// 3.2: three strawman transforms, through the same compile step, host, and
// test runner as record functions.
func TestTransforms(t *testing.T) {
	k := kit.New(t)
	for _, name := range []string{"rename-field", "drop-sentinel", "dew-point"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("examples", name)
			m := k.LoadDir(t, dir)
			cs, err := cases.ReadRows(filepath.Join(dir, "tests.json"))
			if err != nil {
				t.Fatal(err)
			}
			rep, err := cases.RunRows(k.Ctx, m, cs)
			if err != nil {
				t.Fatal(err)
			}
			if !rep.Passed() {
				t.Fatalf("\n%s", rep.Text())
			}
			t.Logf("%s", strings.SplitN(rep.Text(), "\n", 2)[0])
		})
	}
}
