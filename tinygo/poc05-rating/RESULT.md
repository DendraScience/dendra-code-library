# PoC 5

TinyGo 0.43.0 and the command in [../compile/flags.txt](../compile/flags.txt). `_initialize` was not called. `math.Pow` added no import. The module imports nothing. First run was on 0.42.0 with the retired `(float64, bool)` author spelling and accessors on `Context` that returned an `Attribute` struct. The rerun below uses the locked `Value` author API: accessors are methods on `ctx.Attributes` and return `Value`.

`CGO_ENABLED=0 go test -v` built one guest. `go test -v` reported:

```text
evaluate params=[] results=[127]
```

127 is i32. `(param) (result i32)`. `dendra_abi` was 1, `dendra_attr_len` was 5, and `dendra_attr` was 8-aligned.

The host wrote the slots once: `Cr=2`, `zero_flow=1`, `exponent=1`, `shift=0` with unit `m`, `site="ok"`. Stages 2, 3, and 5 returned 2, 4, and 8. A record time before 2020-01-01T00:00:00Z was empty, and the next call at that timestamp was still 2, so the slots had stayed. `site="no"` was empty. `shift=1` made stage 2 return 4. Then `zero_flow=0` with kind double made stage 2 return 4, and kind 0 for `zero_flow` was empty. Those writes were into the same instance. There was no second compile.

Option A held. A double, a `value_with_unit`, and a string share one 32-byte slot.

Change from the first run: `ctx.Attributes.Shift()` returns `Double` of the magnitude. `Value` has no unit, so the guest no longer compares `unit_name` against `"m"`. That check belongs to the host when it binds the slot against the contract (a plan error on mismatch, not a conversion). The slot still carries the unit bytes, so the layout does not change. Delta and range have no `Value` arm, so the prelude traps on those kinds. The host refuses to bind them in v1.

Sentence for the design home, [open decision 3](../../../dendra-api-services/docs/code-library/open-decisions.md), [open decision 9](../../../dendra-api-services/docs/code-library/open-decisions.md), and [open decision 13](../../../dendra-api-services/docs/code-library/open-decisions.md): each contract name is one slot the host writes, and a later write changes the result without a compile. Kind 0 is `Null()`. A double 0 is a sample. Record time is per call on the input header. Attribute accessors return `Value`. The unit of a `value_with_unit` attribute is checked by the host at bind time.
