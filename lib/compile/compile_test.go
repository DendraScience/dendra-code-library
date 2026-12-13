package compile

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"

	"github.com/dendrascience/dendra-code-library/lib/abi"
	"github.com/dendrascience/dendra-code-library/lib/check"
	"github.com/dendrascience/dendra-code-library/lib/contract"
)

func TestRecordProfileName(t *testing.T) {
	if abi.ProfileRecordEvaluate.String() != check.ProfileRecord {
		t.Fatalf("abi profile is %q; the checker uses %q", abi.ProfileRecordEvaluate, check.ProfileRecord)
	}
}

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
	if err := c.acquire(context.Background(), c.SlotWait); err != nil {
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

// A Compiler built without New leaves the limit fields at zero. Compile
// fills those defaults per call. Writing them onto the shared Compiler
// races, which go test -race reports.
func TestConcurrentDefaultLimits(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "tinygo")
	if err := os.WriteFile(script, []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	c := &Compiler{TinyGo: script, Version: "race"}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = c.Compile(context.Background(), recordContract(), []byte(evalSource))
		}()
	}
	wg.Wait()
}

// The embedded target is TinyGo's wasm-unknown target plus the memory pin.
// A TinyGo upgrade that changes the upstream file fails here. Re-copy the
// file and add the flag back. Do not loosen the comparison.
func TestWasmTargetMatchesTinyGo(t *testing.T) {
	bin, err := exec.LookPath("tinygo")
	if err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(bin, "env", "TINYGOROOT").Output()
	if err != nil {
		t.Fatalf("tinygo env TINYGOROOT: %v", err)
	}
	root := strings.TrimSpace(string(out))
	upstream, err := os.ReadFile(filepath.Join(root, "targets", "wasm-unknown.json"))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(upstream, &got); err != nil {
		t.Fatal(err)
	}
	pages := uint64(abi.MaxMemoryPages) * 65536
	flag := fmt.Sprintf("--max-memory=%d", pages)
	flags, ok := got["ldflags"].([]any)
	if !ok {
		t.Fatal("upstream target has no ldflags")
	}
	got["ldflags"] = append(flags, flag)

	var want map[string]any
	if err := json.Unmarshal(wasmTarget, &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("embedded target drifted from %s plus %s", filepath.Join(root, "targets", "wasm-unknown.json"), flag)
	}
	found := false
	embedded, ok := want["ldflags"].([]any)
	if !ok {
		t.Fatal("embedded target has no ldflags")
	}
	for _, f := range embedded {
		s, _ := f.(string)
		if !strings.HasPrefix(s, "--max-memory=") {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimPrefix(s, "--max-memory="), 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		if n != pages {
			t.Fatalf("--max-memory=%d; abi.MaxMemoryPages is %d pages (%d bytes)", n, abi.MaxMemoryPages, pages)
		}
		found = true
	}
	if !found {
		t.Fatal("embedded target has no --max-memory flag")
	}
}

// Two stores of one key used to share <key>.tmp. Each store gets its own
// temp file, and the cache dir ends with one wasm and no temp.
func TestStoreCollision(t *testing.T) {
	dir := t.TempDir()
	c := &Compiler{CacheDir: dir}
	key := "abc123"
	wasm := []byte("wasm-bytes")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.store(key, wasm)
		}()
	}
	wg.Wait()
	got, err := os.ReadFile(filepath.Join(dir, key+".wasm"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, wasm) {
		t.Fatalf("cached %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("cache entries: %s", strings.Join(names, ", "))
	}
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
