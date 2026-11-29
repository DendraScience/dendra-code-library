package main

import (
	"context"
	_ "embed"
	"fmt"
	"log"
	"math"
	"os"
	"unicode/utf16"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"
	"github.com/tetratelabs/wazero/imports/assemblyscript"
)

// asWasm compiled using `npm install && npm run build`
//
//go:embed build/release.wasm
var asWasm []byte

// readAssemblyScriptString reads a UTF-16 string created by AssemblyScript.
func readAssemblyScriptString(mem api.Memory, offset uint32) (string, bool) {
	// Length is four bytes before pointer.
	byteCount, ok := mem.ReadUint32Le(offset - 4)
	if !ok || byteCount%2 != 0 {
		return "", false
	}
	buf, ok := mem.Read(offset, byteCount)
	if !ok {
		return "", false
	}
	return decodeUTF16(buf), true
}

func decodeUTF16(b []byte) string {
	u16s := make([]uint16, len(b)/2)

	lb := len(b)
	for i := 0; i < lb; i += 2 {
		u16s[i/2] = uint16(b[i]) + (uint16(b[i+1]) << 8)
	}

	return string(utf16.Decode(u16s))
}

// main shows how to interact with a WebAssembly function that was compiled
// from AssemblyScript
//
// See README.md for a full description.
func main() {
	// Choose the context to use for function calls.
	ctx := context.Background()

	// Create a new WebAssembly Runtime.
	r := wazero.NewRuntime(ctx)
	defer r.Close(ctx) // This closes everything this Runtime created.

	// Create storage for input and output arrays
	inputDoubles := []float64{1.0, 2.5}
	outputDoubles := make([]float64, 10) // Pre-allocate space for outputs

	// Create a host module builder for "env" that includes both AssemblyScript
	// functions and our custom functions
	envBuilder := r.NewHostModuleBuilder("env")

	// Add AssemblyScript functions (abort, trace, seed) to the builder
	assemblyscript.NewFunctionExporter().ExportFunctions(envBuilder)

	// Add our custom functions to the same builder
	envBuilder.NewFunctionBuilder().
		WithFunc(func(ctx context.Context, index uint32) float64 {
			if int(index) < len(inputDoubles) {
				return inputDoubles[index]
			}
			return 0.0
		}).
		WithParameterNames("index").
		Export("getInputDouble")

	envBuilder.NewFunctionBuilder().
		WithFunc(func(ctx context.Context, index uint32, value float64) {
			if int(index) < len(outputDoubles) {
				outputDoubles[index] = value
			}
		}).
		WithParameterNames("index", "value").
		Export("setOutputDouble")

	envBuilder.NewFunctionBuilder().
		WithGoModuleFunction(api.GoModuleFunc(func(ctx context.Context, mod api.Module, stack []uint64) {
			mem := mod.Memory()

			name := uint32(stack[0])
			nameStr, ok := readAssemblyScriptString(mem, name)
			if !ok {
				panic("failed to read name from memory")
			}

			value := 0.0
			switch nameStr {
			case "c":
				value = 17.25
			default:
				panic("unknown attribute name")
			}

			stack[0] = math.Float64bits(value)

		}), []api.ValueType{api.ValueTypeI32}, []api.ValueType{ api.ValueTypeF64 }).WithParameterNames("name").Export("getAttributeDouble")

	envBuilder.NewFunctionBuilder().
		WithFunc(func(ctx context.Context, index uint32) {
		}).
		WithParameterNames("index").
		Export("setOutputNull")

	// Instantiate the env module with all functions
	_, err := envBuilder.Instantiate(ctx)
	if err != nil {
		log.Panicln(err)
	}

	// Instantiate a WebAssembly module that imports the "abort" and "trace"
	// functions defined by assemblyscript.Instantiate and exports functions
	// we'll use in this example.
	mod, err := r.InstantiateWithConfig(ctx, asWasm,
		// Override the default module config that discards stdout and stderr.
		wazero.NewModuleConfig().WithStdout(os.Stdout).WithStderr(os.Stderr))
	if err != nil {
		log.Panicln(err)
	}

	// Get references to WebAssembly functions we'll use in this example.
	// evaluate() uses getInputDouble and setOutputDouble instead of parameters
	add := mod.ExportedFunction("add")

	inputDoubles = []float64{3.0, 4.5}
	_, err = add.Call(ctx)
	if err != nil {
		log.Panicln(err)
	}
	fmt.Printf("Input: %v\n", inputDoubles)
	fmt.Printf("Output[0]: %f\n", outputDoubles[0])

	inputDoubles = []float64{5.0, 6.5}
	_, err = add.Call(ctx)
	if err != nil {
		log.Panicln(err)
	}
	fmt.Printf("Input: %v\n", inputDoubles)
	fmt.Printf("Output[0]: %f\n", outputDoubles[0])

	// helloWorld := mod.ExportedFunction("hello_world")
	// goodbyeWorld := mod.ExportedFunction("goodbye_world")

	// Let's use the argument to this main function in Wasm.
	// numStr := os.Args[1]
	// num, err := strconv.Atoi(numStr)
	// if err != nil {
	// 	log.Panicln(err)
	// }

	// Call hello_world, which returns the input value incremented by 3.
	// While this calls trace(), our configuration didn't enable it.
	// results, err := helloWorld.Call(ctx, uint64(num))
	// if err != nil {
	// 	log.Panicln(err)
	// }
	// fmt.Printf("hello_world returned: %v", results[0])

	// Call goodbye_world, which aborts with an error.
	// assemblyscript.Instantiate was configured above to abort to stderr.
	// if _, err = goodbyeWorld.Call(ctx); err == nil {
	// 	log.Panicln("goodbye_world did not fail")
	// }
}
