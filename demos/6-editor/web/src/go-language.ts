// Go support for Monaco, scoped to what a function author can use: the
// contract's attributes, Value, Context, and math. Member completion asks
// the checker, so it follows types (a := ctx.Attributes; a.<here>), not text.

import type * as Monaco from 'monaco-editor'
import type { Checker } from './checker.ts'
import type { GuideSection, Member } from './types.ts'

interface Snippet {
  label: string
  insert: string
  doc: string
}

// Snippets are labelled by what they do, so a scripter can find them by
// typing the idea ("clamp", "missing", "invalid", "calibration").
const snippets: Snippet[] = [
  {
    label: 'missing → no value',
    insert: 'if ${1:in}.Null() {\n\treturn Null()\n}',
    doc: 'Return no value when a value is missing.'
  },
  {
    label: 'above a limit → invalid',
    insert: 'if ${1:v} > ${2:limit} {\n\treturn Invalid()\n}',
    doc: 'Treat readings above a limit as bad: invalid, not zero and not a gap.'
  },
  {
    label: 'clamp to a maximum',
    insert: 'if ${1:v} > ${2:100} {\n\t${1:v} = ${2:100}\n}',
    doc: 'Cap a reading at a maximum, for example relative humidity at 100.'
  },
  {
    label: 'linear calibration',
    insert: 'return Double(${1:gain}*${2:v} + ${3:offset})',
    doc: 'gain × value + offset.'
  },
  {
    label: 'power-law curve',
    insert: 'return Double(${1:a} * math.Pow(${2:v}-${3:b}, ${4:c}))',
    doc: 'a × (value − b)^c, the shape of a stage–discharge rating curve. Needs import "math".'
  },
  {
    label: 'optional attribute with a default',
    insert: '${1:x} := ${2:0.0}\nif a := ctx.Attributes.${3:Name}(); !a.Null() {\n\t${1:x} = a.Double()\n}',
    doc: 'Use an optional attribute when the datastream sets it, and a default when it does not.'
  },
  {
    label: 'text code → number',
    insert: 'switch ${1:in}.String() {\ncase "${2:OVR}":\n\treturn Double(${3:100})\ncase "${4:ERR}":\n\treturn Invalid()\n}',
    doc: 'Turn status codes from a logger into numbers, or invalid for a failed reading. Check in.Type() == FieldTypeString first.'
  }
]

const constructors: [string, string, string][] = [
  ['Null', 'Null()', 'No value. Different from Double(0), which is a real zero. Shows as a gap.'],
  ['Invalid', 'Invalid()', "The value can't be computed for this input, such as a reading out of range. Shown in the data as invalid, not as a gap."],
  ['Double', 'Double(${1:v})', 'A number to return.'],
  ['Integer', 'Integer(${1:n})', 'A whole number to return.'],
  ['Boolean', 'Boolean(${1:b})', 'True or false to return.'],
  ['String', 'String(${1:s})', 'Text to return, at most 4096 bytes.'],
  ['Time', 'Time(${1:unixMilli})', 'A date and time, in milliseconds since 1970 UTC.']
]

export function registerGo(monaco: typeof Monaco, checker: Checker, guide: () => GuideSection[]): Monaco.IDisposable[] {
  const K = monaco.languages.CompletionItemKind

  const help = (name: string): string => {
    for (const s of guide()) {
      for (const e of s.Entries) {
        if (e.Name.includes(`.${name}(`) || e.Name.startsWith(`${name}(`) || e.Name.endsWith(`.${name}`)) return e.Help
      }
    }
    return ''
  }

  const memberItem = (m: Member, range: Monaco.IRange): Monaco.languages.CompletionItem => {
    const doc = [m.doc, help(m.name)].filter(Boolean).join('\n\n')
    if (m.kind === 'method' || m.kind === 'func') {
      const params = paramNames(m.detail)
      const insert = params.length ? `${m.name}(${params.map((p, i) => `\${${i + 1}:${p}}`).join(', ')})` : `${m.name}()`
      return {
        label: { label: m.name, detail: m.detail },
        kind: m.kind === 'method' ? K.Method : K.Function,
        insertText: insert,
        insertTextRules: monaco.languages.CompletionItemInsertTextRule.InsertAsSnippet,
        documentation: doc ? { value: doc } : undefined,
        range
      }
    }
    return {
      label: { label: m.name, detail: ' ' + m.detail },
      kind: m.kind === 'field' ? K.Field : K.Constant,
      insertText: m.name,
      documentation: doc ? { value: doc } : undefined,
      range
    }
  }

  const completion = monaco.languages.registerCompletionItemProvider('go', {
    triggerCharacters: ['.'],
    async provideCompletionItems(model, position) {
      const word = model.getWordUntilPosition(position)
      const range = { startLineNumber: position.lineNumber, endLineNumber: position.lineNumber, startColumn: word.startColumn, endColumn: word.endColumn }
      const before = model.getValueInRange({ startLineNumber: position.lineNumber, startColumn: 1, endLineNumber: position.lineNumber, endColumn: word.startColumn })
      if (before.endsWith('.')) {
        const members = await checker.members(model.getValue(), model.getOffsetAt(position))
        return { suggestions: members.map(m => memberItem(m, range)) }
      }
      const suggestions: Monaco.languages.CompletionItem[] = constructors.map(([label, insert, doc]) => ({
        label,
        kind: K.Constructor,
        insertText: insert,
        insertTextRules: monaco.languages.CompletionItemInsertTextRule.InsertAsSnippet,
        documentation: doc,
        range
      }))
      for (const [label, doc] of [
        ['in', 'The value being evaluated. Never Null(): the function is not called without one.'],
        ['ctx', 'ctx.Attributes and ctx.TimeUnixMilli.'],
        ['math', 'Go’s math package: math.Pow, math.Log, math.Sqrt, … Needs import "math".']
      ]) {
        suggestions.push({ label, kind: K.Variable, insertText: label, documentation: doc, range })
      }
      for (const s of snippets) {
        suggestions.push({
          label: s.label,
          kind: K.Snippet,
          insertText: s.insert,
          insertTextRules: monaco.languages.CompletionItemInsertTextRule.InsertAsSnippet,
          documentation: s.doc,
          filterText: s.label.replace(/[→]/g, ' '),
          sortText: 'z' + s.label,
          range
        })
      }
      return { suggestions }
    }
  })

  const hover = monaco.languages.registerHoverProvider('go', {
    async provideHover(model, position) {
      const word = model.getWordAtPosition(position)
      if (!word) return null
      const text = await checker.hover(model.getValue(), model.getOffsetAt(position))
      if (!text) return null
      const [sig, ...rest] = text.split('\n\n')
      const extra = help(word.word)
      const contents: Monaco.IMarkdownString[] = [{ value: '```go\n' + sig + '\n```' }]
      const doc = rest.join('\n\n')
      if (doc) contents.push({ value: doc })
      if (extra && extra !== doc) contents.push({ value: extra })
      return {
        range: new monaco.Range(position.lineNumber, word.startColumn, position.lineNumber, word.endColumn),
        contents
      }
    }
  })

  return [completion, hover]
}

// paramNames reads "(x float64, y float64) float64" → ["x", "y"].
export function paramNames(detail: string): string[] {
  const m = /^\(([^)]*)\)/.exec(detail)
  if (!m || !m[1].trim()) return []
  return m[1].split(',').map(p => p.trim().split(/\s+/)[0])
}
