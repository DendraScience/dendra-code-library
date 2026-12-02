# dendra-code-library

[dendra-code-library](https://github.com/dendrascience/dendra-code-library) is the Go library [Dendra](https://dendra.science) uses to compile and run a small function written in TinyGo. A host passes in a contract and an author file. The library renders the prelude that file is compiled with, checks the source, and, when TinyGo is available, compiles it to WASM (WebAssembly). The same host then loads those bytes with [wazero](https://wazero.io) and calls the function once per value.

The library returns values, diagnostics, and a report of saved cases. It does not store functions, decide who may publish one, or serve traffic. Those belong to the API. The design is in [dendra-api-services/docs/code-library](https://github.com/dendrascience/dendra-api-services/tree/main/docs/code-library).

## Install

```bash
go get github.com/dendrascience/dendra-code-library
```

The module needs Go 1.27.4 or newer. Product packages depend on wazero and the published API protos (`buf.build/gen/go/dendrascience/api/protocolbuffers/go`). Build and test with `CGO_ENABLED=0`. `go test ./lib/...` does not need TinyGo: the host tests load checked-in modules.

## Packages

These are the packages another service imports.

| Package | What a host uses it for |
| --- | --- |
| `lib/abi` | Field types, profiles, and the `Value` a function reads and returns. The numbers are the API's `FieldType` and `FunctionType`. |
| `lib/contract` | Reads and checks a contract, and converts those fields to and from a `FunctionDefinition`. |
| `lib/prelude` | Renders the Go compiled in front of the author's file, and the author guide. |
| `lib/check` | Checks one author file with `go/types`, and applies the source rules (imports, directives, `go`, channels, `select`, `init`). No TinyGo. |
| `lib/compile` | Runs TinyGo with the pinned flags and maps errors onto the author's lines. |
| `lib/host` | Loads a module, checks its imports and profile, and calls it. |
| `lib/cases` | Runs a saved case list, from `tests.json` or from a `record_evaluate` `FunctionTestCase`. |

`datapoint_evaluate` has a profile number and nothing else yet. A contract of that type is refused, and there is no host for it. `payload_transform` loads and runs; its row layout is still the one the ingest demo settled on.

`wasm/build.sh` builds `lib/check` for the browser (`GOOS=js GOARCH=wasm`) and writes `check.wasm` plus `wasm_exec.js`. The page calls `dendra.setContract`, `dendra.check`, `dendra.members`, and `dendra.hover`.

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
```

`go test ./lib/...` needs no network and no TinyGo. `./wasm/build.sh path/to/check.wasm` writes the module and `wasm_exec.js` next to it.
