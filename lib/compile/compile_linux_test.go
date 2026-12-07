//go:build linux

package compile

import (
	"context"
	"testing"
)

// A normal compile has to succeed under the default address limit. If it
// does not, the default is too low and should be raised; skipping the
// limit would hide that.
func TestAddressLimitAllowsACompile(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	res, err := c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err != nil || !res.OK() {
		t.Fatalf("compile under %d bytes: %v %s", c.AddressLimit, err, summary(res))
	}
}

// A limit too small for TinyGo to start fails the build. The failure is
// returned; the module is not treated as a successful compile.
func TestAddressLimitStopsTinyGo(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	c.AddressLimit = 8 << 20
	res, err := c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err == nil {
		t.Fatalf("compile succeeded under %d bytes: %s", c.AddressLimit, summary(res))
	}
	if res != nil && res.OK() {
		t.Fatal("a limited compile returned wasm")
	}
}
