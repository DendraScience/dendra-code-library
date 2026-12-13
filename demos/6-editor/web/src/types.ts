// Shapes shared with the Go side. They mirror lib/contract, lib/cases, and
// lib/abi's JSON forms.

export type OutputType = 'DOUBLE' | 'INTEGER' | 'BOOLEAN' | 'STRING' | 'DATE' | 'TIME' | 'DATETIME'
export type AttrKind = 'double_value' | 'value_with_unit' | 'boolean_value' | 'string_value'

export interface AttributeDecl {
  name: string
  kind: AttrKind
  unit_name?: string
  required?: boolean
}

export interface Contract {
  type: 'record_evaluate'
  output_type: OutputType
  input_unit_name?: string
  output_unit_name?: string
  attributes?: AttributeDecl[]
}

// A sample, null for no sample, or a special value: {"double": 2.5},
// {"integer": 3}, ..., {"special": "invalid"}.
export type Value =
  | null
  | { special: 'invalid' }
  | { double: number }
  | { integer: number }
  | { boolean: boolean }
  | { string: string }
  | { date: number }
  | { time: number }
  | { datetime: number }

// An attribute as a test writes it.
export type AttrValue =
  | { double: number }
  | { boolean: boolean }
  | { string: string }
  | { value: number; unit: string }

export interface Case {
  name: string
  input: Value
  attributes?: Record<string, AttrValue>
  time?: number
  want: Value
  tolerance?: number
  want_error?: string
}

export interface Diagnostic {
  line: number
  column?: number
  message: string
}

export interface Member {
  name: string
  kind: 'method' | 'field' | 'func' | 'const'
  detail: string
  doc?: string
}

export interface GuideSection {
  Title: string
  Entries: { Name: string; Help: string }[]
}

// What POST /api/prelude returns. The checker is given author_file,
// prelude, and profile; the page shows guide itself.
export interface PreludeResponse {
  author_file?: string
  prelude?: string
  profile?: string
  guide?: GuideSection[]
  error?: string
}

export interface CaseResult {
  name: string
  pass: boolean
  detail?: string
  logs?: string[]
}

export interface BuildResponse {
  ok: boolean
  diagnostics?: Diagnostic[]
  error?: string
  wasm?: string
  hash?: string
  cached: boolean
  compile_ms: number
  report?: { results: CaseResult[] }
}

// A generator proposal (lib/generate), as the server sends it.
export interface Proposal {
  kind: 'function' | 'unit_setting' | 'coalesce' | 'refuse'
  reason: string
  name?: string
  notes?: string[]
  setting?: { input_unit: string; datastream_unit: string; scale: number; offset: number }
  fields?: string[]
  contract?: Contract
  source?: string
  tests?: Case[]
  stopped?: string
  model: string
  calls: number
  tokens: number
  elapsed_ms: number
}

// Where the code in the editor came from, when it wasn't the library.
export interface Origin {
  from: 'description' | 'code'
  text: string
  proposal: Proposal
}

export interface LibraryFunction {
  name: string
  summary: string
  contract: Contract
  source: string
  tests: Case[] | null
}
