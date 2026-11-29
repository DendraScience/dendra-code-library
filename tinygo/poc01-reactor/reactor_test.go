// Host side of the reactor PoC.
//
// guest.go is compiled by TinyGo, not by go test. The //go:build tinygo tag
// keeps it out of this binary. The test runs the command in
// ../compile/flags.txt, loads the wasm with wazero, and calls evaluate.
package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
)

// reactorValue is the constant guest.go returns.
const reactorValue = 7

func TestEvaluate(t *testing.T) {
	flags := readFlags(t)
	tinygo, err := exec.LookPath("tinygo")
	if err != nil {
		t.Fatalf("tinygo is not on PATH (flags.txt version: %s)", flags.version)
	}
	// flags.txt records the toolchain that produced the import list. A newer
	// tinygo can change that list without a flag change, so the strings must match.
	verOut, err := exec.Command(tinygo, "version").CombinedOutput()
	if err != nil {
		t.Fatalf("tinygo version: %v\n%s", err, verOut)
	}
	if got := strings.TrimSpace(string(verOut)); got != flags.version {
		t.Fatalf("tinygo version %q, flags.txt has %q", got, flags.version)
	}

	// -o in flags.txt is a placeholder. Write the wasm under TempDir.
	wasmPath := filepath.Join(t.TempDir(), "evaluate.wasm")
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

	// This guest calls no host function, so the import list is empty.
	// wasi_snapshot_preview1 would show up here if the freestanding target missed.
	gotImports := importNames(compiled)
	if !slices.Equal(gotImports, flags.imports) {
		t.Fatalf("imports %v, flags.txt %v", gotImports, flags.imports)
	}
	if len(compiled.ImportedMemories()) != 0 {
		t.Fatalf("imported memories: %d", len(compiled.ImportedMemories()))
	}

	// An empty start list skips _initialize. flags.txt says whether this
	// module needs that call before evaluate. The default config looks for
	// _start, which a reactor does not export.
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
	// One i32 result, no params. poc02 is where multiple Go results change this shape.
	def := fn.Definition()
	if len(def.ParamTypes()) != 0 || !slices.Equal(def.ResultTypes(), []api.ValueType{api.ValueTypeI32}) {
		t.Fatalf("evaluate signature params=%v results=%v", def.ParamTypes(), def.ResultTypes())
	}
	results, err := fn.Call(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || int32(results[0]) != reactorValue {
		t.Fatalf("evaluate returned %v, want %d", results, reactorValue)
	}
}

type flagFile struct {
	version    string
	command    string
	initialize bool
	imports    []string
}

// readFlags loads the one compiler command shared by later PoCs.
func readFlags(t *testing.T) flagFile {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "compile", "flags.txt"))
	if err != nil {
		t.Fatal(err)
	}
	var f flagFile
	inImports := false
	sc := bufio.NewScanner(strings.NewReader(string(b)))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if inImports {
			if line != "(none)" {
				f.imports = append(f.imports, line)
			}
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
		case line == "imports:":
			inImports = true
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
	slices.Sort(f.imports)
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

func importNames(compiled wazero.CompiledModule) []string {
	var names []string
	for _, f := range compiled.ImportedFunctions() {
		module, name, _ := f.Import()
		names = append(names, module+"."+name)
	}
	slices.Sort(names)
	return names
}
