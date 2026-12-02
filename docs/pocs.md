# Proof-of-concept demos

This repo tests the code-library design with small, runnable demos before the real implementation is built in `dendra-api-services`. The design lives in [`dendra-api-services/docs/code-library/`](../../dendra-api-services/docs/code-library/README.md).

A demo can confirm a design choice or break it. When it settles something, a person copies the result into the design docs; the demo doesn't change the design on its own. Every demo's findings below have been copied over.

**Status: all six demos are done.** Each answered its question with "yes", with findings that changed the design in small ways. Demo 6's main finding is still an open decision (20), waiting for review. The rest of this page says what each demo asked, what was built, what we found, and what is still open.

| Demo | Question | Answer |
| --- | --- | --- |
| [1. Pipeline](#demo-1-records-to-datapoints-at-scale) | Can a WASM function run inside the records-to-datapoints pipeline, fast enough for large fetches? | Yes. 127 ns per value; no batch call needed. |
| [2. Authoring](#demo-2-a-friendly-abi-for-authors) | Is writing a function pleasant and hard to get wrong? | Yes. One function against `Value`; errors point at the author's own line. |
| [3. Ingest](#demo-3-room-for-ingest-transforms) | Can the same machinery later transform data on the way in, without a redesign? | Yes. A new profile took one template, one host adapter, and one test shape. |
| [4. Library](#demo-4-the-code-library-workflow) | Can a user write TinyGo, or start from a Python snippet or a prompt, and end up with a tested library function? | Yes. With deterministic checks around the model, every snippet in the evaluation set translated correctly. |
| [5. Test scripts](#demo-5-generated-test-scripts) | Can the agent write a test script, in a small test API of its own, that catches real mistakes? | Yes. After fixes, generated scripts caught 107 of 108 broken functions; 1 script in 30 wrongly failed a correct one. |
| [6. Editor](#demo-6-the-function-editor) | Can a scientist who doesn't know Go get instant, understandable help in Monaco, and see what the function does before saving? | Yes. A Go type checker in the browser checks as you type in 5–7 ms. A server build in about 0.5 s gives the module, which draws a response curve in the page. |

---

## Words used here

| Word | Meaning |
| --- | --- |
| **WASM** | WebAssembly: a portable bytecode. User functions are compiled to it. |
| **TinyGo** | A Go compiler for small targets, including WASM. Users write functions in Go and TinyGo compiles them. |
| **wazero** | A WASM runtime written in pure Go. The API uses it to run user functions. |
| **Host** | The Go program (the API, in production) that loads WASM with wazero and calls it. |
| **Guest** | The compiled WASM module: one user function plus the prelude. |
| **Author file** | The only file a user writes, such as `func evaluate(in Value, ctx Context) Value`. |
| **Prelude** | Go source generated from the contract and compiled in front of the author file. It defines `Value`, `Context`, the attribute accessors, and the WASM plumbing. The author never edits it. |
| **Contract** | What a function declares about itself: its profile, output type, units, and the attributes it reads (`contract.json`). |
| **Attribute** | A per-datastream setting a function reads, such as a rating curve's coefficients or a sensor's mounting height. |
| **ABI** | Application binary interface: the agreement between host and guest about how a value crosses into WASM and back. Specified in [`guest-abi.md`](../../dendra-api-services/docs/code-library/guest-abi.md). |
| **Profile** | Which kind of module this is: `record_evaluate` (a per-value function), `payload_transform` (an ingest transform, later), or `test_harness` (a test script). Each has its own prelude template and host adapter. |
| **Coalesce** | Picking the first of several source fields that has a value. The pipeline already does this; it isn't a function. |
| **Origin** | What a user gave the generator: a Python snippet or a short prompt. Stored for reference, never run. |
| **Proposal** | The generator's answer: TinyGo, a contract, and tests. A draft the user edits. It becomes a library function only when the user saves it. |
| **Unit setting** | The answer when a snippet or prompt is only a unit conversion: set the mapping's input unit, and no function is needed. |
| **Test script** | A TinyGo file of examples and rules (`tests(t *T)`) that checks a library function. Demo 5. |
| **Type checker** | The part of a compiler that finds type mistakes without producing a program. Go's is the `go/types` package. Demo 6 runs it in the browser. |
| **Response curve** | A function run across a range of inputs and drawn as output against input. Demo 6. |
| **Special value** | A result a function returns in place of a sample, never stored in a table and returned in the datapoint. `Invalid()` is the first: there is a reading, but the value can't be computed for it. Different from `Null()` (a gap) and from an error. Open decision 21. |

---

## Foundation checks

These came first and settled the low-level questions every demo depends on. They are in `tinygo/`, one folder each, with a `RESULT.md`. All pass on TinyGo 0.43.0.

| Check | What it proved |
| --- | --- |
| `poc01-reactor` | TinyGo builds a module wazero can call, with no WASI (WebAssembly's system interface) and no imports. Pinned flags are in `tinygo/compile/flags.txt`. |
| `poc02-scalar` | TinyGo can't return several values from an exported function; it silently adds a hidden pointer instead. Kept as evidence for why the ABI is shaped the way it is. |
| `poc03-missing` | The ABI shape that works (option A): `evaluate()` returns 1 for a value or 0 for no value, and the value sits at a fixed address in guest memory. `Null()` and a real `0` stay distinct. A wrong output type traps. |
| `poc04-tagged` | Every field type (boolean, integer, double, string, date/time) crosses correctly. Strings have a 4 KB cap in each direction. |
| `poc05-rating` | Attributes are written into guest memory once and read by the function. Changing one changes the result without recompiling. |

Two things the foundation checks got wrong were corrected by the demos: `_initialize` must be called, and the default garbage collector leaks (see demo 1).

---

## Demo 1: records to datapoints, at scale

**Question.** Can a user function sit in the query pipeline that turns table records into datapoints, and is it fast enough for a large fetch?

For each table record and each output field (Avg, Min, Max), the pipeline picks the first mapping that has a value, converts its unit with pint-go, calls the function, converts the result to the requested unit, and emits a datapoint.

**Built.** `lib/host` (the wazero host the API would import) and `lib/pipeline`. A ten-record fixture covers coalescing, a missing field, unit conversion on both sides, a function that traps on one record, and logging. A second test runs a million generated records.

**Found.**

- The fixture produced exactly the expected datapoints. A trap empties only that one field.
- The function's output unit converts to the datastream's, so one rating curve in m³/s serves an ft³/s datastream too. A config that doesn't fit (missing attribute, a unit that can't convert) is a problem reported once while planning: the affected outputs are empty, and the rest still compute.
- A million records with three values each took 0.45 s with the gallery rating curve and 0.07 s without a function: **127 ns added per value**, against a 250 ns bar. No Go allocations per datapoint. So the batch call we had reserved (open decision 11) isn't needed.
- TinyGo's default garbage collector on this target never frees memory. Numbers don't allocate, so it hid at first, but every string input grew guest memory. The pinned flags now include `-gc=conservative`, which kept memory flat.
- `_initialize` sets up TinyGo's heap and must be called once per instance.
- wazero's export lookup allocates about 11 KB, so the host looks each export up once per instance.

Details: [demos/1-pipeline/RESULT.md](../demos/1-pipeline/RESULT.md).

---

## Demo 2: a friendly ABI for authors

**Question.** Can a scientist write a function with nothing but the `Value` API, get clear errors when it is wrong, and never see WASM plumbing?

**Built.**

- `lib/prelude` generates the prelude and an author guide from a contract.
- `lib/compile` runs TinyGo offline with the pinned flags, maps errors to the author's lines, and caches by content.
- A gallery of eight real functions from `specs/`, each with a contract and tests.

**Found.**

- A typo, a wrong return type, a forbidden import, an `//export` line, and a wrong signature each give one error on the author's line, such as `line 14: undefined: Dobule`.
- Removing an attribute from the contract makes the unchanged author file fail with an error naming that attribute.
- All eight gallery functions pass. The [gallery README](../demos/2-authoring/gallery/README.md) is the author tutorial. It hasn't yet been tried by someone new to the repo.

Details: [demos/2-authoring/RESULT.md](../demos/2-authoring/RESULT.md).

---

## Demo 3: room for ingest transforms

**Question.** When we later want functions that transform data as it arrives (rename a field after a logger program change, drop a sentinel like `-7999`, derive a value), can we add that without redesigning the catalog, compiler, tests, or host?

**Built.**

- A `dendra_profile` export on every module, which the host checks.
- A deliberately simple second profile, `transform(in Row, ctx Context) (Row, bool)`, with three examples.

**Found.**

- A module loaded under the wrong profile is refused with a message naming both profiles.
- Adding the profile took one prelude template, one host adapter, and one test-case shape, plus small per-profile switches. The compiler, compile cache, contract format, and library format didn't change.
- The real ingest ABI is still a later design.

Details: [demos/3-ingest/RESULT.md](../demos/3-ingest/RESULT.md).

---

## Demo 4: the code-library workflow

**Question.** Can a user get from an idea to a tested library function, either by writing TinyGo or by describing it, and can the API's building blocks grow out of this?

This demo builds the internal pieces the API's function service and the code-library server ([`server.md`](../../dendra-api-services/docs/code-library/server.md)) would be made of, driven by a command-line tool, `codelib`. The RPC layer is left out on purpose: Connect is already proven.

**Built.**

- `lib/library`: a code library in a folder, with drafts, immutable revisions, and publish.
- `lib/generate`: turns a Python snippet or a prompt into a proposal, using a language model through [fantasy](https://github.com/charmbracelet/fantasy) (a Go library for calling language models).
- Scripted fake-model cases that run offline, and a live evaluation against Jetstream2's `gpt-oss-120b`.

The generator first decides whether code is needed at all. A unit conversion becomes a unit setting, "use field A, else B" becomes a coalesce, and pandas or file access is refused. Then it makes separate model calls for the contract, the tests, and the code, so the tests never see the code. Compiler errors, and failures of tests whose values came from the user's snippet, go back to the model for up to 4 rounds.

**Found.**

- A user can write a function by hand, break it, see the test fail, fix it, save, and publish. A snippet can go from `codelib generate --accept` to datapoints in demo 1's pipeline.
- First live run: right answer type for 19 of 20 snippets, but only 10 of 16 functions passed the hand-written reference tests. The main cause was the model inventing attributes, such as turning the constants in `(v / 0.59) + 903` into `scale` and `offset`.
- The fixes were mostly code that checks the model, not more instructions:
  - For a snippet, the attributes must be exactly the Python function's parameters after the first. A mismatch goes back to the model once.
  - A claimed unit setting must match pint, and the snippet's own numbers must give pint's factor, read in the right direction.
  - Two prompt rules: constants in the request stay constants, and a doctest's `round()` is for display only.
- After the fixes: every snippet translated correctly (16 of 16), and so did every prompt (3 of 3).
- Jetstream rate-limits bursts with HTTP 429, so model calls retry and honour `Retry-After`.

Details: [demos/4-library/RESULT.md](../demos/4-library/RESULT.md).

---

## Demo 5: generated test scripts

**Question.** Can the agent write a test script that validates a library function, and is there a small, readable test API that both people and the agent can write against?

**Built.**

- A third profile, `test_harness`. A script is TinyGo with one function, `tests(t *T)`, made of examples (`t.Example(...).Want(...)`) and rules over a range of inputs (`t.Property`).
- `lib/harness`, which loads the script beside the function's real WASM and compares results.
- Hand-made broken copies of three gallery functions to measure scripts against.

**Found.**

- Hand-written scripts caught 10 of 11 broken copies, with no false alarms.
- Generated scripts first raised false alarms in 7 of 15 runs. Two causes:
  - The model set the input as an attribute.
  - It invented rules the request didn't state, such as "missing when negative".
- The fixes:
  - an explicit attribute list;
  - tighter prompt rules, including "give each attribute at least two values";
  - the host refusing a `Null()` input, which a record function never receives.
- Over two runs after the fixes, scripts caught 107 of 108 broken copies. One script in 30 failed the correct function, with a wrong exact value at the 108 boundary. The harness can't see that kind of mistake; the user's review of the examples has to.
- This is the evidence for open decision 19: save tests as a script.

Details: [demos/5-tests/RESULT.md](../demos/5-tests/RESULT.md).

---

## Demo 6: the function editor

**Question.** Many authors are scientists who script and have never used Go. Can the editor (Monaco 0.54.0, the version Main App uses) give them a linter, completion, and hover help that understand their function, and show what the function does before they save it?

**Built.** A working prototype page against a small local server:

- `go/types` (Go's type checker) compiled to WebAssembly and run in a web worker. It checks the author file against the prelude for the current contract.
- Completion and hover from that checker.
- A rule table that rewrites Go's messages for Python habits, keeping Go's wording underneath.
- A debounced server build with TinyGo that also runs the examples.
- A browser host that runs the compiled module for **Try it** and a **response curve** (output plotted against input, with the examples as pass/fail dots).
- A disabled "Ask AI to change it" box that holds the place for re-prompting.
- **Start from** a description or pasted Python code: the page streams demo 4's generator steps, opens the function it writes, and marks its examples as proposed until the user accepts or discards each one.

**Found.**

- Feedback works in three tiers: check in the browser as you type (5–7 ms), build on the server after a pause (about 0.5 s, or a cache hit), then run in the browser on every build. No browser compiler is needed. TinyGo can't build `go/types`, so the checker uses the standard Go compiler.
- Completion that asks the type checker follows variables (`a := ctx.Attributes; a.`) without a language server.
- About fifteen message rules cover the usual first mistakes (`**`, `if x:`, `None`, `True`, `elif`, `and`). Only the first syntax error is worth showing.
- The curve catches wrong shapes faster than example text does. Examples with other attribute values are left off and counted.
- The checker download is 2.1 MB brotli (11.9 MB raw). Most of it comes from rendering the prelude in the browser, which the server could do instead.
- Generating a function takes 15–20 s (3 model calls). Showing each step with a timer makes that wait acceptable. Review catches what the generator can't: one proposed example expected `27.95085` for `27.95084971874737` and failed on tolerance.

Details: [demos/6-editor/RESULT.md](../demos/6-editor/RESULT.md).

---

## Still open

| Item | Why it's open |
| --- | --- |
| The gallery tutorial tried by someone new | Demo 2's second done-when needs a person. |
| A second model in the 4.4 evaluation | Only `gpt-oss-120b` was run. Open decision 17 wants a per-role comparison. |
| Larger evaluation sets | 20 snippets and 4 prompts show the loop works; they don't measure a rare-failure rate. |
| The real ingest ABI | A later design PR, informed by demo 3. |
| `datapoint_evaluate` (functions over other datastreams) | Phase 6 of the query engine. |
| Wolfram as a tool for prompts or as a test oracle | Only if prompts or generated tests fall short in practice. |
| The editor tried by a scientist | Demo 6 was only driven by its builder. The message rules should grow from real first mistakes. |
| Re-prompting ("Ask AI to change it") | Reserved in demo 6's layout; would reuse demo 4's generator with the current code as context. |
| `Invalid()` on the wire | Runs end to end in the demos (prelude, host, pipeline, tests, editor). The `FieldValue` arm, aggregation, and chart treatment are open decision 21. |

---

## Layout

```text
lib/               Building blocks. abi, contract, prelude, check, compile, host, and cases
                   are the packages another service imports. The rest support the demos.
  abi/             field types, profiles, Value. Numbers come from the API protos.
  contract/        contract.json, and the same fields on a FunctionDefinition
  prelude/         prelude templates and the author guide
  check/           go/types plus the source rules, also built for the browser
  compile/         TinyGo, offline, with pinned flags and a cache
  host/            the wazero host
  cases/           tests.json, and a record_evaluate FunctionTestCase
  units/           pint-go for the demos
  pipeline/        records to datapoints
  harness/         tests.go test scripts
  library/         a code library in a folder
  generate/        snippet or prompt to proposal
  kit/             test helper wiring the compiler and host together
wasm/              browser build of lib/check (build.sh)
demos/
  1-pipeline/      fixture and the million-record timing
  2-authoring/     gallery/ of eight functions (each its own go.mod)
  3-ingest/        examples/ of transforms
  4-library/       codelib/ CLI, generator tests, testdata/ for scripted and live runs
  5-tests/         scripts/ written by hand, mutants.json, generated-script tests
  6-editor/        server/ and web/ (the Monaco page). The checker is lib/check.
tinygo/            Foundation checks. Own Go module.
specs/             Real expressions from the old system. Test material.
```

`lib/` and `demos/` share one Go module at the repo root, which uses Go 1.27.4 (fantasy needs it). Guests are compiled in a scratch folder with their own `go.mod`, so TinyGo's Go version doesn't constrain the root module. Folders of guest source (gallery functions, test scripts, examples) have their own `go.mod` so the root build skips them. pint-go is a required module, pinned to the version the API uses.

Each demo folder has a `README.md` (what it shows, how to run it) and a `RESULT.md` (what happened, the numbers, and the sentences that went into the design docs).

---

## Not in this repo

| Item | Where |
| --- | --- |
| Catalog storage (Mongo), real auth, the Main App editor | `dendra-api-services` and `dendra-web-apps` |
| The Connect RPCs (`Compile`, `Generate`, `FunctionService`) and per-organization limits | `dendra-api-services`, wrapping the `lib/` pieces; shape in [`server.md`](../../dendra-api-services/docs/code-library/server.md) |
