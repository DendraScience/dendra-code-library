//go:build !tinygo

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

const (
	fieldTypeDouble int32 = 3

	inHeaderSize  = 32
	outHeaderSize = 24

	offType = 0
	offNum  = 16

	offOutNum = 8

	wantAttrLen int32 = 0
)

// guest is one wazero instance. Pointers are cached after instantiate.
// The host does not grow guest memory.
type guest struct {
	ctx  context.Context
	rt   wazero.Runtime
	mod  api.Module
	mem  api.Memory
	eval api.Function

	in      uint32
	out     uint32
	attrLen int32
}

func (g *guest) close() {
	_ = g.mod.Close(g.ctx)
	_ = g.rt.Close(g.ctx)
}

func buildGuest(t *testing.T, dir string) *guest {
	t.Helper()
	flags := readFlags(t)
	if _, err := exec.LookPath("tinygo"); err != nil {
		t.Fatalf("tinygo is not on PATH (flags.txt version: %s)", flags.version)
	}
	wasmPath := filepath.Join(t.TempDir(), "evaluate.wasm")
	args := retarget(t, flags.command, wasmPath)
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	wasm, err := os.ReadFile(wasmPath)
	if err != nil {
		t.Fatal(err)
	}
	return instantiate(t, wasm, flags.initialize)
}

func instantiate(t *testing.T, wasm []byte, initialize bool) *guest {
	t.Helper()
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	compiled, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		_ = rt.Close(ctx)
		t.Fatal(err)
	}
	gotImports := importNames(compiled)
	for _, name := range gotImports {
		if strings.HasPrefix(name, "wasi_snapshot_preview1.") {
			_ = compiled.Close(ctx)
			_ = rt.Close(ctx)
			t.Fatalf("wasi import %s; stop, do not stub", name)
		}
	}
	if len(gotImports) != 0 {
		_ = compiled.Close(ctx)
		_ = rt.Close(ctx)
		t.Fatalf("imports %v, want none", gotImports)
	}

	cfg := wazero.NewModuleConfig().WithStartFunctions()
	if initialize {
		cfg = wazero.NewModuleConfig().WithStartFunctions("_initialize")
	}
	mod, err := rt.InstantiateModule(ctx, compiled, cfg)
	if err != nil {
		_ = compiled.Close(ctx)
		_ = rt.Close(ctx)
		t.Fatal(err)
	}
	_ = compiled.Close(ctx)

	g := &guest{ctx: ctx, rt: rt, mod: mod, mem: mod.Memory()}
	if g.mem == nil {
		g.close()
		t.Fatal("guest memory is missing")
	}
	eval := requireI32(t, g, "evaluate")
	abi := requireI32(t, g, "dendra_abi")
	inFn := requireI32(t, g, "dendra_in")
	inStrFn := requireI32(t, g, "dendra_in_str")
	outFn := requireI32(t, g, "dendra_out")
	outStrFn := requireI32(t, g, "dendra_out_str")
	attrFn := requireI32(t, g, "dendra_attr")
	attrLenFn := requireI32(t, g, "dendra_attr_len")
	attrStrFn := requireI32(t, g, "dendra_attr_str")

	params := eval.Definition().ParamTypes()
	results := eval.Definition().ResultTypes()
	t.Logf("evaluate params=%v results=%v", params, results)

	ver, err := abi.Call(ctx)
	if err != nil {
		g.close()
		t.Fatal(err)
	}
	if uint32(ver[0]) != 1 {
		g.close()
		t.Fatalf("dendra_abi %d, want 1", uint32(ver[0]))
	}

	g.eval = eval
	g.in = mustPtr(t, g, inFn)
	inStr := mustPtr(t, g, inStrFn)
	g.out = mustPtr(t, g, outFn)
	outStr := mustPtr(t, g, outStrFn)
	attr := mustPtr(t, g, attrFn)
	g.attrLen = int32(uint32(mustPtr(t, g, attrLenFn)))
	attrStr := mustPtr(t, g, attrStrFn)
	if g.attrLen != wantAttrLen {
		g.close()
		t.Fatalf("dendra_attr_len %d, want %d", g.attrLen, wantAttrLen)
	}
	seen := map[uint32]string{}
	for _, p := range []struct {
		name string
		ptr  uint32
	}{
		{"dendra_in", g.in},
		{"dendra_in_str", inStr},
		{"dendra_out", g.out},
		{"dendra_out_str", outStr},
		{"dendra_attr", attr},
		{"dendra_attr_str", attrStr},
	} {
		if prev, ok := seen[p.ptr]; ok {
			g.close()
			t.Fatalf("%s and %s share pointer %#x", p.name, prev, p.ptr)
		}
		seen[p.ptr] = p.name
	}
	return g
}

// callDouble writes one double header, calls evaluate, and applies the host
// empty policy. ok == 0 leaves the slot empty. ok == 1 with NaN or ±Inf does
// too: the flag is ignored and the float is not stored.
func (g *guest) callDouble(t *testing.T, num float64) (ok int32, value float64, empty bool) {
	t.Helper()
	if !g.mem.Write(g.in, make([]byte, inHeaderSize)) {
		t.Fatal("clear input header")
	}
	if !g.mem.WriteUint32Le(g.in+offType, uint32(fieldTypeDouble)) {
		t.Fatal("write type")
	}
	if !g.mem.WriteFloat64Le(g.in+offNum, num) {
		t.Fatal("write num")
	}
	if !g.mem.Write(g.out, make([]byte, outHeaderSize)) {
		t.Fatal("clear output header")
	}
	out, err := g.eval.Call(g.ctx)
	if err != nil {
		t.Fatal(err)
	}
	ok = int32(uint32(out[0]))
	if ok == 0 {
		return 0, 0, true
	}
	if ok != 1 {
		t.Fatalf("evaluate result %d", ok)
	}
	value, rok := g.mem.ReadFloat64Le(g.out + offOutNum)
	if !rok {
		t.Fatal("read num")
	}
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return ok, 0, true
	}
	return ok, value, false
}

func requireI32(t *testing.T, g *guest, name string) api.Function {
	t.Helper()
	fn := g.mod.ExportedFunction(name)
	if fn == nil {
		g.close()
		t.Fatalf("export %s is missing", name)
	}
	def := fn.Definition()
	if len(def.ParamTypes()) != 0 || !slices.Equal(def.ResultTypes(), []api.ValueType{api.ValueTypeI32}) {
		params := def.ParamTypes()
		results := def.ResultTypes()
		g.close()
		t.Fatalf("%s params=%v results=%v, want () -> i32", name, params, results)
	}
	return fn
}

func mustPtr(t *testing.T, g *guest, fn api.Function) uint32 {
	t.Helper()
	out, err := fn.Call(g.ctx)
	if err != nil {
		g.close()
		t.Fatal(err)
	}
	return uint32(out[0])
}

func importNames(compiled wazero.CompiledModule) []string {
	var names []string
	for _, f := range compiled.ImportedFunctions() {
		module, name, _ := f.Import()
		names = append(names, module+"."+name)
	}
	slices.Sort(names)
	return names
}

type flagFile struct {
	version    string
	command    string
	initialize bool
}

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
		case line == "imports:" || strings.Contains(line, ".") || line == "(none)":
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
