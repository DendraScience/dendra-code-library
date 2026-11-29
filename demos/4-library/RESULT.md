# Demo 4 result

**Yes.** A user can write a function by hand, or start from a Python snippet or a short prompt, and end up with a tested, published library function. With deterministic checks around the model, Jetstream's `gpt-oss-120b` translated every snippet in the evaluation set correctly. The first live run did not: the checks are what made the difference.

## 4.1 A library on disk, written by hand

`TestWriteByHand` (in `codelib/`) walks the whole flow with the CLI:

1. `new` the function.
2. `test` it, then break it and see the failure on the author's line (`line 12: undefined: inn`).
3. Fix it, `save` a revision, and `publish`.

Publishing reruns the tests against the saved `module.wasm`, the exact bytes a query would load. A draft that doesn't compile can't be saved. A draft with failing tests can be saved but not published. `TestTransformByHand` does the same for a `payload_transform` function.

## 4.2 and 4.3 Scripted runs (offline)

Every case in `testdata/scripted/` passes against a scripted fake model:

| Case | What it shows |
| --- | --- |
| snippet-rating-curve | Translated first time, with a test script |
| snippet-air-temp | A snippet becomes a published revision that runs through demo 1's pipeline and matches its expected datapoints |
| snippet-compile-fix | A compile error goes back to the model; fixed in round 2 |
| snippet-doctest-fix | A failing doctest goes back to the model; fixed in round 2 |
| snippet-unit | `return v * 25.4` becomes a unit setting (inch to millimeter) |
| snippet-not-a-unit | `25.5 * v` claimed as a unit setting is overruled by pint and becomes a function |
| snippet-invented-attribute | An invented `scale` and `offset` are sent back; the second plan drops them |
| snippet-pandas | Refused, with a reason |
| snippet-coalesce | `a if a is not None else b` becomes a coalesce of two fields |
| prompt-humidity, prompt-range-finder | Prompts become functions, with test scripts. prompt-humidity ("…treat values above 108 as invalid") was re-recorded from `gpt-oss-120b` after `Invalid()` was added: the code returns `Invalid()` above 108 and passes in round 2, after an unused `math` import |
| prompt-min-max | A prompt with two attributes |
| prompt-inches | "convert inches to millimeters" becomes a unit setting |

`TestScripted` also checks that the tests call never sees the code and the code call never sees the drafted tests. `TestLimits` checks the round, token, and wall-time limits and cancellation. `TestGenerateAccept` checks that `--accept` keeps the origin and that a unit setting can't be accepted as a function.

## 4.4 How good is a real model?

Model: `gpt-oss-120b` on Jetstream2, in every role. The material is 12 real expressions from `specs/` written as Python snippets: 8 with and without doctests, and 4 that shouldn't become code. There are also 4 simple prompts. Each function is scored against hand-written reference tests, never the model's own.

### First run

| Group | Answer type right | Functions compiled | Functions passing every reference test | Mean code rounds | Tokens | Time |
| --- | --- | --- | --- | --- | --- | --- |
| Snippets | 19 / 20 | 15 / 16 | 10 / 16 | 1.4 | 93,176 | 6m56s |
| Prompts | 4 / 4 | 3 / 3 | 2 / 3 | 1.3 | 14,340 | 1m8s |

What went wrong:

| Case | Problem |
| --- | --- |
| bp-goes, both variants (0 of 3) | `(v / 0.59) + 903`: the constants became invented attributes `scale` and `offset` |
| tnc-volume, both variants (0 of 2) | Invented attributes `diameter` and `conversion_factor` |
| humidity prompt (0 of 5) | "clamp at 100, missing above 108": the numbers became attributes `max_valid` and `max_clamp`. This run predates `Invalid()`; the prompt and its reference tests now say invalid |
| range-finder with doctests | Refused as "two separate inputs", though the second parameter is an attribute |
| dual-rating-curve with doctests (2 of 3) | Copied the doctest's `round(…, 3)` into the function |

An earlier attempt failed outright: Jetstream answered a burst of parallel requests with HTTP 429. Model calls now retry with backoff and honour `Retry-After`. Another problem came up while building the reference tests: the model's rh-max code truncated fractions, and whole-number tests didn't notice. The reference tests now include 55.5.

### What changed

- **Attributes are checked against the snippet.** For a snippet, the plan's attributes must be exactly the Python function's parameters after the first. On a mismatch the plan goes back to the model once, with the problem stated. Numbers in the body stay constants.
- **The unit-setting check reads direction.** A number after `/` counts as its inverse, so `v / 0.3048` is metres to feet, not feet to metres. Before this, the check accepted either direction.
- **Two prompt rules.** Numbers written in the request are constants unless it says they differ per site. A doctest's `round()` is for display only.
- **Attribute names are listed explicitly** in the tests call, including "this function has no attributes".

### After the changes (two runs)

| Run | Group | Answer type right | Functions compiled | Functions passing every reference test | Mean code rounds | Tokens | Time |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 2 | Snippets | 20 / 20 | 16 / 16 | 16 / 16 | 1.5 | 89,955 | 5m55s |
| 2 | Prompts | 4 / 4 | 3 / 3 | 3 / 3 | 1.7 | 15,424 | 48s |
| 3 | Snippets | 20 / 20 | 16 / 16 | 16 / 16 | 1.2 | 84,923 | 5m29s |
| 3 | Prompts | 4 / 4 | 3 / 3 | 3 / 3 | 1.3 | 14,681 | 54s |

Time is the sum over cases. With two generations at a time, a whole run took about 3½ minutes. A function took 1 or 2 code rounds, about 3,400 to 8,000 tokens over four model calls, and 9 to 41 seconds. A unit setting, coalesce, or refusal took one call, about 1,100 tokens, and a few seconds.

**Model recommendation: `gpt-oss-120b` is good enough for snippet translation**, with the checks above. That supports adopting the generate loop ([open decision 12](../../../dendra-api-services/docs/code-library/open-decisions.md)). Only one model was tried, so decision 17 (a model per role) still wants a comparison, especially a different model for the tests role. Twenty snippets show the loop works; they can't measure a rare-failure rate.

## Findings

1. **Check the model's claims in code, not in the prompt.** The largest gains came from two deterministic checks: attributes against the snippet's parameters, and unit settings against pint. Prompt wording helped at the margins.
2. **Feed back only trusted test failures.** A trusted test's expected value came from the user, as a doctest or `assert`. A model-drafted expected value may be the thing that's wrong, so its failures are shown to the user and not sent back to the code round.
3. **Retry on 429.** Jetstream rate-limits bursts, so every call needs backoff that honours `Retry-After`.
4. **Show what was fed back.** The proposal text now lists what went back to the model after each round, so a user, or this evaluation, can see why a round was needed.

## For the design docs

- The loop checks a plan in code before using it: snippet parameters are the attributes, and a unit setting must match pint and the snippet's own numbers, read in the right direction.
- Only compiler errors and failures of trusted tests go back to the code round.
- Starting caps hold with room: 4 rounds, about 8,000 tokens and 40 seconds for the largest function.
- Start with `gpt-oss-120b` in every role; compare a second model for the tests role before locking decision 17.

## Rerun it

```sh
LLM_LIVE=1 LLM_ENV_FILE=../dendra-agent/.env EVAL_OUT=/tmp/eval.md \
  CGO_ENABLED=0 go test ./demos/4-library/ -run TestLiveEval -v -timeout 60m
```

`EVAL_OUT` gets the table plus every proposal and its reference-test report.
