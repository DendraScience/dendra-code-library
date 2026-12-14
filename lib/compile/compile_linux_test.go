//go:build linux

package compile

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dendrascience/dendra-code-library/lib/contract"
)

// A normal compile has to succeed under the default data limit. If it
// does not, the default is too low and should be raised; skipping the
// limit would hide that.
func TestDataLimitAllowsACompile(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err != nil || !res.OK() {
		t.Fatalf("compile under %d bytes: %v %s", c.DataLimit, err, summary(res))
	}
}

func TestCheckDataLimit(t *testing.T) {
	if err := CheckDataLimit(); err != nil {
		t.Fatalf("this kernel does not enforce RLIMIT_DATA: %v", err)
	}
	dir := t.TempDir()
	for _, tc := range []struct {
		value string
		ok    bool
	}{{"N\n", true}, {"0\n", true}, {"Y\n", false}, {"1\n", false}, {"?\n", false}} {
		path := filepath.Join(dir, "param")
		if err := os.WriteFile(path, []byte(tc.value), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := checkDataLimit(path); (err == nil) != tc.ok {
			t.Errorf("%q: got %v, want ok=%v", tc.value, err, tc.ok)
		}
	}
	if err := checkDataLimit(filepath.Join(dir, "absent")); err == nil {
		t.Error("a missing parameter file was accepted")
	}
}

// A limit too small for TinyGo to start fails the build. The failure is
// returned; the module is not treated as a successful compile.
func TestDataLimitStopsTinyGo(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	c.DataLimit = 8 << 20
	res, err := c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err == nil {
		t.Fatalf("compile succeeded under %d bytes: %s", c.DataLimit, summary(res))
	}
	if res != nil && res.OK() {
		t.Fatal("a limited compile returned wasm")
	}
}

// bombSource asks the compiler for a 512 MiB constant. Without a limit,
// TinyGo grows until the kernel kills it, which in a container takes the
// whole server with it. It is a payload_transform: the record_evaluate
// source check refuses the array before TinyGo runs.
const bombSource = `package main

var big = [1 << 26]float64{1}

func transform(in Row, ctx Context) (Row, bool) {
	return in, big[0] == 1
}
`

// The default limit stops a compile-time memory bomb in the TinyGo child,
// before it exhausts the container. That comes back as a diagnostic naming
// the limit, not as a server error, and it is not cached. A timeout would
// mean the limit did not stop it.
func TestDataLimitStopsABomb(t *testing.T) {
	dir := t.TempDir()
	c, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Compile(context.Background(), contract.Contract{Type: "payload_transform"}, []byte(bombSource))
	if err != nil {
		t.Fatalf("the bomb returned an error instead of a diagnostic under %d bytes: %v", c.DataLimit, err)
	}
	if res == nil || res.OK() || res.Cached || len(res.WASM) != 0 {
		t.Fatalf("the bomb returned a module: %s", summary(res))
	}
	want := fmt.Sprintf("the function needs more memory to compile than the limit allows (%d MiB)", c.DataLimit>>20)
	if !strings.Contains(res.Summary(), want) {
		t.Fatalf("diagnostic: %s", res.Summary())
	}
	if strings.Contains(res.Summary(), "timed out") {
		t.Fatalf("the bomb ran until the timeout instead of hitting the limit: %s", res.Summary())
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("a data-limit failure was cached: %d files", len(entries))
	}
}
