# dendra-code-library

[dendra-code-library](https://github.com/dendrascience/dendra-code-library) is the Go library [Dendra](https://dendra.science) uses to compile and run small user-written functions. A function is written in Go, compiled with TinyGo into a WebAssembly (WASM) module, and run inside Go with [wazero](https://wazero.io), once per data value.

The library checks the source, compiles it, and runs it. It returns values, error messages, and test results. It does not store functions, decide who may publish them, or serve network traffic; the Dendra API does those things. The full design is in [dendra-api-services/docs/code-library](https://github.com/dendrascience/dendra-api-services/tree/main/docs/code-library).

The core packages import only the Go standard library, so they can also be compiled for the browser (the same approach as [dendra-search](https://github.com/dendrascience/dendra-search)). This module does not use protobuf. The API converts between its protobuf messages and this library's types in `lib/go/codeproto` in [dendra-api-services](https://github.com/dendrascience/dendra-api-services).

## How it fits into Dendra

Dendra stores environmental time series: readings from sensors at field stations. Each measured series is called a datastream. A user can attach a function to a datastream to change its values as they are read. For example, a rating curve turns a stream's water level into a flow rate.

Users write these functions in Dendra's web app. Three parts of Dendra use this library:

| Where | Package | What it does there |
| --- | --- | --- |
| The web app, in the browser | `lib/check`, compiled to WASM | Shows type errors, completions, and hover help while the user types, without calling a server. |
| The code server (`dendra-api-services/packages/go/code`) | `lib/compile` | A small internal service. It is the only place TinyGo runs. It receives a function's source and returns either a WASM module or error messages. |
| The API (`dendra-api-services/packages/go/api`) | `lib/host`, `lib/cases` | Saves each published version of a function, including its WASM. Runs the WASM when someone reads the datastream, and when the function's tests run. |

```mermaid
flowchart LR
  editor["Web app editor<br/>lib/check in the browser"] -->|save| api[API]
  api -->|source| cs["Code server<br/>lib/compile runs TinyGo"]
  cs -->|WASM module| api
  api -->|saved version with its WASM| db[(Database)]
  db --> query["API reading data<br/>lib/host with wazero"]
  query -->|one call per value| out[transformed values]
```

The code server is only needed to save and compile a function. Reading data does not use it: the API loads the saved WASM and runs it itself. If the code server is down, users cannot save functions, but charts and downloads keep working.

### Terms

- **TinyGo** is a Go compiler for small targets such as microcontrollers and WASM. The standard Go compiler can also produce WASM, but every module would include several megabytes of Go runtime. TinyGo's modules for these functions are 7–17 KB. We use TinyGo 0.43.0 and its `wasm-unknown` target, which assumes no operating system.
- **LLVM** is the compiler toolkit TinyGo uses to generate code. Most of a compile's memory and CPU time is spent in LLVM.
- **WASM (WebAssembly)** is a compact bytecode format designed to run in a sandbox. A WASM module can only read and write its own block of memory, and it can only call functions the program running it explicitly provides.
- **WASI** (the WebAssembly System Interface) is a standard set of functions that give a module access to files, clocks, and environment variables. We do not provide it, so a function has none of that access.
- **wazero** is a WASM runtime written in pure Go, so it needs no C compiler (cgo). The API uses it to run functions inside its own process.
- **Host** and **guest**: the host is the Go program that loads and calls a WASM module (here, `lib/host`). The guest is the module.
- **Contract** describes what a function takes and returns: the input and output types, their units, and any attributes. Attributes are named constants set on each datastream, such as the coefficients of a rating curve. In this repo a contract is a `contract.json` file.
- **Profile** is the kind of function. `record_evaluate` takes one value and returns one value, and it is the only profile Dendra uses so far. The demos also use `payload_transform` and `test_harness`. `datapoint_evaluate` is reserved for later.
- **Prelude** is Go code that the library generates from the contract and compiles together with the user's file. It defines the types the user works with (`Value`, `Context`) and the functions WASM needs to talk to the host. Because of the prelude, the user only writes `func evaluate(in Value, ctx Context) Value`.
- **Trap** is a runtime error inside a WASM module, such as a panic. It stops that one call. The host keeps running.
- **Compile slot**: the compiler runs at most a fixed number of TinyGo processes at once. Each running compile holds one slot. A request for a module that is already in the compile cache does not need a slot.
- **Gallery** is the set of eight example functions in `demos/2-authoring/gallery`. The tests and measurements below use them as realistic input.

### What happens to a function, step by step

1. `contract.Check` checks that the contract is valid.
2. `prelude.Render` generates the prelude for that contract.
3. `check.CheckSource` applies the source rules described under [Security](#security). `check.Check` then type-checks the user's file together with the prelude. The browser runs the same two checks, so the editor and the server always report the same errors.
4. `compile.Compile` first looks in its cache. The cache key is a SHA-256 hash of everything that affects the output: the TinyGo version, the compiler flags, the target file, the prelude, and the user's source. On a cache miss, it waits for a compile slot, writes the files into a new temporary directory, and runs TinyGo. It translates TinyGo's error messages back to line numbers in the user's file, checks the finished module, and stores it in the cache.
5. `host.Load` checks the module again before using it. `NewFunction` creates a running instance of it. The host copies the datastream's attributes into the module's memory once, and then calls `evaluate` once per value. Each call takes about 127 ns; `demos/1-pipeline` measured this over a million records.
6. `cases.Run` runs the function's saved test cases (`tests.json`) through the same host.

## Security

Any user who can edit an organization's functions can write one, so the code is untrusted. There are four layers of protection. Each one assumes the layers before it might fail.

**1. Source rules (`lib/check`, in the browser and on the server).** The user's file may import only `math`. It may not start goroutines, use channels or `select`, or define `init`. It may not contain compiler directives (`//go:`, `//export`, or `// +build` lines), which would let the user add WASM exports or change how the file is built. The file may be at most 64 KiB.

**2. Compile limits (`lib/compile`).** TinyGo runs in a new, empty temporary directory, with fixed flags, and with downloads turned off (`GOPROXY=off`, `GOTOOLCHAIN=local`), so a compile cannot fetch code. It receives only the environment variables it needs, so API keys in the server's environment never reach it. A compile is stopped after 30 seconds. TinyGo starts child processes of its own, so on timeout the library kills the whole process group; otherwise a child could keep running and keep its compile slot. On Linux, each compile also has a memory limit, described under [Memory](#memory).

**3. Checking the compiled module (`lib/compile`, and again in `lib/host` every time a module is loaded).** The module must be at most 1 MiB. It may import only one host function, `env.log`. It must export the functions its profile requires, report the right ABI version and profile, and set a memory limit of 16 MiB or less. (The ABI, or application binary interface, is the agreed layout for passing values between host and guest.) The API also checks each saved module's SHA-256 hash before loading it, so a module altered in the database is refused.

**4. Running the module (`lib/host`, using wazero).** There is no WASI, so a function cannot open files, read the clock, use the network, or read the environment. Its only host function is `env.log`, which records log lines during tests and does nothing when serving data. If a function traps on one value, that output value is left empty with an error, and the other values are still computed. The API creates a new instance for each request, so no state is shared between requests.

**Known gaps in `lib/host`.** Two protections are not in place yet, and both must be added before the API uses functions to serve data:

- The host creates wazero with `WithCloseOnContextDone(false)`. As a result, cancelling a request does not stop a function stuck in an infinite loop.
- The host does not set wazero's memory limit (`WithMemoryLimitPages`). For now, the 16 MiB limit relies on the limit written into the module, which layer 3 checks.

Some protection is outside this library. The API decides who may save or publish a function. The code server's container provides the outer sandbox: it runs as a non-root user, with a read-only file system, no Linux capabilities, and no outbound network access. Users can also paste code in other languages, such as Python, to have it converted into a function. Dendra stores that text and displays it, but never runs it.

## Memory

Memory has to be limited in two places: while a function runs, and while it compiles.

### While a function runs

A WASM module declares the most memory it may use. By default, TinyGo's `wasm-unknown` target declares no limit, so a function could grow until the host ran out of memory.

To set a limit, the library ships its own copy of TinyGo's target file (`lib/compile/wasm-unknown.json`) with one line added: the linker flag `--max-memory=16777216` (16 MiB). The copy is embedded in the Go binary, and `Compile` points TinyGo at it instead of TinyGo's own file. The limit is defined once, as `abi.MaxMemoryPages` (256 pages of 64 KiB each). After each compile, the library rejects any module that declares no limit or a larger one.

16 MiB leaves plenty of room. In our tests, modules start at 128 KiB and do not grow, and a rating curve with 100,000 points uses about 1.6 MB.

The compiler flag `-gc=conservative` also matters. With this target, TinyGo's default garbage collector never frees memory. Every string input stays allocated, so a function's memory grew by about 20 bytes per call. The conservative collector frees that memory, at a cost of about 20 ns per call.

### While a function compiles

A normal compile uses about 190 MiB. A hostile function can make the compiler use far more. For example, `var big = [1 << 26]float64{1}` makes LLVM build a 512 MiB array. Without a limit, the Linux out-of-memory killer would stop the entire code server, not just that compile.

On Linux, the library starts TinyGo through `/bin/sh -c 'ulimit -d …; exec tinygo …'`. `ulimit -d` sets `RLIMIT_DATA`, an operating system limit on how much writable memory one process can allocate. With the limit in place, the example above fails in about 0.1 seconds with "runtime: out of memory", and the code server keeps running.

`RLIMIT_DATA` has a reputation for being useless, and before Linux 4.7 (2016) it was. It used to count only the old-style heap that grows with `brk()`, while modern allocators (glibc `malloc` for large blocks, the Go runtime, LLVM) get memory with `mmap()`. Since 4.7 it also counts private writable `mmap` memory, which is how those programs allocate. Shared and read-only mappings are still not counted, but a user's source has no say in how LLVM allocates.

We considered the alternatives:

- **A cgroup per compile** would cap real memory use, including child processes. But it needs a writable cgroup tree inside the container, and a hardened container mounts `/sys/fs/cgroup` read-only. Getting one would mean a privileged container.
- **The container's memory limit alone** is not enough. On Kubernetes 1.28 and later, running out of memory kills the whole container, so every memory bomb would restart the code server.
- **`RLIMIT_AS`**, a limit on address space, fails normal compiles. LLVM starts one thread per CPU, and each thread reserves address space it mostly never uses. Under a 2 GiB `RLIMIT_AS`, every normal compile failed on a 10-CPU machine.

Two caveats remain. First, the limit applies to each process separately. TinyGo starts a few helper processes (such as `go list`), and each gets its own limit, but only LLVM, in the main TinyGo process, does work a user's source can inflate. The container's memory limit still caps the total. Second, a kernel can be told to ignore the limit (the `ignore_rlimit_data` boot setting), in which case it only logs a warning. `compile.CheckDataLimit()` reads that setting and returns an error if the limit would not be enforced, and the code server refuses to start when it fails.

Because LLVM's memory use grows with the number of CPUs, the default limit does too. `compile.DataLimit()` returns 512 MiB plus 16 MiB per CPU the process can see. On an 8-CPU machine that is 640 MiB, and every gallery function compiled with less than 288 MiB, even with an empty cache. A caller can change the limit through `Compiler.DataLimit`.

macOS ignores this limit, so the tests for it (`compile_linux_test.go`) only run on Linux. To run them, use the `tinygo/tinygo:0.43.0` Docker image.

### Compile slots and memory

`Compiler.Slots` sets how many TinyGo processes may run at once. When all slots are busy, a request waits up to `SlotWait` (10 seconds) and then gets `ErrBusy`.

In a container, choose the number of slots so that every slot can reach its memory limit at the same time without exceeding the container's memory: (container memory limit − memory the program itself needs) ÷ `DataLimit`, with a minimum of 1. The code server calculates this when it starts.

## Install

```bash
go get github.com/dendrascience/dendra-code-library
```

The module needs Go 1.27.5 or newer. Build and test with `CGO_ENABLED=0`. `lib/host` and `lib/cases` depend on wazero, and the other product packages use only the standard library; `go test ./lib/...` checks this. Those tests do not need TinyGo, because the host tests load WASM modules that are checked into the repo.

## Packages

These are the packages other services import.

| Package | What it is for |
| --- | --- |
| `lib/abi` | The shared types: field types, profiles, attribute types, and the `Value` a function reads and returns. The numeric values match the API's `FieldType`, `FunctionType`, and `AttributeType` enums. Each attribute's slot in guest memory already holds two numbers, so delta and range attributes fit in the same layout. |
| `lib/contract` | Reads and validates a contract. |
| `lib/prelude` | Generates the prelude, and the guide shown to function authors. It can run in the browser. |
| `lib/check` | Checks one user file against an already generated prelude, using Go's `go/types`, and applies the source rules. It does not need TinyGo, and it does not import `lib/prelude`; the caller passes the prelude in. |
| `lib/compile` | Runs TinyGo with the fixed flags and limits, and reports errors on the user's line numbers. |
| `lib/host` | Loads a module, checks it, and calls it. When it passes in a value that has a unit, it checks that the unit matches the contract. |
| `lib/cases` | Runs a function's saved test cases from `tests.json`. Each result includes the value the function returned. |

A function sees booleans, numbers, strings, and numbers with units as a `Value`. It sees a change in a quantity (`delta_with_unit`) as a `Delta`, and a range (`range_with_unit`) as a `Range`. Each of these has `Null`, `First`, and `Second`; `First` and `Second` hold the two numbers (the protobuf fields `double_value1` and `double_value2`). If an optional input is not set, `Null` is true, and `First` and `Second` return `Null()` rather than 0. The host checks the unit of a `Delta` or `Range` the same way it checks a single value's unit.

`cases.Result` includes the value the function returned, whether the test passed or failed. If the function trapped, `Error` is set and the value is null. In the API, `codeproto.RunTestCases` turns these results into protobuf `FunctionTestResult` messages, with one branch per profile. `datapoint_evaluate` already has a branch there, with no test runner yet, so adding a runner later will not change how the API calls it.

`datapoint_evaluate` has a profile number and nothing else so far: contracts of that type are rejected, and there is no host for it. `payload_transform` loads and runs, using the row layout from the ingest demo (`demos/3-ingest`).

`wasm/build.sh` compiles `lib/check` for the browser (`GOOS=js GOARCH=wasm`) and writes `check.wasm` and `wasm_exec.js`. The web page calls `dendra.setPrelude`, `dendra.check`, `dendra.members`, and `dendra.hover`. The server sends the page the generated prelude, and the author guide is shown next to the editor rather than built into the checker. `check.wasm` is 8.0 MB, or 2.2 MB compressed with gzip.

## Demos

`demos/` and `tinygo/` contain the experiments the packages were built from. Each demo folder has a README and a RESULT file, and [docs/pocs.md](docs/pocs.md) summarizes what each one showed. The product packages do not import them.

`lib/generate`, `lib/harness`, `lib/kit`, `lib/library`, `lib/pipeline`, and `lib/units` are used only by the demos. `lib/units` wraps pint-go, at the same version the API uses. The host does not convert units; its caller does.

You need TinyGo 0.43.0 to compile a function or to rerun a demo that compiles one. On macOS:

```sh
brew tap tinygo-org/tools
brew install tinygo
```

`tinygo/poc01-reactor` compares the output of `tinygo version` with the `version:` line in [`tinygo/compile/flags.txt`](tinygo/compile/flags.txt). The line ends with your OS and CPU, so on a different machine you must update it, or that test fails.

From the repo root:

```sh
CGO_ENABLED=0 go test ./lib/... ./demos/...
```

Demos 4 and 5 use a scripted fake model, so they need no network. The million-record timing in `demos/1-pipeline` runs as part of this; add `-run TestLargeFetch -v` to see its numbers. Tests against a live model are skipped unless `LLM_LIVE=1`. They read `LLM_BASE_URL`, `LLM_API_KEY`, and `LLM_MODEL` from the environment, or from a `.env` file named by `LLM_ENV_FILE`, and never print the key. See [demo 4's README](demos/4-library/README.md#run-it).

The `codelib` tool from demo 4 manages a folder of functions:

```sh
go run ./demos/4-library/codelib -lib /tmp/lib new my-function
go run ./demos/4-library/codelib -lib /tmp/lib test my-function
```

Demo 6 is the function editor running in a browser. Build the checker and then the page, as [its README](demos/6-editor/README.md#run-it) describes, and open <http://localhost:8086>.

The basic TinyGo checks are in `tinygo/`, which is a separate Go module:

```sh
cd tinygo && CGO_ENABLED=0 go test ./...
```

## Development

```bash
CGO_ENABLED=0 go test ./lib/...
./wasm/build.sh
go run ./lib/host/rebuild_fixtures.go
```

`go test ./lib/...` needs no network and no TinyGo. `./wasm/build.sh path/to/check.wasm` writes the module, and `wasm_exec.js` next to it.

`go run ./lib/host/rebuild_fixtures.go` recompiles the test modules in `lib/host/testdata`, each from the Go file beside it. It needs TinyGo 0.43. The tests load these files; they do not compile them.
