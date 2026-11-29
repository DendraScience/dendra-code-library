# Demo 2: a friendly ABI for authors

**Question.** Can a scientist write a function using nothing but the `Value` API, get clear errors when it's wrong, and never see WASM plumbing?

An ABI (application binary interface) is the agreement between the host (the Go program that runs WASM) and the guest (the compiled function) about how values cross between them. Authors should never see it. They write one function, and generated code called the **prelude** does the rest.

This demo builds three shared packages and a gallery of real functions:

| Package | What it does |
| --- | --- |
| `lib/contract` | Reads and checks `contract.json`: profile, output type, input unit, attributes. |
| `lib/prelude` | Generates the prelude from a contract. It also generates the **author guide**: every name an author can use, with one line of help. Editor autocomplete and the generator in demo 4 both read the guide. |
| `lib/compile` | Builds contract + author file into WASM, offline, with the pinned TinyGo flags. Errors point at lines in the author's file. Only `math` may be imported. Identical builds come from a cache. |

## Run it

Install TinyGo 0.43.0 (see the [root README](../../README.md)). From the repo root:

```sh
CGO_ENABLED=0 go test ./demos/2-authoring/ -v
```

## What is here

| Path | What it is |
| --- | --- |
| [`gallery/`](gallery/README.md) | Eight real functions, each with `evaluate.go`, `contract.json`, and `tests.json`. Its README is the tutorial for authors. |
| `authoring_test.go` | The generated prelude (2.1), readable errors (2.2), and every gallery function passing its tests (2.3). |

The gallery has its own `go.mod`, so the repo's Go tools don't try to build it as part of the main module. Functions are only ever built by `lib/compile`.

Results are in [RESULT.md](RESULT.md).
