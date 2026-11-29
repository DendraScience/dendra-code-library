# Demo 6: the function editor

**Question.** What should writing a function feel like for a scientist who scripts in Python or R and has never seen Go? Can Monaco (the editor component Main App already uses, pinned here to the same 0.54.0) give them a linter, completion, and hover help that understand *their* function, and can they see what the function does before saving it?

This is a working prototype, not Main App code. It runs against a small local Go server and the gallery functions from demo 2.

![The editor with the rating curve open: contract on the left, code in the middle, response curve and Try it on the right](screenshots/clean.png)

## The experience

The page has three columns, left to right in the order a person thinks about a function:

| Column | What it holds |
| --- | --- |
| **Contract** | What the function returns, its optional input and output units, and the attributes it reads. Each attribute shows the line of code that reads it (`ctx.Attributes.ZeroFlow()`). Editing the contract re-checks the code at once. |
| **Code** | Only `evaluate.go`. The prelude Dendra adds around it is hidden. Under it: a disabled "Ask AI to change it" box, marked *Coming later*, which holds the place for re-prompting; then the Problems and Examples tabs. |
| **Response** | A **response curve**: the compiled function run across a range of inputs and drawn as output against input, with the saved examples on top as green or red dots. Inputs where the function returns `Invalid()` are marked in ochre along the top edge; errors are marked in red along the bottom. Then **Try it**: one input and the attribute values, giving the answer straight away. "Keep as an example" turns that answer into a saved example. A "What you can use" list at the bottom inserts code at the cursor. |

The footer has three lamps that answer "is it OK?" without reading anything: **Checked**, **Built**, **Examples**.

The response curve is the centre of the design. Scientists judge a calibration by its shape. A wrong exponent, a missing cut-off, or a unit slip is obvious on a plot long before anyone would spot it in code. A failing example sits visibly off the line.

## Start from

The header offers three starting points: **A description**, **Pasted code**, or **a library function**. The first two open a dialog that sends the text to demo 4's generator (`lib/generate`) on the server.

- **A description** is plain words: "Relative humidity in percent. Readings a little over 100 are sensor noise: report 100. Above 108 the sensor is wet or broken: no value." Sample buttons fill in a few.
- **Pasted code** is a Python function. Its first parameter is the reading and the rest become attributes. It is translated, never run.

While it works, the dialog lists each step as it starts, with its time: deciding what is needed, writing examples from the request (without seeing any code), then writing the code and checking it against them. **Stop** cancels the generation on the server, and nothing in the editor changes. A run takes about 15–20 s with `gpt-oss-120b` on Jetstream2.

![The dialog while the generator works](screenshots/start-progress.png)

What happens next depends on the answer:

| Answer | What the editor does |
| --- | --- |
| A function | It opens in the editor like a library function. A banner above the code says it was written from your description or code, with the model, calls, and time; "Show request" shows what you wrote and the generator's notes. If you change the code, the banner says the request may no longer describe it. |
| A unit conversion | The dialog says no code is needed and which units to set on the field mapping and the datastream, with pint's factor as a check. The editor is untouched. |
| A coalesce | The dialog lists the fields to map in order. |
| Not a per-value function | The dialog says why (for example, it needs a whole table). |

![A generated function: the banner, the clamp on the curve, and four proposed examples](screenshots/start-generated.png)

**Proposed examples need accepting.** A generated function's examples arrive marked as proposed, with **Accept** and **Discard** on each row and **Accept all** above. They run like any other example, so a wrong expected value shows up as a failure, but the code was written to match them, so only the user can say whether they are right. Discarding one rebuilds without it. This is the Accept step in [`server.md`](../../../dendra-api-services/docs/code-library/server.md#accept).

![A unit conversion: no code needed](screenshots/start-unit-setting.png)

Generation needs a model. The server reads `LLM_BASE_URL`, `LLM_API_KEY`, and `LLM_MODEL` from the environment or a `.env` file (`-env`). The key is never printed. Without them the two buttons are disabled and their tooltip says why; the rest of the editor works.

## Feedback in three tiers

| Tier | When | Where it runs | What it gives |
| --- | --- | --- | --- |
| 1. Check | 120 ms after typing stops | Browser, in a web worker | Go's own type checker (`go/types`), compiled to WebAssembly, checks the file against the prelude for *this* contract. It gives problem markers, type-aware completion, and hover help. About 5–7 ms per check. |
| 2. Build | 700 ms after a clean check | Server | TinyGo compiles the real module with the pinned flags (about 0.5 s, or a cache hit), then the examples run on the server's host. Problems only TinyGo finds come back as markers too. |
| 3. Run | Every build | Browser | The compiled module comes back with the build and runs in the page: the curve (120 calls) and Try it answer with no round trip. |

There is no Go or TinyGo compiler in the browser: TinyGo can't be built for it, and a Go type checker is enough to catch what scripters get wrong. The module the browser runs is the same server-compiled bytes a query would load.

### Messages a scripter can act on

Go's messages assume you know Go. A small rule table (`web/src/friendly.ts`) rewrites the common ones and keeps Go's wording underneath:

| You type | Go says | The editor says |
| --- | --- | --- |
| `stage ** 2` | invalid operation: cannot indirect 2 | Go has no ** operator. Use math.Pow(base, exponent). |
| `if v > 3:` | illegal label declaration | Go doesn't put a colon after if or for. Put the body in braces: if x > 1 { … } |
| `return None` | undefined: None | Go writes "no value" as Null(). |
| `a.Width()` | a.Width undefined (type Attributes has no field or method Width) | There's no attribute called Width. This function's attributes are Cr, ZeroFlow, Exponent. Add one under Attributes on the left to use it. |
| `return 2.5` | cannot use 2.5 (untyped float constant) as Value value in return statement | Return a Value, not a bare float. Wrap it: return Double(…). Return Null() for "no value". |
| `flow := …` unused | declared and not used: flow | flow is set but never used. Use it, or delete the line. |

Only the first syntax error is shown, because the parser's later messages are usually knock-on effects of the first.

![A Python habit flagged in plain words, with Go's original message underneath](screenshots/mistake.png)

### Completion that follows types

Completion after a dot asks the checker for the members of whatever is on the left, so `a := ctx.Attributes` followed by `a.` lists exactly this contract's attributes, with their help text. Without a dot it offers the constructors (`Null`, `Double`, …), `in`, `ctx`, `math`, and snippets labelled by what they do: "missing → no value", "clamp to a maximum", "linear calibration", "power-law curve", "optional attribute with a default", "text code → number".

![Completion after a.: the three attributes of this contract](screenshots/completion.png)

### What a run-time problem looks like

A problem the checker can't see shows up where the user is looking. Making `zero_flow` optional and leaving it unset makes `.Double()` stop the function (the strict accessors from the units work). Try it says so in words, and the curve is replaced by the same message.

![Try it showing "Double() called on Null(); check Null() first"](screenshots/trap.png)

## Run it

You need Go 1.27, TinyGo 0.43.0 on `PATH`, and Node 24 or later.

```sh
# from the repo root
GOOS=js GOARCH=wasm go build -trimpath -ldflags="-s -w" \
  -o demos/6-editor/web/public/check.wasm ./demos/6-editor/typecheck/wasm
cp "$(go env GOROOT)/lib/wasm/wasm_exec.js" demos/6-editor/web/public/

cd demos/6-editor/web && npm install && npm run build && cd -
CGO_ENABLED=0 go run ./demos/6-editor/server     # http://localhost:8086
```

To turn on Start from, give the server the model settings, for example `-env ../dendra-agent/.env` (or set `LLM_ENV_FILE`). The log says `generation on: <model>` or why it is off.

For editing the page with hot reload, run the server as above and `npm run dev` in `web/` (port 5186, with `/api` proxied to the server).

Tests:

```sh
CGO_ENABLED=0 go test ./demos/6-editor/...       # checker; /api/generate with demo 4's scripted model, offline
cd demos/6-editor/web && npm test                # friendly messages
```

The `math` stub the browser checker uses is generated from your Go installation: `go run ./demos/6-editor/typecheck/gen`.

## What is here

| Path | What it is |
| --- | --- |
| `typecheck/` | The checker: renders the prelude for a contract, type-checks the author file, and answers completion and hover questions. Runs natively in tests and as WebAssembly in the browser. |
| `typecheck/wasm/` | The browser build: exposes `check`, `members`, and `hover` to JavaScript. |
| `typecheck/gen/`, `mathstub.go.txt` | A bodiless copy of Go's `math` package, so the browser checker needs no Go installation. |
| `server/` | `GET /api/library` (the gallery), `POST /api/build` (TinyGo compile, then the examples), `GET /api/config` and `POST /api/generate` (the generator, streamed one JSON object per line). Serves the built page. |
| `web/src/main.ts` | The page: wires the editor, checker, build, curve, Try it, and proposed examples together. |
| `web/src/start.ts` | The Start from dialog. |
| `web/src/go-language.ts` | Monaco completion and hover for Go, scoped to what an author can use. |
| `web/src/friendly.ts` | The message rewrites. |
| `web/src/runner.ts` | A browser host for a compiled function, implementing the same ABI as `lib/host` ([`guest-abi.md`](../../../dendra-api-services/docs/code-library/guest-abi.md)). |
| `web/src/curve.ts` | The response curve. |

Results and numbers are in [RESULT.md](RESULT.md).
