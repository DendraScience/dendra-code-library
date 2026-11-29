# PoC 3

TinyGo 0.43.0 and the command in [../compile/flags.txt](../compile/flags.txt). `_initialize` was not called. The module imports nothing. First run was on 0.42.0 with the retired `(float64, bool)` author spelling. The rerun below uses the locked `Value` author API.

`CGO_ENABLED=0 go test -v` built the humidity guest, instantiated once, and called `evaluate` for 50, 104, 108, 108.1, and 0. `go test -v` reported:

```text
evaluate params=[] results=[127]
```

127 is i32. That is `(param) (result i32)`. 50 came back as 50, 104 and 108 as 100, all with `ok == 1`. 108.1 came back `ok == 0`. 0 came back as 0 with `ok == 1`.

The author file is `evaluate(in Value, ctx Context) Value`. It returns `Null()` above 108, `Double(100)` above 100, and `in` otherwise. The prelude lowers `Null()` to result `0` and any sample, including `Double(0)`, to result `1`.

A second module returns `Double(math.NaN())`. The host stores that call as empty and does not keep the float. A third module returns `Integer(1)` from a function whose declared output type is double. The prelude traps (`unreachable`), so the host never reads a view the declared type did not select.

Option A held, on 0.42.0 and again on 0.43.0.

Sentence for the design home, [open decision 13](../../../dendra-api-services/docs/code-library/open-decisions.md): `evaluate` is `() -> i32`. `Null()` is result `0`, and `Double(0)` is result `1` with a stored zero. `NaN` or `±Inf` with result `1` is empty on the host. A sample whose type is not the declared output type traps in the prelude.
