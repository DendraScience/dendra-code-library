# Demo 3 result

**Yes.** Adding a second kind of module took one new prelude template, one new host adapter, and one new test-case shape. The compiler, the compile cache, the contract format, and the library format did not change, apart from small per-profile switches.

## 3.1 Every module says what it is

The host refuses a module loaded under the wrong profile, in both directions:

```text
module is a record_evaluate module (profile 1) but is being loaded as payload_transform (profile 3)
module is a payload_transform module (profile 3) but is being loaded as record_evaluate (profile 1)
```

A module built before profiles existed (foundation check `poc03`) is refused with:

```text
module has no dendra_profile() -> i32 export, so it cannot say what it is; rebuild it with the current prelude
```

The host checks `dendra_abi` and `dendra_profile` before the profile's other exports. An earlier order reported "missing export" for a wrong-profile module, which pointed at the wrong problem. The gallery still passes. Demo 5 later added a third profile, `test_harness`, through the same seam.

## 3.2 A strawman transform

All three examples (rename a field, drop a sentinel, derive a field) pass their row tests.

**What had to change to add the profile:**

| Kind of change | Where |
| --- | --- |
| New | `lib/prelude/templates/payload_transform.go.tmpl`: the `Row` type and row plumbing |
| New | `lib/host/transform.go`: writes a row in, reads a row out |
| New | `lib/cases/rows.go`: the row test shape (the expected per-profile fixture change) |
| One line or one case | `lib/abi`: the profile number. `lib/host/host.go`: the profile's required exports. `lib/prelude/prelude.go`: the author file name (`transform.go`), the template list, and a "Rows" section in the author guide. `lib/contract`: `output_type` and `input_unit_name` are only allowed for `record_evaluate`. |
| Unchanged | `lib/compile` (apart from asking the prelude for the author file name), the compile cache, the contract format, and, once built in demo 4, the library format |

Nothing outside that list had to change, which is the result we expected.

**One finding.** Every row a transform reads allocates strings for its field names. Under TinyGo's default "leaking" garbage collector, that would grow guest memory with every inbound row. The pinned `-gc=conservative` flag from demo 1 covers this too.

## For the design docs

- `dendra_profile() -> i32` sits beside `dendra_abi() -> i32`, using the catalog's `FunctionType` numbers. The host checks both before anything else and names both profiles when they disagree.
- Adding a profile means a prelude template, a host adapter, and a test-case shape. The real ingest ABI (parsed rows or raw bytes, memory caps, batching) is still a later design PR.
