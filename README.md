# dendra-code-library

Runnable demos that prove the Dendra code-library design before it is built for real in `dendra-api-services`.

In that design, a user writes a small function in TinyGo (a Go compiler for small targets). A server compiles it to WASM (WebAssembly, a portable bytecode), and the API runs it with [wazero](https://wazero.io) (a WASM runtime written in Go) while it turns table records into datapoints. A user can also start from a Python snippet or a one-line prompt, and a language model drafts the function for them to edit.

- [docs/pocs.md](docs/pocs.md) explains the six demos: the question each answers, what was built, and what we found.
- The [code library design](../dendra-api-services/docs/code-library/README.md) is what the demos serve. When a demo settles something, the design doc is updated by hand.

## What is here

| Folder | What |
| --- | --- |
| `lib/` | The building blocks, written as the API would import them. See the table below. |
| `demos/` | Six demos, one folder each. Each has a `README.md` (what it shows, how to run it) and a `RESULT.md` (what happened). |
| `tinygo/` | Foundation checks, done before the demos. They settled how a value crosses into WASM and back. Own Go module. |
| `specs/` | Real expressions from the old system, used as test material. |
| `assemblyscript/` | An earlier experiment with a different ABI. Frozen. |

| Package | What it does |
| --- | --- |
| `lib/abi` | Shared numbers: ABI version, profiles, field types. |
| `lib/contract` | A function's contract (`contract.json`): profile, output type, units, attributes. |
| `lib/prelude` | Generates the Go code compiled in front of the author's file, and the author guide. |
| `lib/compile` | Runs TinyGo offline with pinned flags; maps errors to the author's lines; caches by content. |
| `lib/host` | The wazero host: loads a module, checks it, binds attributes, calls it. |
| `lib/units` | pint-go unit conversion for the host. |
| `lib/pipeline` | Records to datapoints: coalesce, convert units, call the function, convert again. |
| `lib/cases` | Runs `tests.json` case lists. |
| `lib/harness` | Runs `tests.go` test scripts beside the function's WASM. |
| `lib/library` | A code library in a folder: drafts, revisions, publish. |
| `lib/generate` | Turns a snippet or prompt into a proposal using a language model. |
| `lib/kit` | Test helper that wires the compiler and host together. |

## Set up

Install Go 1.27.4 or newer and TinyGo 0.43.0, so `go` and `tinygo` are on `PATH`. On macOS:

```sh
brew tap tinygo-org/tools
brew install tinygo
```

Check out [pint-go](../pint-go) next to this repo. The root `go.mod` uses it through a `replace`.

`tinygo/poc01-reactor` compares `tinygo version` with the `version:` line in [`tinygo/compile/flags.txt`](tinygo/compile/flags.txt):

```text
tinygo version 0.43.0 darwin/arm64 (using go version go1.27.3 and LLVM version 22.1.4)
```

A different OS or CPU changes that suffix. Update the line to match, or that test fails.

## Run the demos

From the repo root:

```sh
CGO_ENABLED=0 go test ./lib/... ./demos/...
```

That runs everything offline. Demos 4 and 5 use a scripted fake model, so they need no network. Demo 1's million-record timing runs as part of this; add `-run TestLargeFetch -v` to see its numbers.

The live model runs are skipped unless `LLM_LIVE=1`. They read `LLM_BASE_URL`, `LLM_API_KEY`, and `LLM_MODEL` from the environment, or from a `.env` file named by `LLM_ENV_FILE`. The key is never printed. See [demo 4's README](demos/4-library/README.md#run-it).

The `codelib` command-line tool from demo 4 manages a library folder:

```sh
go run ./demos/4-library/codelib -lib /tmp/lib new my-function
go run ./demos/4-library/codelib -lib /tmp/lib test my-function
```

Demo 6 is a page in the browser: the function editor. Its build steps (a WebAssembly checker, then `npm`) are in [its README](demos/6-editor/README.md#run-it); then `go run ./demos/6-editor/server` and open <http://localhost:8086>.

## Run the foundation checks

From `tinygo/`:

```sh
CGO_ENABLED=0 go test ./...
```

Each folder's `RESULT.md` says what that check proved. A summary is in [docs/pocs.md](docs/pocs.md#foundation-checks).

## Run the AssemblyScript experiment

From `assemblyscript/`:

```sh
go run .
```

That loads `build/release.wasm` and calls `add`. It prints `24.750000`, then `28.750000`.
