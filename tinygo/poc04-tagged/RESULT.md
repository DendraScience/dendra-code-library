# PoC 4

TinyGo 0.43.0 and the command in [../compile/flags.txt](../compile/flags.txt). `_initialize` was not called. The module imports nothing. First run was on 0.42.0 with the retired `(Input, bool)` author spelling. The rerun below uses the locked `Value` author API.

`CGO_ENABLED=0 go test -v` built one guest and called `evaluate` on that instance for boolean true, boolean false, an int64, 12.5, the string `alpha`, a DATE, and the string `beta`. `go test -v` reported:

```text
evaluate params=[] results=[127]
```

127 is i32. `(param) (result i32)`, no leading sret pointer. The author function is `return in`. False came back as bits 0 with `ok == 1`. The DATE came back as its own millis, not the record timestamp written in the same header. An unspecified type arrived as `Null()` and came back `ok == 0`. The host's copies of `alpha` and `beta` were still those strings after the later calls. A 4096-byte string round-tripped. A 4097-byte input did not call.

A second guest returns a 4097-byte string. `string()` of that length traps on the wasm-unknown stack, which is 4096 bytes, so the guest shares a heap buffer with `unsafe.String`. The prelude then panics. wazero reports `unreachable`, and the host keeps no bytes.

Option A held for every input arm, on 0.42.0 and again on 0.43.0.

Sentence for the design home, [open decision 1](../../../dendra-api-services/docs/code-library/open-decisions.md) and [open decision 13](../../../dendra-api-services/docs/code-library/open-decisions.md): string bytes sit in the side buffers, and the host copies an output string out before the next call. An input longer than 4096 is not called. An output longer than 4096 traps. DATE, TIME, and DATETIME are int64 millis in `Bits`, separate from the record timestamp.
