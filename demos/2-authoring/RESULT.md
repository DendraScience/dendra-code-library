# Demo 2 result

**Yes.** Authors write one function against `Value`, `Context`, and their own attribute names. Everything else is generated from the contract, and mistakes are reported on the author's own lines.

## 2.1 Prelude from a contract

The rating curve passes its tests with a generated prelude. Removing `exponent` from the contract makes the unchanged author file fail with:

```text
line 14: a.Exponent undefined (type Attributes has no field or method Exponent)
```

The prelude has five templates: one for `Value` and one for attributes, shared by every profile, and one per profile (`record_evaluate`, `payload_transform`, `test_harness`). `prelude.Version` is part of the compile cache key, so changing a template rebuilds everything.

## 2.2 Compile with readable errors

Each mistake gives one error, on the author's line:

| Mistake | Error |
| --- | --- |
| Typo | `line 14: undefined: Dobule` |
| Wrong return type | `line 12: cannot use 0.0 (untyped float constant 0) as Value value in return statement` |
| Forbidden import | `line 5: import "os" is not allowed; only "math" can be imported` |
| `//export` line | `line 8: compiler directives such as //export are not allowed; the prelude owns the exports` |
| Wrong signature | ``line 8: `evaluate` must have exactly this signature: `func evaluate(in Value, ctx Context) Value` `` |

The import and directive checks run before TinyGo does, from the parsed source. Errors that TinyGo reports inside the prelude, such as a mismatched `evaluate` signature, are rewritten to point at the author's function. The build runs offline (`GOPROXY=off`, `GOTOOLCHAIN=local`) in a scratch folder. A first build takes about half a second, and an identical second build comes from the cache. The cache key is the TinyGo version, flags, prelude version, profile, prelude, and author source.

## 2.3 Function gallery

All eight gallery functions compile and pass their tests through the shared host: humidity maximum, GOES pressure, rating curve, dual rating curve, range finder, well level, status codes, and a date-based recalibration. They cover `Null()` versus zero, attributes, branching, a `value_with_unit` attribute whose unit the host checks, an optional attribute, switching on the input type, and the record time.

The [gallery README](gallery/README.md) is the tutorial. It has not yet been tried on someone new to the repo, which is the second half of the done-when.

## For the design docs

- The author guide (`prelude.Guide`) is the single list of names an author can use. Editor completion and the generator's instructions both come from it.
- The compiler rejects imports other than `math`, and any `//export` or `//go:` line, before invoking TinyGo, with a message on the author's line.
- Accessors are strict (prelude version 2). `Double()` on `Null()` or on a STRING stops the function with a reason, so an unset optional attribute or a wrong accessor can't turn into a zero that looks like data. `Double()` still reads an INTEGER. A returned NaN or ±Inf is an empty value with a field error. All eight gallery functions passed unchanged; `TestStrictAccessors` covers each case.
