# Demo 3: room for ingest transforms

**Question.** When we later want functions that change data as it arrives (rename a field after a logger program change, drop a sentinel like −7999, derive a value), can we add them without redesigning the catalog, the compiler, the tests, or the host?

This demo doesn't design the ingest ABI. It checks that the seams are in the right places by adding a second, deliberately simple kind of module and recording what had to change.

## Two ideas

**Every module says what it is.** Each compiled module exports `dendra_profile()` next to `dendra_abi()`. The profile is the kind of module: `record_evaluate` (1) changes one value during a query; `payload_transform` (3) changes one inbound row during ingest. The numbers match the catalog's `FunctionType` values. The host reads the profile when it loads a module and refuses one used in the wrong place, for example a query function attached to an integration.

**A strawman transform.** The second profile takes one parsed inbound row (field names to `Value`s) and returns the rewritten row, or rejects it:

```go
func transform(in Row, ctx Context) (Row, bool)
```

`Row` has `Get`, `Has`, `Names`, `Set`, `Delete`, and `Rename`. The layout is a placeholder (up to 64 fields and 16 KB of text per row), not a design.

## Run it

```sh
CGO_ENABLED=0 go test ./demos/3-ingest/ -v
```

## What is here

| Path | What it is |
| --- | --- |
| `examples/rename-field/` | Renames `AirTemp_C_Avg` back to `AirTC_Avg` after a logger program change, so mapped datastreams keep one field name. |
| `examples/drop-sentinel/` | Turns Campbell's −7999 into no value, and rejects a row where every reading was −7999. |
| `examples/dew-point/` | Adds a derived `DewPoint_C` field from air temperature and humidity (Magnus formula). |
| `ingest_test.go` | Wrong-profile refusal, a module with no profile export, and the three examples' row tests. |

Each example has `transform.go`, `contract.json`, and `tests.json` (an inbound row and the row expected back, or `"reject": true`). Results are in [RESULT.md](RESULT.md).
