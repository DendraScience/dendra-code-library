package host

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/contract"
)

func TestContextCancelStopsLoop(t *testing.T) {
	ctx := context.Background()
	h, err := New(ctx, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(context.Background()) })

	// otherRT closes a guest when the context is cancelled. recordRT does
	// not: a record function is not allowed to loop, and this test must
	// not start an infinite loop on that runtime.
	compiled, err := h.otherRT.CompileModule(ctx, loopModule())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = compiled.Close(ctx) })
	mod, err := h.otherRT.InstantiateModule(ctx, compiled, wazero.NewModuleConfig().WithName("loop"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = mod.Close(ctx) })

	callCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := mod.ExportedFunction("loop").Call(callCtx)
		done <- err
	}()
	time.Sleep(20 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the loop did not stop after the context was cancelled")
	}
}

func TestLoadRefusesMemoryAboveMaximum(t *testing.T) {
	ctx := context.Background()
	h, err := New(ctx, Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = h.Close(ctx) })
	con, err := contract.Parse([]byte(`{"type":"record_evaluate","output_type":"DOUBLE"}`))
	if err != nil {
		t.Fatal(err)
	}

	_, err = h.Load(ctx, memoryModule(abi.MaxMemoryPages+1, true), con)
	if err == nil || !strings.Contains(err.Error(), "the limit is 256") {
		t.Fatalf("err = %v", err)
	}

	_, err = h.Load(ctx, memoryModule(0, false), con)
	if err == nil || !strings.Contains(err.Error(), "no maximum") {
		t.Fatalf("missing maximum: %v", err)
	}

	_, err = h.Load(ctx, memoryModule(abi.MaxMemoryPages, true), con)
	if err != nil && (strings.Contains(err.Error(), "the limit is") || strings.Contains(err.Error(), "no maximum")) {
		t.Fatalf("a module at the limit was refused for its memory: %v", err)
	}
}

// loopModule exports loop, which branches to itself and never returns.
func loopModule() []byte {
	var buf []byte
	buf = append(buf, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	buf = append(buf, wasmSection(1, []byte{1, 0x60, 0, 0})...)
	buf = append(buf, wasmSection(3, []byte{1, 0})...)
	exp := append(wasmVecName("loop"), 0x00, 0x00)
	buf = append(buf, wasmSection(7, append([]byte{1}, exp...))...)
	// no locals, loop, br 0, end, end
	body := []byte{0x00, 0x03, 0x40, 0x0c, 0x00, 0x0b, 0x0b}
	code := append([]byte{1}, wasmLEB(uint32(len(body)))...)
	code = append(code, body...)
	buf = append(buf, wasmSection(10, code)...)
	return buf
}

// memoryModule is a module with one exported memory. hasMax false omits the
// maximum. It is not a record_evaluate module; Load should get past the
// memory check and then fail the profile check when the maximum is allowed.
func memoryModule(max uint32, hasMax bool) []byte {
	var buf []byte
	buf = append(buf, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	mem := []byte{1}
	if hasMax {
		mem = append(mem, 0x01)
		mem = append(mem, wasmLEB(1)...)
		mem = append(mem, wasmLEB(max)...)
	} else {
		mem = append(mem, 0x00, 1)
	}
	buf = append(buf, wasmSection(5, mem)...)
	exp := append(wasmVecName("memory"), 0x02, 0x00)
	buf = append(buf, wasmSection(7, append([]byte{1}, exp...))...)
	return buf
}

func wasmSection(id byte, body []byte) []byte {
	out := []byte{id}
	out = append(out, wasmLEB(uint32(len(body)))...)
	return append(out, body...)
}

func wasmVecName(s string) []byte {
	return append(wasmLEB(uint32(len(s))), []byte(s)...)
}

func wasmLEB(n uint32) []byte {
	var b []byte
	for {
		c := byte(n & 0x7f)
		n >>= 7
		if n != 0 {
			c |= 0x80
		}
		b = append(b, c)
		if n == 0 {
			return b
		}
	}
}
