# Demo 6 result: the function editor

**Answer: yes.** A Go type checker running in the browser gives instant, type-aware linting, completion, and hover help for the author's one file. A server TinyGo build (about half a second) gives the real module, which then runs in the page for Try it and a response curve. No browser compiler is needed.

## What was built

- `typecheck`: renders the prelude for a contract and checks the author file with `go/types`, the type checker inside the Go toolchain. It uses the same author-file checks as `lib/compile` (`compile.CheckSource`), so the forbidden-import and `//export` messages match the server's. It also answers "what can follow this dot?" and "what is this name?".
- The same package built with the standard Go compiler for `GOOS=js GOARCH=wasm` and run in a web worker.
- A browser host for compiled functions (`web/src/runner.ts`), implementing the guest ABI on the page's WebAssembly. A trap restarts the instance, as `lib/host` does.
- A local server for the gallery and for builds.
- The page: Monaco 0.54.0, the contract form, the response curve, Try it, the lamps, and a disabled "Ask AI" box.

## Numbers

Measured on an Apple-silicon laptop against a local server.

| What | Value |
| --- | --- |
| Checker download (`check.wasm`) | 11.9 MB raw, 3.0 MB gzip, 2.1 MB brotli |
| Page load to first finished check | 1.6 s (download cached, so mostly WebAssembly compile and start-up) |
| First check after loading a function | about 270 ms (renders and checks the prelude) |
| Each check after that | 5–7 ms in the browser; about 0.45 ms natively |
| TinyGo build, new source | 0.5–0.6 s |
| TinyGo build, seen before | 1–3 ms (content-addressed cache) |
| Response curve, 120 calls in the page | not noticeable |
| Monaco bundle (all languages, as Main App imports it) | 3.7 MB, 0.94 MB gzip |

The checker grew from the early spike's 7.8 MB because it now renders the prelude in the browser, which pulls in `text/template`, `encoding/json`, and reflection. Sending the rendered prelude from the server instead would remove most of that (see open questions).

## Findings

1. **TinyGo can't build `go/types`,** so the browser checker is built with the standard Go compiler. It checks against the same prelude source TinyGo compiles, so it agrees with the server on everything except TinyGo-specific limits. Those still come back from the build as markers.
2. **Type-aware completion is cheap once the checker exists.** Completion inserts a probe identifier at the cursor, type-checks, and lists the members of the expression's type. So it works through variables (`a := ctx.Attributes; a.`) without a language server. Full `gopls` was not needed.
3. **Go's messages need rewording for this audience.** Most first mistakes are Python habits: `**`, a colon after `if`, `None`, `True`, `and`/`or`, `elif`, and calling `log` for a logarithm. About fifteen rules cover them. The rewrite always keeps Go's original message underneath, so nothing is hidden.
4. **Show only the first syntax error.** A half-typed line produces three or more parser errors, and only the first one means anything.
5. **The curve does work no example table can.** Changing the exponent from the attribute to `1.5` failed one example. The red dot sitting off the new line said what was wrong faster than the failure text did.
6. **A curve needs examples with matching attributes.** An example with different attribute values (the gallery's "linear curve at 3 m") doesn't belong on the current curve. The page hides it and says so: "1 example with other attribute values not shown."
7. **Strict accessors read well in Try it.** Leaving an optional attribute unset gives "function stopped: Double() called on Null(); check Null() first". When every point on the curve fails, the curve is replaced by that same sentence, not a flat line.
8. **Monaco 0.54 types through the EditContext API.** Browser automation has to send `textupdate` events, not set a textarea's value. This only matters for automated UI tests.

### Start from (generation in the editor)

Run live against `gpt-oss-120b` on Jetstream2:

| Request | Answer | Time |
| --- | --- | --- |
| Humidity cap, described in words | A function: clamp above 100 %, no value above 108 %. Percent units in the contract. 4 proposed examples, all passing. | about 17 s, 3 model calls |
| Python rating curve (`Cr`, `zero_flow`, `exponent` parameters) | A function with those three attributes. 4 proposed examples, 3 passing. | about 18 s, 3 model calls |
| "Inches to mm" | A unit conversion, no code. Editor untouched. | a few seconds, 1 call |
| Stop pressed mid-run | "Stopped. Nothing was changed." Nothing loaded afterwards. | — |

9. **Showing the steps makes the wait bearable.** The 15–20 s goes on three visible steps, each with its own timer. The middle step's label ("writing examples from your request, without seeing any code") also tells the user why the examples are worth checking.
10. **Proposed examples can be wrong in a way the generator can't catch.** In the rating-curve run, the model wrote an expected value of `27.95085` for an answer of `27.95084971874737`. That is outside the default tolerance, so the example failed. The generator feeds back only "trusted" examples (values taken from the user's own snippet), so this one never reached a code round. Review is where it surfaces, which is the point of the Accept step. Discarding it rebuilt the function with 3 of 3 passing. Whether proposed values should be compared at the precision they were written to is a question for demo 4's generator, not the editor.
11. **Generated code is more defensive than it needs to be.** It checked each required attribute with `IsNull()` and panicked. Required attributes can't be null by the time the function runs, so those lines are noise for the reader. This is a prompt matter.
12. **No-code answers belong in the dialog.** Loading an empty function for "inches to mm" would suggest code is needed. The dialog says which units to set instead, and pint's factor confirms the generator's numbers.
13. **The model is a server setting.** Without `LLM_*` settings the buttons are disabled with a tooltip, and the rest of the editor is unaffected.

## Sentences for the design docs

- Editor checking runs in three tiers. A Go type checker in the browser checks as you type. A debounced server compile builds the real module and runs the saved tests. The compiled bytes then run in the page for previews. There is no compiler in the browser. Open decision 20.
- Completion and hover come from the type checker, not a fixed list, so they follow types through variables.
- The editor rewrites common Go messages for scripters and always shows Go's original under the rewrite.

## Open questions

| Question | Options |
| --- | --- |
| Checker download size | Load it lazily when the editor opens. Have the server send the rendered prelude, which drops the template and JSON code. Or try TinyGo again on a later release. |
| Where the message rewrites live | In the page (as here), or in the checker so the server's compile errors get the same wording. |
| Curve for text or true/false inputs | Not drawn today. Try it and the examples cover them. |
| How generation progress reaches the page | NDJSON over a plain POST here (one JSON object per line). The design plans Connect server-streaming (open decision 16); the events would be the same. |
| Pasted code other than Python | The generator's snippet checks are Python-specific today. R and MATLAB would need their own. |
| Replacing the open function | Start from replaces the current function without asking, as the library picker does. Main App would need a "discard your changes?" step. |
| The function-errors budget for a page | Still 10 per output per page (demo 1); a one-line change if 1 is preferred. |
