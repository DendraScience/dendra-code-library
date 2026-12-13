# Writing a Dendra function

A Dendra function changes one value at a time as a datastream is queried. You write it in TinyGo, a version of Go that compiles to WebAssembly (WASM). You never deal with WASM yourself. You write one function, and Dendra handles the rest.

Every folder here is a complete, working function taken from real Dendra expressions. Each one has three files:

| File | What it is |
| --- | --- |
| `evaluate.go` | The function. The only code you write. |
| `contract.json` | What the function declares about itself: its output type, the unit of its input, and the settings (attributes) it reads. |
| `tests.json` | Inputs and the outputs they should give. A function can't be published until these pass. |

## The smallest function

[`rh-max`](rh-max/evaluate.go) caps relative humidity at 100 % and treats anything over 108 % as a bad reading:

```go
package main

func evaluate(in Value, ctx Context) Value {
	rh := in.Double()
	if rh > 108 {
		return Invalid()
	}
	if rh > 100 {
		return Double(100)
	}
	return in
}
```

- `in` is the value being changed. `in.Double()` gives it as a number.
- You return a `Value`. Use `Double(x)` for a number, `Null()` for "no value", and `Invalid()` when there is a reading but the value can't be computed for it.
- `Null()` and `Double(0)` are different. Zero is a real reading. `Null()` leaves a gap in the data.
- `Invalid()` is not a gap. It shows in the data as invalid, so a reader can tell "the sensor read something unusable" from "there was no reading".

Its contract only says that it returns a number:

```json
{ "type": "record_evaluate", "output_type": "DOUBLE" }
```

## Settings that differ per datastream: attributes

A rating curve uses the same formula at every stream gauge, but its coefficients differ from site to site. These are **attributes**: you declare them in the contract, someone sets them on each datastream, and the function reads them. Changing an attribute doesn't need a recompile. See [`rating-curve`](rating-curve/):

```json
{
  "type": "record_evaluate",
  "output_type": "DOUBLE",
  "input_unit_name": "meter",
  "attributes": [
    { "name": "Cr", "type": "double_value", "required": true },
    { "name": "zero_flow", "type": "double_value", "required": true },
    { "name": "exponent", "type": "double_value", "required": true }
  ]
}
```

```go
func evaluate(in Value, ctx Context) Value {
	a := ctx.Attributes
	stage := in.Double()
	if stage < a.ZeroFlow().Double() {
		return Null()
	}
	return Double(a.Cr().Double() * math.Pow(stage-a.ZeroFlow().Double(), a.Exponent().Double()))
}
```

Each attribute becomes a method on `ctx.Attributes`, with its name in CamelCase: `zero_flow` becomes `ZeroFlow()`. If you call one that isn't in the contract, the compiler says so on that line.

`input_unit_name` says the function expects stage in meters. If the logger records feet, Dendra converts the value before your function sees it. Your code never converts units.

### Attribute types

| `type` | Use it for | Read it with |
| --- | --- | --- |
| `double_value` | A plain number: a coefficient, a threshold | `.Double()` |
| `value_with_unit` | A number with a physical unit. Add `"unit_name"`. | `.Double()`, always in the contract's unit |
| `boolean_value` | On or off | `.Boolean()` |
| `string_value` | A short piece of text | `.String()` |

A `value_with_unit` attribute is checked when the function is set up. [`range-finder`](range-finder/) declares its mounting height in meters, and Dendra refuses a datastream that records the height in feet rather than quietly using the wrong number.

An attribute is optional unless it has `"required": true`. A required attribute that a datastream doesn't set is caught once, before any data is read. An optional attribute is `Null()` when it isn't set. [`well-level`](well-level/) checks for its optional calibration:

```go
if cal := a.Calibration(); !cal.Null() {
	level += cal.Double()
}
```

## Inputs that aren't always numbers

Some loggers write a number when the reading is good and a short code when it isn't. [`status-codes`](status-codes/) checks the input's type:

```go
switch in.Type() {
case FieldTypeDouble:
	return in
case FieldTypeString:
	if in.String() == "OVR" {
		return Double(100)
	}
	log("status code")
	log(in.String())
	log("the reading failed")
}
return Invalid()
```

`log` writes a line to the test report, which helps when a test fails. During a query, log lines are dropped.

## Using the record's time

`ctx.TimeUnixMilli` is the record's time, in milliseconds since 1970 UTC. [`recalibrated`](recalibrated/) corrects readings taken before a sensor was recalibrated:

```go
const recalibratedAt int64 = 1717200000000 // 2024-06-01T00:00:00Z

if ctx.TimeUnixMilli < recalibratedAt {
	return Double(in.Double()*1.02 + 0.1)
}
return in
```

## Tests

`tests.json` lists cases. Each one gives an input, the attributes and time to use, and the output wanted:

```json
[
  { "name": "clamps at 100", "input": { "double": 104 }, "want": { "double": 100 } },
  { "name": "above 108 is invalid", "input": { "double": 108.1 }, "want": { "special": "invalid" } },
  { "name": "rating at 3 m", "input": { "double": 3 },
    "attributes": { "Cr": { "double": 2 }, "zero_flow": { "double": 1 }, "exponent": { "double": 1 } },
    "want": { "double": 4 }, "tolerance": 1e-9 }
]
```

- `"want": null` expects no value, and `"want": { "special": "invalid" }` expects `Invalid()`.
- `"tolerance"` allows a small difference for computed numbers. Without it, results must match to within one part in a billion.
- A `value_with_unit` attribute is written `{ "value": 3.5, "unit": "meter" }`.
- `"want_error": "text"` expects the case to fail with an error containing that text, such as a missing required attribute.

The tests run against the compiled function, the same bytes a query would use. For tests written as code (examples plus rules such as "never above 100"), see [demo 5](../../5-tests/README.md).

## What the compiler tells you

Errors point at lines in your file, never at Dendra's generated code:

| You wrote | You see |
| --- | --- |
| `Dobule(1)` | `line 14: undefined: Dobule` |
| `return 0.0` | `line 12: cannot use 0.0 (untyped float constant 0) as Value value in return statement` |
| `import "os"` | `line 5: import "os" is not allowed; only "math" can be imported` |
| `//export evaluate` | `line 8: compiler directives such as //export are not allowed; the prelude owns the exports` |
| `func evaluate(in float64, …)` | ``line 8: `evaluate` must have exactly this signature: `func evaluate(in Value, ctx Context) Value` `` |
| `a.Exponent()` after removing `exponent` from the contract | `line 14: a.Exponent undefined (type Attributes has no field or method Exponent)` |

## Rules

- The file is `package main` and may import only `math`.
- Write exactly `func evaluate(in Value, ctx Context) Value`. Helper functions and constants are fine.
- Don't keep anything between calls in package-level variables. Each call should depend only on its input, its attributes, and its time.
- If something is badly wrong, `panic("reason")` stops the function for that one value. The query reports an error for that value and carries on with the rest.

## What doesn't need a function

Two common requests are settings, not code:

- **Unit conversions** such as `v * 25.4` (inches to millimeters). Set the field mapping's unit and the datastream's unit, and Dendra converts.
- **"Use field A, else field B"** after a logger's field was renamed. Map both fields to the same output; the first one with a value wins.

## Every name you can use

| Name | Meaning |
| --- | --- |
| `Null()`, `Invalid()`, `Double(x)`, `Integer(n)`, `Boolean(b)`, `String(s)`, `Time(ms)` | Make a value |
| `v.Null()`, `v.Invalid()`, `v.Type()` | Whether `v` is no value; whether it is invalid; which type it holds |
| `v.Double()`, `v.Integer()`, `v.Boolean()`, `v.String()`, `v.Time()` | The value as that type. Stops the function when `v` is `Null()`, `Invalid()`, or holds another type; `Double()` also reads an integer. |
| `FieldTypeDouble`, `FieldTypeInteger`, `FieldTypeBoolean`, `FieldTypeString`, `FieldTypeDate`, `FieldTypeTime`, `FieldTypeDatetime` | What `v.Type()` returns |
| `ctx.TimeUnixMilli` | The record's time |
| `ctx.Attributes.Name()` | One method per attribute in your contract |
| `log(msg)` | A line in the test report |
| `math.*` | Go's math package |

The same list, generated from each contract, drives editor autocomplete and the generator's instructions. It is `prelude.Guide` in [`lib/prelude`](../../../lib/prelude/prelude.go).
