# Demo 5: test scripts

**Question.** Can the agent write a test script that validates a library function, and is there a small, readable test API that both people and the agent can write against?

A list of inputs and expected outputs (`tests.json`) only checks the cases someone thought of. A **test script** is a short TinyGo file that can also state rules that must hold across a range of inputs:

```go
func tests(t *T) {
	t.Example("clamps at 100", Double(104)).Want(Double(100))
	t.Example("above 108 is invalid", Double(108.1)).WantInvalid()

	t.Property("never above 100", Sweep(0, 120, 0.5), func(in, out Value) bool {
		return out.Invalid() || out.Double() <= 100
	})
}
```

| Call | Meaning |
| --- | --- |
| `t.Example(name, input)` | One input. Chain `.Attr(name, value)` and `.At(unixMilli)`, then one of `.Want(v)`, `.WantNear(v, tolerance)`, `.WantNull()`, `.WantInvalid()`. |
| `t.Property(name, inputs, rule)` | A rule that must hold for every input. `Sweep(from, to, step)` or `Values(...)` give the inputs (at most 10,000). The rule sees the input and the output. Chain `.Attr` and `.At` as for examples. |

Properties suit generated tests. "Never above 100" and "missing below `zero_flow`" are easy to state correctly from a description, while an exact expected value is easy to get wrong.

## How it runs

The script compiles into its own module, under its own profile (`test_harness`). The function is **not** compiled into it. The host loads two modules side by side: the function's real WASM, the same bytes a query runs, and the test module.

1. The test module lists its cases as a small table in its memory: names, inputs, attributes, expectations, and which rule each property uses.
2. For each example, the host calls the function and compares the result itself.
3. For each property, the host calls the function for every input, then asks the test module's rule about each input and output pair. Values cross in the same 32-byte layout the function ABI uses, so there is no second value format.

A failing example shows the input, the expected value, and the actual value. A failing property shows the first input that broke the rule. The function's log lines are included.

## Measuring a script

`mutants.json` lists hand-made broken copies of three gallery functions (rh-max, rating curve, range finder). Examples include a threshold off by one, `0` returned instead of `Null()` or `Invalid()`, a wrong exponent, and a sign flipped. A good script fails every broken copy and passes the correct function.

## Run it

```sh
CGO_ENABLED=0 go test ./demos/5-tests/ -v
```

The live run of 5.2 is skipped unless `LLM_LIVE=1` (same variables as demo 4; `RUNS=3` repeats each case).

## What is here

| Path | What it is |
| --- | --- |
| `scripts/` | Hand-written test scripts for rh-max, rating curve, and range finder (5.1). Own `go.mod`; built only by `lib/compile`. |
| `mutants.json` | The broken copies, as find-and-replace edits on the gallery source. |
| `harness_test.go` | 5.1: scripts pass, a broken function's report, an unknown attribute, and mutant scores for the hand-written scripts. |
| `generated_test.go` | 5.2: the generator writes the script from the snippet or prompt and the function's contract, without seeing the code, and it is scored the same way. |

The harness is `lib/harness`; its prelude template is `lib/prelude/templates/test_harness.go.tmpl`. Results are in [RESULT.md](RESULT.md).
