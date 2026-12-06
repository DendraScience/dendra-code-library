# dendra-code-library

[dendra-code-library](https://github.com/dendrascience/dendra-code-library) is the Go library [Dendra](https://dendra.science) uses to compile and run a small function written in TinyGo. A host passes in a contract and an author file. The library renders the prelude that file is compiled with, checks the source, and, when TinyGo is available, compiles it to WASM (WebAssembly). The same host then loads those bytes with [wazero](https://wazero.io) and calls the function once per value.

The library returns values, diagnostics, and a report of saved cases. It does not store functions, decide who may publish one, or serve traffic. Those belong to the API. The design is in [dendra-api-services/docs/code-library](https://github.com/dendrascience/dendra-api-services/tree/main/docs/code-library).

The core packages import only the standard library, the same way [dendra-search](https://github.com/dendrascience/dendra-search) does, so they can be built for the browser. `lib/protoconv` is the one package that imports the API protos. A server uses it to turn a contract and a case table into protobuf messages and back. The checker does not. The caller hands it a prelude that has already been rendered, so the browser and the compiler cannot disagree about the source.

## Install

```bash
go get github.com/dendrascience/dendra-code-library
```

The module needs Go 1.27.4 or newer. `lib/host` and `lib/cases` depend on wazero. `lib/protoconv` depends on the published API protos (`buf.build/gen/go/dendrascience/api/protocolbuffers/go`). The other product packages depend on the standard library only. Build and test with `CGO_ENABLED=0`. `go test ./lib/...` does not need TinyGo: the host tests load checked-in modules. That test run includes the dependency check.

## Packages

These are the packages another service imports.

| Package | What a host uses it for |
| --- | --- |
| `lib/abi` | Field types, profiles, attribute types, and the `Value` a function reads and returns. The numbers are plain constants with the same values as the API's `FieldType`, `FunctionType`, and `AttributeType`. Delta and range use the same attribute slot; it already holds a second magnitude. |
| `lib/contract` | Reads and checks a contract. |
| `lib/prelude` | Renders the Go compiled in front of the author's file, and the author guide. Browser-safe, for a caller that renders. The checker does not import it. |
| `lib/check` | Checks one author file with `go/types` against a prelude the caller rendered, and applies the source rules (imports, directives, `go`, channels, `select`, `init`). No TinyGo. |
| `lib/compile` | Runs TinyGo with the pinned flags and maps errors onto the author's lines. |
| `lib/host` | Loads a module, checks its imports and profile, and calls it. Compares the unit on a value, a delta, or a range when it binds. |
| `lib/cases` | Runs a saved case list from `tests.json`. Each result carries the value the function returned. |
| `lib/protoconv` | Converts a contract and a `record_evaluate` case table to and from the API protos, and runs those cases as `FunctionTestResult`s. The only package that imports protobuf. |

A boolean, a double, a string, and the magnitude of a `value_with_unit` are a `Value`. A `delta_with_unit` is a `Delta` and a `range_with_unit` is a `Range`. Each has `Null`, `First`, and `Second`. `First` is the proto's `double_value1` and `Second` is `double_value2`. When an optional one is not set, `Null` is true and `First` and `Second` are `Null()`, not the number 0. The host writes both magnitudes and compares the unit the same way it does for `value_with_unit`.

`RunTestCases` returns a `FunctionTestResult` for each case, with the case's arm set. The actual value is filled in when the function returned one, whether the case passed or the value was wrong. A trap sets the error and leaves the value unset. The runner reads the output type from the loaded module's contract. `datapoint_evaluate` is a case in that switch with no runner yet, so adding one does not change the call.

`datapoint_evaluate` has a profile number and nothing else yet. A contract of that type is refused, and there is no host for it. `payload_transform` loads and runs; its row layout is still the one the ingest demo settled on.

`wasm/build.sh` builds `lib/check` for the browser (`GOOS=js GOARCH=wasm`) and writes `check.wasm` plus `wasm_exec.js`. The page calls `dendra.setPrelude`, `dendra.check`, `dendra.members`, and `dendra.hover`. The server sends the rendered prelude. The guide is rendered beside it, not inside the checker. `check.wasm` is 8.0 MB raw and 2.2 MB gzip.

## Demos

`demos/` and `tinygo/` are the evidence the packages were built from. Each demo folder has a README and a RESULT. [docs/pocs.md](docs/pocs.md) says what each one answered. They are not imported by the product packages.

`lib/generate`, `lib/harness`, `lib/kit`, `lib/library`, `lib/pipeline`, and `lib/units` are demo-only as well. `lib/units` uses pint-go, pinned to the version the API uses. The host does not convert units; the caller does.

TinyGo 0.43.0 is required to compile a guest or to rerun a demo that builds one. On macOS:

```sh
brew tap tinygo-org/tools
brew install tinygo
```

`tinygo/poc01-reactor` compares `tinygo version` with the `version:` line in [`tinygo/compile/flags.txt`](tinygo/compile/flags.txt). A different OS or CPU changes the suffix. Update the line to match, or that test fails.

From the repo root:

```sh
CGO_ENABLED=0 go test ./lib/... ./demos/...
```

Demos 4 and 5 use a scripted fake model, so they need no network. Demo 1's million-record timing runs as part of this; add `-run TestLargeFetch -v` to see its numbers. Live model runs are skipped unless `LLM_LIVE=1`. They read `LLM_BASE_URL`, `LLM_API_KEY`, and `LLM_MODEL` from the environment, or from a `.env` file named by `LLM_ENV_FILE`. The key is never printed. See [demo 4's README](demos/4-library/README.md#run-it).

The `codelib` tool from demo 4 manages a library folder:

```sh
go run ./demos/4-library/codelib -lib /tmp/lib new my-function
go run ./demos/4-library/codelib -lib /tmp/lib test my-function
```

Demo 6 is the function editor in a browser. Build the checker, then the page, as [its README](demos/6-editor/README.md#run-it) describes, and open <http://localhost:8086>.

The foundation checks live in `tinygo/`, which is its own module:

```sh
cd tinygo && CGO_ENABLED=0 go test ./...
```

## Development

```bash
CGO_ENABLED=0 go test ./lib/...
./wasm/build.sh
go run ./lib/host/rebuild_fixtures.go
```

`go test ./lib/...` needs no network and no TinyGo. `./wasm/build.sh path/to/check.wasm` writes the module and `wasm_exec.js` next to it.

`go run ./lib/host/rebuild_fixtures.go` recompiles the wasm fixtures in `lib/host/testdata` from the author file beside each one. It needs TinyGo 0.43. The tests load those files; they do not compile them.
