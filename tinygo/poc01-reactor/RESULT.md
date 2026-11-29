# PoC 1

TinyGo 0.42.0 darwin/arm64 (Go 1.26.5, LLVM 22.1.4).

```text
tinygo build -o evaluate.wasm -target=wasm-unknown -scheduler=none -no-debug .
```

`//export evaluate` emitted the symbol. `//go:wasmexport` was not required. The module imports nothing: no `wasi_snapshot_preview1`, no `env.log`. It exports `memory`, `_initialize`, `evaluate`, and the compiler-rt helpers `fminimum`, `fmaximum`, `fminimumf`, `fmaximumf`.

`CGO_ENABLED=0 go test` instantiated one module, did not call `_initialize`, and `evaluate` returned `7`. Calling `_initialize` first also returns `7`. The host does not have to call it before `evaluate` for this guest.

Rerun on TinyGo 0.43.0 (Go 1.27.3, LLVM 22.1.4) with the same command: still no imports, `evaluate` still returns `7`. `flags.txt` now pins 0.43.0.

The candidate held. A freestanding reactor with no WASI imports is achievable. `_initialize` is present and optional for this function.

Sentence for the design home, compiler pinned flags (no numbered open decision): the compile is `tinygo build -target=wasm-unknown -scheduler=none -no-debug`, and a reactor that does not call the host imports nothing.

## Corrected later (demos 1 and 5)

Two parts of this result did not hold up once real guests ran.

- **`_initialize` is required.** It sets up the heap. This guest never allocated, so skipping it was harmless. The demo 5 test scripts allocate while declaring cases; without `_initialize` the heap overlapped the stack and they trapped. The host now always calls `_initialize` when the module exports it, and `flags.txt` says `initialize: yes`.
- **Add `-gc=conservative`.** The target's default garbage collector is "leaking": it never reuses memory. Numbers don't allocate, but each STRING input grew guest memory by about 20 bytes per call. Under the conservative collector memory stayed flat over 200,000 string calls, and a number call cost about 20 ns more (demo 1.2). `flags.txt` now has the flag. The guest still imports nothing.

Corrected pinned flags: `tinygo build -target=wasm-unknown -scheduler=none -gc=conservative -no-debug`, and the host calls `_initialize` once per instance.
