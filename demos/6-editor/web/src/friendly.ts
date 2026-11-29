// Plain-language rewrites of Go's messages for the mistakes people who write
// Python or R scripts make most. Go's own wording stays available as
// `original`; a message with no rewrite passes through unchanged.

import type { Diagnostic } from './types.ts'

export interface Friendly {
  line: number
  column?: number
  text: string
  original: string
}

export interface Context {
  attributes: string[] // accessor names, e.g. Cr, ZeroFlow
}

const mathFor: Record<string, string> = {
  abs: 'math.Abs(x)',
  pow: 'math.Pow(base, exponent)',
  sqrt: 'math.Sqrt(x)',
  exp: 'math.Exp(x)',
  floor: 'math.Floor(x)',
  ceil: 'math.Ceil(x)',
  round: 'math.Round(x)',
  isnan: 'math.IsNaN(x)',
  log10: 'math.Log10(x)',
  ln: 'math.Log(x)'
}

const wrapper: Record<string, string> = {
  float64: 'Double',
  float32: 'Double',
  int: 'Integer',
  int64: 'Integer',
  bool: 'Boolean',
  string: 'String',
  float: 'Double',
  rune: 'String'
}

type Rule = (msg: string, line: string, ctx: Context) => string | undefined

const rules: Rule[] = [
  (msg, line) => (/cannot indirect/.test(msg) && line.includes('**') ? 'Go has no ** operator. Use math.Pow(base, exponent).' : undefined),
  (msg, line) =>
    /illegal label declaration/.test(msg) || (/expected '\{'/.test(msg) && /^\s*(if|for|else|elif|while)\b.*:\s*$/.test(line))
      ? "Go doesn't put a colon after if or for. Put the body in braces: if x > 1 { … }"
      : undefined,
  msg => (/undefined: None\b/.test(msg) ? 'Go writes “no value” as Null().' : undefined),
  msg => (/undefined: (True|False)\b/.test(msg) ? 'Go writes true and false in lowercase.' : undefined),
  (msg, line) => (/undefined: elif\b/.test(msg) || /\belif\b/.test(line) ? 'Go writes elif as else if.' : undefined),
  msg => {
    const m = /undefined: (and|or|not)\b/.exec(msg)
    return m ? 'Go uses && for and, || for or, and ! for not.' : undefined
  },
  msg => {
    const m = /undefined: (\w+)/.exec(msg)
    const fix = m && mathFor[m[1]]
    return fix ? `Go keeps ${m[1]} in the math package: ${fix}.` : undefined
  },
  msg =>
    /as string value in argument to log/.test(msg)
      ? 'log writes a message to the test report. For a logarithm, use math.Log(x).'
      : undefined,
  (msg, _line, ctx) => {
    const m = /\w+ undefined \(type Attributes has no field or method (\w+)(?:, but does have method (\w+))?\)/.exec(msg)
    if (!m) return undefined
    if (m[2]) return `There's no attribute called ${m[1]}. Did you mean ${m[2]}?`
    const list = ctx.attributes.length ? `This function's attributes are ${ctx.attributes.join(', ')}.` : 'This function has no attributes yet.'
    return `There's no attribute called ${m[1]}. ${list} Add one under Attributes on the left to use it.`
  },
  msg => {
    const m = /type Value has no field or method (\w+)/.exec(msg)
    return m
      ? `A Value has no ${m[1]}. Read it with .Double(), .Integer(), .String(), .Boolean(), or .Time(), and check .Null() first when it may be empty.`
      : undefined
  },
  msg => {
    const m = /cannot use .+ \((?:untyped (float|int|bool|string|rune) constant|variable of type (\w+)|value of type (\w+))[^)]*\) as Value value in return statement/.exec(msg)
    if (!m) return undefined
    const w = wrapper[m[1] ?? m[2] ?? m[3]] ?? 'Double'
    return `Return a Value, not a bare ${m[1] || m[2] || m[3]}. Wrap it: return ${w}(…). Return Null() for “no value”.`
  },
  msg => (/missing return/.test(msg) ? 'Every path through evaluate must return. Add return Null() at the end for “no value”.' : undefined),
  msg => (/"math" imported and not used/.test(msg) ? 'math is imported but not used. Delete the import line, or use it.' : undefined),
  msg => {
    const m = /declared and not used: (\w+)/.exec(msg)
    return m ? `${m[1]} is set but never used. Use it, or delete the line.` : undefined
  },
  msg =>
    /\(value of type Value\) as (float64|int|int64|bool|string) value/.test(msg) || /mismatched types Value and|mismatched types \w+ and Value/.test(msg) ||
    /operator \S+ not defined on .*\(.*type Value\)/.test(msg)
      ? "That's a Value, not a number. Read the number first with .Double() (check .Null() first when it may be empty)."
      : undefined,
  msg => {
    const m = /mismatched types (\w+) and (\w+)/.exec(msg)
    return m ? `This mixes a ${m[1]} and a ${m[2]}. Convert one side, for example float64(n) turns a whole number into a decimal.` : undefined
  }
]

export function friendly(d: Diagnostic, source: string, ctx: Context): Friendly {
  const line = source.split('\n')[d.line - 1] ?? ''
  for (const rule of rules) {
    const text = rule(d.message, line, ctx)
    if (text) return { line: d.line, column: d.column, text, original: d.message }
  }
  return { line: d.line, column: d.column, text: capitalise(d.message), original: d.message }
}

function capitalise(s: string): string {
  return s ? s[0].toUpperCase() + s.slice(1) : s
}
