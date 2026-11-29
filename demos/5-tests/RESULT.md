# Demo 5 result

**Yes.** A test script, a short TinyGo file of examples and rules, is easy to read and write. Scripts the model writes without seeing the code catch nearly every deliberately broken function. Getting false alarms down took three fixes. One residual kind remains: a wrong exact value at a boundary, which the user's review has to catch.

## 5.1 The harness, written by hand

Hand-written scripts for rh-max, the rating curve, and the range finder all pass against the gallery functions. A broken function gives a report a person can act on without reading the harness. This is rh-max clamping at 108 instead of 100:

```text
5 passed, 3 failed
  FAIL clamps at 100
         input  104 (DOUBLE)
         want   100 (DOUBLE)
         got    108 (DOUBLE)
  FAIL never above 100
         broke at input 100.5 (DOUBLE)
         got    108 (DOUBLE)
         (241 inputs checked)
  …
```

An attribute the contract doesn't declare is reported as `the function has no attribute "hieght"`. A `Null()` input is reported as `a record function is never called without a sample, so the input can't be Null()`. The pipeline never makes that call, so a test of it would judge the function on something that can't happen. The host refuses it for case lists and scripts alike.

Scored against the hand-made broken copies in `mutants.json`:

| Function | Broken copies caught | False alarm | Survivor |
| --- | --- | --- | --- |
| rh-max | 4 of 4 | no | |
| rating-curve | 4 of 4 | no | |
| range-finder | 2 of 3 | no | height hard-coded |

The survivor is instructive. The script uses a height of 3.5 everywhere, and the broken copy hard-codes 3.5. A person made the mistake the generated scripts later made too (below).

## 5.2 The agent writes the script

The script call sees the snippet or prompt and the function's contract, never the code. Each case ran three times against `gpt-oss-120b`. Six cases: rh-max from a prompt and from a snippet, the rating curve from a snippet, and the range finder from a prompt and from a snippet. That makes 15 scripts per run and 54 broken copies.

The scripted (offline) versions all pass: rh-max 4 of 4, rating curve 4 of 4, range finder 3 of 3, no false alarms.

### First run

Scripts caught 52 of 54 broken copies, but **7 of 15 scripts failed the correct function**. Every rh-max and range-finder-from-prompt run had at least one bad script. The causes:

| Cause | Runs | Example |
| --- | --- | --- |
| Set the input as an attribute | 4 rh-max | `.Attr("relative_humidity", Double(45))` on a function with no attributes |
| Invented a rule the request didn't state | 2 range-finder | "missing when the range exceeds the height"; the prompt only says "height minus range" |
| Tested a `Null()` input | 1 range-finder | `Values(Null())`, expecting null out |
| Wrong exact value | 1 rh-max (with the first cause) | "108 is unchanged"; the snippet clamps it to 100 |

### What changed

- The script call gets the same explicit attribute list as the tests call, including "this function has no attributes".
- Prompt rules:
  - Test only behaviour the request states. "Height minus range" means a negative result is still a result.
  - The input is never an attribute and never `Null()`.
- The host refuses a `Null()` input with the message above.
- After run 2: give each attribute at least two different values, so a function that hard-codes one fails.

### After the changes (two runs)

| Run | Broken copies caught | Scripts that failed the correct function | Survivor |
| --- | --- | --- | --- |
| 2 | 53 of 54 | 0 of 15 | Rating curve, "exponent ignored": the script used exponent 1.5 throughout |
| 3 (with the two-values rule) | 54 of 54 | 1 of 15 | |

The run 3 false alarm is the wrong-exact-value case again. The example says "108 is unchanged", while the script's own property and the snippet both clamp 108 to 100. The property's sweep stops at 107.5, so nothing in the script contradicts the example. The harness can't detect it.

Scripts averaged three to four examples and one to three properties.

## Findings

1. **The harness ABI is small enough.** A script needs only `Example`, `Property`, `Sweep`, `Values`, `Attr`, `At`, and three expectations. People and the model both wrote them without help beyond the guide.
2. **Generated scripts catch broken functions well:** 107 of 108 across the two runs after the fixes.
3. **False alarms come from the model's assumptions, not the harness.** Most were fixed by telling the model what the function takes (an explicit attribute list) and refusing calls that can't happen. What remains is a wrong exact value at a boundary, about 1 script in 30. The editor should show examples as a table the user reviews, which [open decision 19](../../../dendra-api-services/docs/code-library/open-decisions.md)'s "both" lean already does.
4. **Vary each attribute.** A single value per attribute hides a function that ignores or hard-codes it. This tripped a person and the model alike.

## For the design docs

- Open decision 19: save tests as a script (the publish rule is "the script passes"), and show its examples as a case table for review.
- How a script runs: the script module keeps a table of its cases in its own memory. The host runs the function, then writes each input and output into the script module, using the 32-byte input-header layout, and calls the rule. There is no second value format.
- A `Null()` input is a bad test case for a record function; the host refuses it.

## Rerun it

```sh
LLM_LIVE=1 RUNS=3 LLM_ENV_FILE=../dendra-agent/.env EVAL_OUT=/tmp/eval-5.2.md \
  CGO_ENABLED=0 go test ./demos/5-tests/ -run TestGeneratedScriptsLive -v -timeout 60m
```

`EVAL_OUT` gets the table plus every generated script.
