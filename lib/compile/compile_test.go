package compile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/contract"
)

const evalSource = "package main\n\nfunc evaluate(in Value, ctx Context) Value {\n\treturn in\n}\n"

func recordContract() contract.Contract {
	return contract.Contract{Type: "record_evaluate", OutputType: "DOUBLE"}
}

func TestCompiledModulePinsMemory(t *testing.T) {
	c, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c.Slots = 1
	res, err := c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err != nil || !res.OK() {
		t.Fatalf("%v %s", err, res.Summary())
	}
	if max := memoryPages(t, res.WASM); max != abi.MaxMemoryPages {
		t.Fatalf("memory maximum is %d pages; the linker pin is %d", max, abi.MaxMemoryPages)
	}

	// The slot is held. A repeat is a cache hit and does not wait for it.
	if err := c.acquire(context.Background()); err != nil {
		t.Fatal(err)
	}
	defer c.release()
	again, err := c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err != nil || !again.Cached || !again.OK() {
		t.Fatalf("cache hit: %v cached=%v %s", err, again != nil && again.Cached, summary(again))
	}
}

func TestSourceAndWasmCaps(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	c.MaxSource = 8
	res, err := c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err != nil {
		t.Fatal(err)
	}
	if res.OK() || !strings.Contains(res.Summary(), "the limit is 8") {
		t.Fatalf("source cap: %s", res.Summary())
	}

	c.MaxSource = MaxSource
	c.MaxWASM = 32
	res, err = c.Compile(context.Background(), recordContract(), []byte(evalSource))
	if err != nil {
		t.Fatal(err)
	}
	if res.OK() || len(res.WASM) != 0 || !strings.Contains(res.Summary(), "the limit is 32") {
		t.Fatalf("wasm cap: wasm %d bytes, %s", len(res.WASM), res.Summary())
	}
}

func TestSlotWait(t *testing.T) {
	c, err := New("")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	hold := filepath.Join(dir, "held")
	script := filepath.Join(dir, "tinygo")
	body := "#!/bin/sh\ntouch " + hold + "\nsleep 5\nexit 1\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	c.TinyGo = script
	c.Slots = 1
	c.SlotWait = 50 * time.Millisecond

	done := make(chan error, 1)
	go func() {
		_, err := c.Compile(context.Background(), recordContract(), []byte(evalSource))
		done <- err
	}()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, err := os.Stat(hold); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first compile did not start")
		}
		time.Sleep(5 * time.Millisecond)
	}
	_, err = c.Compile(context.Background(), recordContract(), []byte(evalSource+"\n"))
	if err != ErrBusy {
		t.Fatalf("second compile: %v", err)
	}
	<-done
}

func TestInspectModule(t *testing.T) {
	ctx := context.Background()
	if d, bad := inspectModule(ctx, craftModule(craft{max: 16, hasMax: true}), abi.ProfileRecordEvaluate); bad {
		t.Fatalf("a module within the limit was refused: %s", d.Message)
	}
	cases := []struct {
		name string
		m    craft
		want string
	}{
		{"extra import", craft{max: 16, hasMax: true, extraImport: true}, "only env.log"},
		{"no maximum", craft{hasMax: false}, "no maximum"},
		{"maximum too high", craft{max: abi.MaxMemoryPages + 1, hasMax: true}, "the limit is 256"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			d, bad := inspectModule(ctx, craftModule(tc.m), abi.ProfileRecordEvaluate)
			if !bad || !strings.Contains(d.Message, tc.want) {
				t.Fatalf("got bad=%v %q, want %q", bad, d.Message, tc.want)
			}
		})
	}
}

func memoryPages(t *testing.T, wasm []byte) uint32 {
	t.Helper()
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	t.Cleanup(func() { rt.Close(ctx) })
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { compiled.Close(ctx) })
	mem, ok := compiled.ExportedMemories()["memory"]
	if !ok {
		t.Fatal("no exported memory")
	}
	max, limited := mem.Max()
	if !limited {
		t.Fatal("memory has no maximum")
	}
	return max
}

func summary(r *Result) string {
	if r == nil {
		return ""
	}
	return r.Summary()
}

// craft is a valid module with env.log, the record_evaluate identity
// exports, and one memory. The fields are the ways that module can be wrong.
type craft struct {
	extraImport bool
	hasMax      bool
	max         uint32
}

func craftModule(c craft) []byte {
	var buf []byte
	buf = append(buf, 0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00)
	buf = append(buf, section(1, []byte{
		2,
		0x60, 2, 0x7f, 0x7f, 0,
		0x60, 0, 1, 0x7f,
	})...)

	nImp := 1
	imp := append(append(vecName("env"), vecName("log")...), 0x00, 0x00)
	if c.extraImport {
		nImp++
		imp = append(imp, vecName("env")...)
		imp = append(imp, vecName("other")...)
		imp = append(imp, 0x00, 0x00)
	}
	buf = append(buf, section(2, append(leb(uint32(nImp)), imp...))...)
	buf = append(buf, section(3, []byte{3, 1, 1, 1})...)

	mem := []byte{1}
	if c.hasMax {
		mem = append(mem, 0x01)
		mem = append(mem, leb(2)...)
		mem = append(mem, leb(c.max)...)
	} else {
		mem = append(mem, 0x00, 2)
	}
	buf = append(buf, section(5, mem)...)

	base := uint32(nImp)
	var exp []byte
	exp = append(exp, 4)
	for i, name := range []string{"dendra_abi", "dendra_profile", "evaluate"} {
		exp = append(exp, vecName(name)...)
		exp = append(exp, 0x00)
		exp = append(exp, leb(base+uint32(i))...)
	}
	exp = append(exp, vecName("memory")...)
	exp = append(exp, 0x02, 0x00)
	buf = append(buf, section(7, exp)...)

	body := []byte{0x04, 0x00, 0x41, 0x00, 0x0b}
	code := []byte{3}
	code = append(code, body...)
	code = append(code, body...)
	code = append(code, body...)
	buf = append(buf, section(10, code)...)
	return buf
}

func section(id byte, body []byte) []byte {
	out := []byte{id}
	out = append(out, leb(uint32(len(body)))...)
	return append(out, body...)
}

func vecName(s string) []byte {
	return append(leb(uint32(len(s))), []byte(s)...)
}

func leb(n uint32) []byte {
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
