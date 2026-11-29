# Demo 1 result

**Yes.** A WASM function runs inside the records-to-datapoints pipeline, and a million records with three values each cost about 0.38 s more than the same fetch without a function. That is half the bar we set, so the batch call (step 1.3) is not needed.

## 1.1 Pipeline with a function

The fixture produces exactly the expected datapoints, with and without the function:

- The first mapping with a value wins (coalescing), including when the first one is missing.
- A missing field skips the function and leaves that datapoint empty.
- Units convert on both sides: °F field → °C function → °F query.
- The function's declared output unit is converted to the datastream's. The same °C function on a kelvin datastream gives the same °F results, and one rating curve declared in m³/s gives 4 m³/s or 141.2587 ft³/s for a 3 m stage, depending on the datastream.
- When the function traps on one value, that one field is empty and a field error is recorded (`function stopped: …`). The rest of the fetch carries on.
- Field errors are collected per page, grouped by output and message with a count and time span. After 10 function errors on one output, the function is skipped for that output until the next page. A function that traps on every value cost 0.6 ms for a 1,000-value page instead of about 48 ms, and sent two entries instead of 1,000.
- Logs are dropped in the pipeline and kept by the test runner, on the same compiled module.
- A config that doesn't fit is a recoverable problem, reported once while planning. A missing required attribute or an output unit that can't convert to the datastream's (meter → °C) empties every output. A mapping in the wrong dimension empties only its own output (`Min`), and `Avg` and `Max` still compute.

## 1.2 Large fetch

1,000,000 records × 3 values, on an Apple M1 Max with Go 1.27.4, using the gallery's rating curve (three attributes and a `math.Pow`):

| Measure | Result |
| --- | --- |
| Total time without the function | 70 ms |
| Total time with the function | 452 ms |
| Added time per value | 127 ns (bar: 250 ns) |
| One `Evaluate` call on its own | 115 ns |
| Go allocations per datapoint | 0 |
| Guest memory before and after | 131,072 bytes both times |
| Guest memory after 200,000 STRING inputs (gallery `status-codes`) | 131,072 bytes, unchanged |

## Findings

**1. TinyGo's default garbage collector leaks memory for strings.** The `wasm-unknown` target defaults to `-gc=leaking`, which never reuses memory. Numbers don't allocate, so the first million-record run looked perfect. But a STRING input is copied into a Go string on every call, and guest memory grew by about 20 bytes per call: roughly 60 MB for a million rows with three string fields. Under `-gc=conservative`, memory stayed flat across 200,000 string calls. A number call cost about 20 ns more: 97 ns before, 115 ns after. The pinned flags now include `-gc=conservative`, and `TestStringInputMemory` fails if memory grows.

**2. `_initialize` must be called.** It sets up the guest's heap. Functions that never allocate work without it, which is why the foundation check called it optional. The demo 5 test scripts allocate, and without it they trapped. The host now always calls `_initialize` when the module exports it.

**3. The host must cache exported-function lookups.** wazero's `ExportedFunction` allocates about 11 KB on every lookup. Looking the function up on each call made a call take 1,800 ns. Caching the lookups once per instance brought it to under 100 ns with no allocations.

**4. A trap reason survives only if the prelude raised it.** A trap from the prelude's own checks (for example, a wrong output type) keeps its message. A message passed to the author's own `panic("…")` is lost by TinyGo; the host reports a generic trap. The field error still lands on the right value.

## For the design docs

- Compiler pinned flags: `tinygo build -target=wasm-unknown -scheduler=none -gc=conservative -no-debug`. The host calls `_initialize` once per instance.
- Open decision 11 (batch call): not needed. A per-value call adds 127 ns per value, half the 250 ns bar, with zero Go allocations and flat guest memory.
- Host implementation note: cache `api.Function` handles per instance; never call `ExportedFunction` per value.
- Open decision 8: the output unit is optional and converted, and `pipeline.NewPlan` never fails. It returns `Problems()` (output name plus message), which the datapoints response needs a field for.
