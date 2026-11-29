# Demo 4: the code-library workflow

**Question.** Can a user get from an idea to a tested library function, either by writing TinyGo or by describing it, and can the API's building blocks grow out of this?

This demo builds the internal pieces the API's function service will be made of, and drives them from a command-line tool, `codelib`. It leaves out the RPC layer on purpose: Connect is already proven, and wrapping these pieces later teaches nothing new.

| Package | What it does |
| --- | --- |
| `lib/library` | A code library kept in a folder, standing in for the catalog. Create, test, save revisions, publish. |
| `lib/generate` | Turns a Python snippet or a short prompt into a **proposal**, using a language model through [fantasy](https://github.com/charmbracelet/fantasy). |

## The library

```text
library/
  rating-curve/
    function.json      name, profile, latest saved and published revision
    draft/             the working copy you edit
      evaluate.go  contract.json  tests.json  [tests.go]  [origin.json]
    revisions/
      1/  the draft as saved, plus module.wasm and revision.json
      2/  …
```

| Command | What it does |
| --- | --- |
| `codelib new NAME [-type payload_transform]` | Creates a function with a starter draft. |
| `codelib test NAME` | Compiles the draft and runs `tests.json`, and `tests.go` if there is one. |
| `codelib save NAME [-m NOTE]` | Compiles the draft and writes the next revision with its `module.wasm`. A draft that doesn't compile isn't saved. A draft whose tests fail is saved (work in progress) but can't be published. |
| `codelib publish NAME [-rev N]` | Reruns the revision's tests against its saved `module.wasm`, the exact bytes a query would load, and publishes it only if they all pass. |
| `codelib list`, `codelib show NAME` | What's in the library; a function's revisions, with the published one starred. |

Saved revisions never change. Publishing an older revision is allowed if its tests pass.

## Generating a proposal

```sh
codelib generate --from rating.py --live
codelib generate "clamp relative humidity at 100, and treat values above 108 as invalid" --live
```

A proposal is a draft to edit, not a finished function. The first question is always **does this need code at all?** The answer is one of four kinds:

| Kind | Example | What the user gets |
| --- | --- | --- |
| Unit setting | `return v * 25.4` | "Set the mapping's input unit to `inch` and the datastream's unit to `millimeter`." No code. |
| Coalesce | `a if a is not None else b` | "Map both fields to the output; the first with a value wins." No code. |
| Refuse | pandas `resample`, file access | Why it can't be a per-value function. |
| Function | anything else | TinyGo, a contract, and example tests, already compiled and tested |

A claimed unit setting is checked with pint before it's believed. pint must be able to convert between the two units. For a snippet, the snippet's own numbers must also give pint's factor, read in the right direction: a number after `/` counts as its inverse. `25.5 * v` is not inches to millimeters (25.4), so it becomes a function.

Generation is four separate model calls, each seeing only what it needs:

1. **Plan**: which kind of answer, and for a function, its contract (attributes, input unit, output unit, output type). Units are read from the code or text when stated (a docstring "Discharge (m3/s)") and left blank otherwise. The plan is checked in code before it's used. A unit setting must match pint. For a snippet, the attributes must be exactly the Python function's parameters after the first. A failed check goes back to the model once, with the problem stated.
2. **Tests**: example tests from the request and contract. This call never sees the code.
3. **Code**: the function. It is compiled and tested, and problems go back to the model for up to 4 rounds. Two kinds of problem are fed back: compiler errors, and failures of tests whose values the user wrote in the snippet (doctests or asserts). Failures of tests the model made up are shown to the user, not fed back. A made-up expected value may be the thing that's wrong.
4. **Test script** (with `--script`, demo 5): a `tests.go`, again without seeing the code.

The generator enforces its own limits (rounds, tokens, wall time) and can be cancelled, so whatever serves it inherits them. An optional `Progress` callback reports each step (plan, tests, code, script) as it starts; demo 6 streams these to its Start from dialog. Model calls retry on rate limits, honouring the server's `Retry-After`.

`--accept` saves the proposal as the function's next revision, with the snippet or prompt kept as `origin.json`. `codelib tests NAME --regen` writes a new `tests.go` for an existing function from its origin.

### Scripted and live models

Without `--live`, the generator runs against a **scripted fake model** with canned replies from a folder (`--scripted testdata/scripted/snippet-rating-curve`). That keeps it offline and its tests repeatable. `--live` uses an OpenAI-compatible endpoint from `LLM_BASE_URL`, `LLM_API_KEY`, and `LLM_MODEL`, or from a `.env` file named by `LLM_ENV_FILE`. The key is never printed.

## Run it

```sh
CGO_ENABLED=0 go test ./demos/4-library/... -v
```

The live evaluation (4.4) is skipped unless `LLM_LIVE=1`:

```sh
LLM_LIVE=1 LLM_ENV_FILE=../dendra-agent/.env EVAL_OUT=/tmp/eval.md \
  CGO_ENABLED=0 go test ./demos/4-library/ -run TestLiveEval -v -timeout 60m
```

To try the CLI:

```sh
go run ./demos/4-library/codelib -lib /tmp/lib generate --scripted demos/4-library/testdata/scripted/snippet-rating-curve --accept
go run ./demos/4-library/codelib -lib /tmp/lib show rating-curve
```

## What is here

| Path | What it is |
| --- | --- |
| `codelib/` | The CLI, and its test: write a function by hand, break it, fix it, save, publish (4.1); accept a generated proposal. |
| `generate_test.go` | Every scripted case (4.2, 4.3); the tests and code calls never seeing each other's output; the limits; and a snippet becoming a published revision that runs through demo 1's pipeline. |
| `eval_test.go` | 4.4: live generation scored against hand-written reference tests. |
| `testdata/scripted/` | One folder per scripted case: the request (`snippet.py` or `prompt.txt`), the canned replies (`plan.json`, `tests.json`, `code-1.go`, `code-2.go`, `script-1.go`), and `expect.json`. `LLM_LIVE=1 RECORD=<folder> go test -run TestRecordScripted ./demos/4-library` re-records one folder's replies and `expect.json` from the live model. |
| `testdata/specs/` | 4.4 material: each real expression from `specs/` as a Python snippet, with and without doctests, plus `expect.json` and hand-written `reference.json` tests. |
| `testdata/prompts/` | 4.4 material: the simple prompts from 4.3, with expectations and reference tests. |

Results are in [RESULT.md](RESULT.md).
