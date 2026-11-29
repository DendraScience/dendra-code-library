# Demo 1: records to datapoints, at scale

**Question.** Can a user function sit inside the query pipeline that turns table records into datapoints, and is it fast enough for a large fetch?

When someone queries a datastream, Dendra reads rows from one or more tables and builds datapoints. For each row, and for each output field (for example Avg, Min, Max), the pipeline:

1. Takes the first mapped field that has a value. This is called *coalescing*: a datastream can map `AirTF_Avg` and, as a fallback, an older field name such as `AirTF_Avg_old`.
2. Converts that value from the field's unit to the unit the function expects, using pint-go.
3. Calls the function, if the datastream has one.
4. Converts the result from the function's output unit (or the datastream's unit, if the function declares none) to the unit the query asked for.

Every unit is optional; a blank one means the value is already in the unit the next step wants. A config that doesn't fit, such as a missing attribute or a unit that can't convert, never fails the fetch. The plan records it as a *problem* against the outputs it affects, those outputs are empty, and the rest are computed.

This demo builds that pipeline (`lib/pipeline`) on the shared WASM host (`lib/host`) and measures it.

## Run it

From the repo root:

```sh
CGO_ENABLED=0 go test ./demos/1-pipeline/ -v
```

`TestLargeFetch` and `TestStringInputMemory` take about a second and are skipped with `-short`. `RECORDS=5000000` changes the size of the large fetch. For a per-call benchmark:

```sh
CGO_ENABLED=0 go test ./demos/1-pipeline/ -run x -bench Evaluate -benchmem
```

## What is here

| File | What it does |
| --- | --- |
| `testdata/function/` | A small °C correction function. It adds a calibration offset, logs and returns no value below −40 °C, and stops (traps) above 60 °C so the pipeline's error handling can be seen. |
| `testdata/config.json` | Three outputs (Avg, Min, Max). Avg has two mappings in °F. The datastream is in °C and the query asks for °F. |
| `testdata/records.json` | Ten rows covering fallback fields, missing fields, the trap, and the log. |
| `testdata/expected.json`, `expected-no-function.json` | The datapoints each run must produce. |
| `pipeline_test.go` | 1.1: the fixture, with and without the function, plus logs, output-unit conversion (one rating curve serving m³/s and ft³/s), recoverable problems, and a function skipped for the rest of a page after repeated traps. |
| `large_test.go` | 1.2: a million records through the gallery's rating curve, string-input memory, and the per-call benchmark. |

Results are in [RESULT.md](RESULT.md).
