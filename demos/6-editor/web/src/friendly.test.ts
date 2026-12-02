import { test } from 'node:test'
import assert from 'node:assert/strict'
import { friendly } from './friendly.ts'

const ctx = { attributes: ['Cr', 'ZeroFlow', 'Exponent'] }

// Messages as the checker reports them for the rating curve (lib/check tests).
const cases: [string, string, string, RegExp][] = [
  ['python power', 'invalid operation: cannot indirect a.Exponent().Double() (value of type float64)', '\treturn Double(x ** a.Exponent().Double())', /no \*\* operator/],
  ['python colon', 'illegal label declaration', '\tif stage < 1:', /colon after if/],
  ['None', 'undefined: None', '\t\treturn None', /Null\(\)/],
  ['misspelled attribute', 'a.CR undefined (type Attributes has no field or method CR, but does have method Cr)', '', /Did you mean Cr\?/],
  ['unknown attribute', 'a.Offset undefined (type Attributes has no field or method Offset)', '', /attributes are Cr, ZeroFlow, Exponent/],
  ['bare number', 'cannot use 0.0 (untyped float constant 0) as Value value in return statement', '', /return Double\(…\)/],
  ['bare variable', 'cannot use q (variable of type float64) as Value value in return statement', '', /return Double\(…\)/],
  ['bare bool', 'cannot use ok (variable of type bool) as Value value in return statement', '', /return Boolean\(…\)/],
  ['arithmetic on Value', 'invalid operation: in * 2 (mismatched types Value and untyped int)', '', /Read the number first/],
  ['abs', 'undefined: abs', '', /math\.Abs/],
  ['log as logarithm', 'cannot use x (variable of type float64) as string value in argument to log', '', /math\.Log/],
  ['unknown message', 'something new', '', /^Something new$/]
]

for (const [name, msg, line, want] of cases) {
  test(name, () => {
    const f = friendly({ line: 1, message: msg }, line, ctx)
    assert.match(f.text, want)
    assert.equal(f.original, msg)
  })
}
