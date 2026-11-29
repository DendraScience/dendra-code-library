// Host side of the scalar PoC.
//
// evaluate.go and prelude.go are TinyGo-only, same split as poc01-reactor.
// This test builds them with that PoC's command and calls evaluate twice on
// one wazero instance.
//
// The Go wrapper returns five values. TinyGo 0.42 turns that into a pointer
// argument and writes a struct in guest memory. callEvaluate accepts that
// shape, and also the five-result shape, so a compiler that emits the draft
// export still passes.
package main

import (
	"bufio"
	"context"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// fieldTypeDouble is metadata FieldType DOUBLE. The host passes it as typ.
// The other scalar args stay zero: this guest only reads Input.Double.
const fieldTypeDouble = 3

func TestEvaluateTwice(t *testing.T) {
	flags := readFlags(t)
	if _, err := exec.LookPath("tinygo"); err != nil {
		t.Fatalf("tinygo is not on PATH (flags.txt version: %s)", flags.version)
	}

	wasmPath := filepath.Join(t.TempDir(), "evaluate.wasm")
	// Same command as poc01. Only the -o path changes, so this guest cannot
	// grow a second flag set.
	args := retarget(t, flags.command, wasmPath)
	cmd := exec.Command(args[0], args[1:]...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	wasm, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	r := wazero.NewRuntime(ctx)
	defer r.Close(ctx)
	compiled, err := r.CompileModule(ctx, wasm)
	if err != nil {
		t.Fatal(err)
	}
	defer compiled.Close(ctx)

	// An empty start list skips _initialize. flags.txt says whether the guest
	// needs that call. The default config looks for _start, which this module
	// does not export.
	cfg := wazero.NewModuleConfig().WithStartFunctions()
	if flags.initialize {
		cfg = wazero.NewModuleConfig().WithStartFunctions("_initialize")
	}
	mod, err := r.InstantiateModule(ctx, compiled, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer mod.Close(ctx)

	fn := mod.ExportedFunction("evaluate")
	if fn == nil {
		t.Fatal("export evaluate is missing")
	}
	params := fn.Definition().ParamTypes()
	results := fn.Definition().ResultTypes()
	// go test -v prints the type TinyGo actually emitted. Numbers are WASM
	// value types: 127 i32, 126 i64, 124 f64.
	t.Logf("evaluate params=%v results=%v", params, results)

	mem := mod.Memory()
	var buf uint32
	if isPointerReturn(params, results) {
		// The result struct has to live in guest memory, off the TinyGo stack.
		// Grow one page (64KiB) and use the start of that page.
		pages, ok := mem.Grow(1)
		if !ok {
			t.Fatal("grow guest memory")
		}
		buf = pages * 65536
	}

	// 12.5 is a normal value. 0 must come back as a real zero with ok == 1,
	// which is how a stored zero stays distinct from a call that did not run.
	// Both calls use the instance above.
	for _, num := range []float64{12.5, 0} {
		ok, got := callEvaluate(t, ctx, fn, mem, buf, params, results, num)
		if ok != 1 {
			t.Fatalf("evaluate(%v) ok=%d, want 1", num, ok)
		}
		if got != num {
			t.Fatalf("evaluate(%v) = %v", num, got)
		}
	}
}

func callEvaluate(t *testing.T, ctx context.Context, fn api.Function, mem api.Memory, buf uint32, params, results []api.ValueType, num float64) (int32, float64) {
	t.Helper()
	switch {
	case isCandidateReturn(params, results):
		// Draft export: (typ, bits, num, strPtr, strLen, time) ->
		// (ok, outBits, outNum, outPtr, outLen).
		// wazero passes every argument as uint64, so the float is its bits.
		// outNum is result index 2.
		// typ, bits, num, strPtr, strLen, time. bits and the string/time args are unused.
		out, err := fn.Call(ctx, fieldTypeDouble, 0, math.Float64bits(num), 0, 0, 0)
		if err != nil {
			t.Fatal(err)
		}
		return int32(out[0]), math.Float64frombits(out[2])
	case isPointerReturn(params, results):
		// Working shape on TinyGo 0.42. The first argument is a pointer to
		// 32 bytes: ok int32 at 0, outBits int64 at 8, outNum float64 at 16,
		// outPtr uint32 at 24, outLen int32 at 28. Padding sits at 4.
		// Clear it so a missed write cannot reuse the previous call.
		if !mem.Write(buf, make([]byte, 32)) {
			t.Fatal("clear result struct")
		}
		// pointer, typ, bits, num, strPtr, strLen, time.
		if _, err := fn.Call(ctx, uint64(buf), fieldTypeDouble, 0, math.Float64bits(num), 0, 0, 0); err != nil {
			t.Fatal(err)
		}
		ok, okRead := mem.ReadUint32Le(buf)
		got, gotRead := mem.ReadFloat64Le(buf + 16)
		if !okRead || !gotRead {
			t.Fatal("read result struct")
		}
		return int32(ok), got
	default:
		t.Fatalf("evaluate type params=%v results=%v", params, results)
		return 0, 0
	}
}

// isCandidateReturn is the draft export: six params, five results.
func isCandidateReturn(params, results []api.ValueType) bool {
	return slices.Equal(params, []api.ValueType{
		api.ValueTypeI32, api.ValueTypeI64, api.ValueTypeF64, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI64,
	}) && slices.Equal(results, []api.ValueType{
		api.ValueTypeI32, api.ValueTypeI64, api.ValueTypeF64, api.ValueTypeI32, api.ValueTypeI32,
	})
}

// isPointerReturn is TinyGo's lowering: a leading i32 pointer, then the six
// inputs, and no WASM results. See poc02-scalar/RESULT.md.
func isPointerReturn(params, results []api.ValueType) bool {
	return len(results) == 0 && slices.Equal(params, []api.ValueType{
		api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI64, api.ValueTypeF64, api.ValueTypeI32, api.ValueTypeI32, api.ValueTypeI64,
	})
}

type flagFile struct {
	version    string
	command    string
	initialize bool
}

// readFlags loads the compiler command from poc01. Import lines are for the
// reactor test; this file only needs version, command, and initialize.
func readFlags(t *testing.T) flagFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "compile", "flags.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var f flagFile
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "version:"):
			f.version = strings.TrimSpace(strings.TrimPrefix(line, "version:"))
		case strings.HasPrefix(line, "command:"):
			f.command = strings.TrimSpace(strings.TrimPrefix(line, "command:"))
		case strings.HasPrefix(line, "initialize:"):
			switch strings.TrimSpace(strings.TrimPrefix(line, "initialize:")) {
			case "yes":
				f.initialize = true
			case "no":
				f.initialize = false
			default:
				t.Fatalf("initialize must be yes or no, got %q", line)
			}
		case line == "imports:" || strings.Contains(line, "."):
			continue
		case line == "(none)":
			continue
		default:
			t.Fatalf("unknown flags.txt line %q", line)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	if f.version == "" || f.command == "" {
		t.Fatal("flags.txt needs version and command")
	}
	return f
}

// retarget replaces the -o path and leaves every other flag alone.
func retarget(t *testing.T, command, wasmPath string) []string {
	t.Helper()
	fields := strings.Fields(command)
	for i := 0; i < len(fields)-1; i++ {
		if fields[i] == "-o" {
			fields[i+1] = wasmPath
			return fields
		}
	}
	t.Fatalf("command has no -o: %s", command)
	return nil
}
