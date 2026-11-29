# PoC 2

Same TinyGo and the same command as [../compile/flags.txt](../compile/flags.txt). `_initialize` was not called. The module imports nothing.

`CGO_ENABLED=0 go test` built the guest, instantiated once, and called `evaluate` twice on that instance. `12.5` came back as `12.5` with `ok == 1`. `0` came back as `0` with `ok == 1`.

The candidate five-result export did not hold. TinyGo 0.42 lowered it to a pointer. `go test -v` reported:

```text
evaluate params=[127 127 126 124 127 127 126] results=[]
```

That is `(param i32 i32 i64 f64 i32 i32 i64) (result)`. The first `i32` is a pointer to a 32-byte struct: `ok` at 0, `outBits` at 8, `outNum` at 16, `outPtr` at 24, `outLen` at 28. The other parameters are `typ`, `bits`, `num`, `strPtr`, `strLen`, and `timeUnixMilli`. The author function is still `evaluate(in Input, ctx Context) (float64, bool)`.

This PoC is frozen as evidence. Its author file keeps the retired `(Input, Context) (float64, bool)` spelling on purpose, because the point is the export TinyGo emits for several results. Rerun on TinyGo 0.43.0: the same `params=[127 127 126 124 127 127 126] results=[]`. The hidden pointer is still there, so option A is still the reason PoCs 3 through 5 work.

Sentence for the design home, [open decision 13](../../../dendra-api-services/docs/code-library/open-decisions.md): TinyGo's `//export` does not return several WASM results. The author still writes `(Input, Context) (T, bool)`. The prelude has to own the pointer. That decision is the blocker. Do not start iteration 2 until it is locked.
