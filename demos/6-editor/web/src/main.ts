// Demo 6: the function editor. Three tiers of feedback:
//
//   as you type (≈10 ms, browser): go/types in a worker, friendly messages
//   after a pause (≈0.5 s, server): TinyGo compile, then the examples run
//   on every build (browser): the compiled module drives Try it and the curve

import * as monaco from 'monaco-editor'
import editorWorker from 'monaco-editor/esm/vs/editor/editor.worker?worker'
import './style.css'
import { Checker } from './checker.ts'
import { drawCurve, type CurvePoint, type ExampleMark } from './curve.ts'
import { friendly, type Friendly } from './friendly.ts'
import { registerGo } from './go-language.ts'
import { defaultAttributes, isInvalid, numberOf, Runner, valueText } from './runner.ts'
import { setupStart } from './start.ts'
import type { AttrKind, AttrValue, AttributeDecl, BuildResponse, Case, CaseResult, Contract, GuideSection, LibraryFunction, Origin, OutputType, PreludeResponse, Value } from './types.ts'

// Same worker setup as Main App's monaco-env.ts, minus the languages this
// page doesn't use.
;(self as unknown as { MonacoEnvironment: monaco.Environment }).MonacoEnvironment = {
  getWorker: () => new editorWorker()
}

const CHECK_DELAY = 120
const BUILD_DELAY = 700
const CURVE_POINTS = 120

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T

// ---- state ----------------------------------------------------------------

let library: LibraryFunction[] = []
let contract: Contract
let tests: Case[] = []
let guide: GuideSection[] = []
let contractOK = true
let report: CaseResult[] | undefined
let runner: Runner | undefined
let builtKey = ''
let attrValues: Record<string, AttrValue | undefined> = {}
let inputKind: 'double' | 'integer' | 'string' | 'boolean' = 'double'
let checkTimer = 0
let buildTimer = 0
let checkSeq = 0
let buildSeq = 0
let checkProblems: Friendly[] = []
let buildProblems: Friendly[] = []
let range: { from: number; to: number } | undefined
let origin: Origin | undefined
let proposed = new WeakSet<Case>()

const checker = new Checker()

// ---- editor ---------------------------------------------------------------

monaco.editor.defineTheme('dendra', {
  base: 'vs',
  inherit: true,
  rules: [
    { token: 'comment', foreground: '6b7f88', fontStyle: 'italic' },
    { token: 'keyword', foreground: '1d6a86', fontStyle: 'bold' },
    { token: 'number', foreground: '8a5a12' },
    { token: 'string', foreground: '3f7a4a' }
  ],
  colors: {
    'editor.background': '#ffffff',
    'editor.lineHighlightBackground': '#f3f6f7',
    'editorLineNumber.foreground': '#9fb1b9',
    'editorError.foreground': '#a8402f'
  }
})

const model = monaco.editor.createModel('', 'go', monaco.Uri.parse('file:///evaluate.go'))
const editor = monaco.editor.create($('editor'), {
  model,
  theme: 'dendra',
  fontSize: 13.5,
  fontFamily: "'JetBrains Mono', Menlo, Consolas, monospace",
  minimap: { enabled: false },
  scrollBeyondLastLine: false,
  automaticLayout: true,
  insertSpaces: false,
  tabSize: 4,
  renderLineHighlight: 'line',
  fixedOverflowWidgets: true,
  padding: { top: 10 },
  suggest: { showWords: false, preview: true },
  quickSuggestions: { other: true, comments: false, strings: false }
})
registerGo(monaco, checker, () => guide)
model.onDidChangeContent(() => {
  markStale()
  showOriginStale()
  scheduleCheck()
})

// ---- feedback tier 1: check as you type -----------------------------------

function scheduleCheck(delay = CHECK_DELAY) {
  clearTimeout(checkTimer)
  checkTimer = window.setTimeout(runCheck, delay)
}

async function runCheck() {
  if (!contractOK) return
  const seq = ++checkSeq
  const source = model.getValue()
  const { result, ms } = await checker.check(source)
  if (seq !== checkSeq) return
  const ctx = { attributes: (contract.attributes ?? []).map(a => accessorName(a.name)) }
  checkProblems = result.map(d => friendly(d, source, ctx))
  buildProblems = []
  showProblems()
  lamp('check', checkProblems.length ? 'fail' : 'ok', checkProblems.length ? `${plural(checkProblems.length, 'problem')} · ${ms.toFixed(0)} ms` : `${ms.toFixed(0)} ms`)
  if (checkProblems.length) {
    clearTimeout(buildTimer)
    lamp('build', 'idle', 'waits for a clean check')
    if (report) lamp('examples', 'idle', `${report.filter(r => r.pass).length} of ${report.length} passed at the last build`)
  } else {
    scheduleBuild()
  }
}

// ---- feedback tier 2: build and run the examples ---------------------------

function buildKey() {
  return JSON.stringify([contract, model.getValue(), tests])
}

function scheduleBuild(delay = BUILD_DELAY) {
  clearTimeout(buildTimer)
  buildTimer = window.setTimeout(runBuild, delay)
}

async function runBuild() {
  const key = buildKey()
  if (key === builtKey) return
  const seq = ++buildSeq
  lamp('build', 'busy', 'compiling…')
  lamp('examples', 'busy', 'waiting for the build')
  let resp: BuildResponse
  try {
    const r = await fetch('/api/build', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ contract, source: model.getValue(), tests })
    })
    resp = await r.json()
  } catch (err) {
    if (seq === buildSeq) lamp('build', 'fail', `server unreachable: ${err}`)
    return
  }
  if (seq !== buildSeq || key !== buildKey()) return
  const timing = `${resp.compile_ms} ms${resp.cached ? ' · cached' : ''}`
  if (!resp.ok) {
    const source = model.getValue()
    const ctx = { attributes: (contract.attributes ?? []).map(a => accessorName(a.name)) }
    buildProblems = (resp.diagnostics ?? []).map(d => friendly(d, source, ctx))
    if (resp.error) buildProblems.push({ line: 0, text: resp.error, original: resp.error })
    showProblems()
    lamp('build', 'fail', `TinyGo found ${plural(buildProblems.length, 'problem')} · ${timing}`)
    lamp('examples', 'idle', '–')
    return
  }
  lamp('build', 'ok', timing)
  report = resp.report?.results
  showExamples()
  runner = await Runner.load(base64Bytes(resp.wasm!), contract)
  builtKey = key
  markStale()
  await refreshTry()
  await refreshCurve()
}

function markStale() {
  $('curve').classList.toggle('stale', !!runner && buildKey() !== builtKey)
}

// ---- problems panel ------------------------------------------------------

function showProblems() {
  const all = [...checkProblems, ...buildProblems]
  monaco.editor.setModelMarkers(
    model,
    'dendra',
    all
      .filter(p => p.line > 0)
      .map(p => {
        const lineLen = model.getLineMaxColumn(Math.min(p.line, model.getLineCount()))
        const start = p.column ?? model.getLineFirstNonWhitespaceColumn(p.line) ?? 1
        return {
          severity: monaco.MarkerSeverity.Error,
          message: p.text === p.original ? p.text : `${p.text}\n\nGo says: ${p.original}`,
          startLineNumber: p.line,
          startColumn: start,
          endLineNumber: p.line,
          endColumn: p.column ? Math.max(start + 1, model.getWordAtPosition({ lineNumber: p.line, column: start })?.endColumn ?? lineLen) : lineLen
        }
      })
  )
  $('problem-count').textContent = String(all.length)
  const box = $('problems')
  box.replaceChildren()
  if (!all.length) {
    box.append(el('p', { class: 'empty good' }, 'No problems. The code checks clean.'))
    return
  }
  for (const p of all) {
    const row = el('div', { class: 'problem', tabindex: '0' })
    row.append(el('span', { class: 'where' }, p.line ? `line ${p.line}` : 'file'), el('span', {}, p.text))
    if (p.text !== p.original) row.append(el('span', { class: 'orig' }, `Go says: ${p.original}`))
    const go = () => {
      if (!p.line) return
      editor.revealLineInCenter(p.line)
      editor.setPosition({ lineNumber: p.line, column: p.column ?? 1 })
      editor.focus()
    }
    row.addEventListener('click', go)
    row.addEventListener('keydown', e => e.key === 'Enter' && go())
    box.append(row)
  }
  if (all.length) selectTab('problems')
}

// ---- examples panel -------------------------------------------------------

function showExamples() {
  const box = $('examples')
  box.replaceChildren()
  const passed = report?.filter(r => r.pass).length ?? 0
  $('example-count').textContent = report ? `${passed}/${report.length}` : String(tests.length)
  if (!tests.length) {
    box.append(el('p', { class: 'empty' }, 'No examples yet. Try a value on the right, then keep it as an example.'))
    lamp('examples', 'idle', 'none yet')
    return
  }
  if (report) lamp('examples', passed === report.length ? 'ok' : 'fail', `${passed} of ${report.length} pass`)
  const waiting = tests.filter(c => proposed.has(c)).length
  if (waiting) {
    const all = el('button', { type: 'button', class: 'ghost' }, 'Accept all')
    all.addEventListener('click', () => {
      proposed = new WeakSet()
      showExamples()
    })
    box.append(el('div', { class: 'proposed-bar' }, el('span', {}, `${plural(waiting, 'proposed example')} to review. Check each expected value against what you know; the code was written to match them.`), all))
  }
  const t = el('table', { class: 'cases' })
  t.append(el('tr', {}, ...['', 'Example', 'Input', 'Expected', ''].map(h => el('th', {}, h))))
  for (const [i, c] of tests.entries()) {
    const r = report?.[i]
    const tr = el('tr', { class: [r ? (r.pass ? 'pass' : 'fail') : '', proposed.has(c) ? 'proposed' : ''].join(' ') })
    const name = el('td', {}, c.name)
    if (r && !r.pass && r.detail) name.append(el('div', { class: 'detail' }, r.detail))
    const act = el('td', { class: 'act' })
    if (proposed.has(c)) {
      const accept = el('button', { type: 'button', class: 'accept' }, 'Accept')
      const discard = el('button', { type: 'button' }, 'Discard')
      accept.addEventListener('click', () => {
        proposed.delete(c)
        showExamples()
      })
      discard.addEventListener('click', () => {
        tests = tests.filter(x => x !== c)
        report = undefined
        showExamples()
        scheduleCheck(0)
      })
      act.append(accept, discard)
    }
    tr.append(el('td', { class: 'mark' }, r ? (r.pass ? '✓' : '✗') : '·'), name, el('td', { class: 'num' }, valueText(c.input)), el('td', { class: 'num' }, c.want_error ? `stops: ${c.want_error}` : valueText(c.want)), act)
    t.append(tr)
  }
  box.append(t)
}

function selectTab(which: 'problems' | 'examples') {
  for (const w of ['problems', 'examples'] as const) {
    $(`tab-${w}`).setAttribute('aria-selected', String(w === which))
    $(w).hidden = w !== which
  }
}
$('tab-problems').addEventListener('click', () => selectTab('problems'))
$('tab-examples').addEventListener('click', () => selectTab('examples'))

// ---- feedback tier 3: try it and the curve, in the browser -------------------

function parseInput(text: string): Value {
  const t = text.trim()
  if (inputKind === 'string') return { string: text }
  if (inputKind === 'boolean') return { boolean: t === 'true' }
  if (t === '') return null
  const n = Number(t)
  if (!Number.isFinite(n)) return { string: text }
  return inputKind === 'integer' && Number.isInteger(n) ? { integer: n } : { double: n }
}

async function refreshTry() {
  const out = $('try-output')
  const detail = $('try-detail')
  out.className = 'try-out'
  if (!runner) {
    out.textContent = '–'
    detail.textContent = 'Results appear after the first build.'
    return
  }
  const problem = runner.bind(attrValues)
  if (problem) {
    out.className = 'try-out error'
    out.textContent = 'not run'
    detail.textContent = problem
    return
  }
  const input = parseInput($<HTMLInputElement>('try-input').value)
  const r = await runner.evaluate(input)
  if (r.error) {
    out.className = 'try-out error'
    out.textContent = 'stopped'
    detail.textContent = r.error
  } else {
    const sample = r.value !== null && !isInvalid(r.value)
    out.className = r.value === null ? 'try-out none' : sample ? 'try-out' : 'try-out invalid'
    out.textContent = valueText(r.value) + (sample && contract.output_unit_name ? ` ${shortUnit(contract.output_unit_name)}` : '')
    detail.textContent = r.logs.length
      ? `log: ${r.logs.join(' · ')}`
      : r.value === null
        ? 'The function returned no value for this input.'
        : sample
          ? ''
          : "The function returned Invalid(): the value can't be computed for this input."
  }
  $<HTMLButtonElement>('save-example').disabled = !!r.error || input === null
}

async function refreshCurve() {
  const svg = $('curve') as unknown as SVGSVGElement
  const empty = $('curve-empty')
  const numericOut = ['DOUBLE', 'INTEGER'].includes(contract.output_type)
  if (!numericOut || inputKind === 'string' || inputKind === 'boolean') {
    svg.innerHTML = ''
    empty.textContent = 'The curve needs number inputs and a number output. Use Try it and the examples instead.'
    return
  }
  if (!runner) {
    empty.textContent = 'The curve appears after the first build.'
    return
  }
  if (runner.bind(attrValues)) {
    svg.innerHTML = ''
    empty.textContent = 'Set the required attributes under Try it to draw the curve.'
    return
  }
  empty.textContent = ''
  const r = range ?? defaultRange()
  const points: CurvePoint[] = []
  let firstError = ''
  for (let i = 0; i < CURVE_POINTS; i++) {
    const x = r.from + ((r.to - r.from) * i) / (CURVE_POINTS - 1)
    const res = await runner.evaluate(inputKind === 'integer' ? { integer: Math.round(x) } : { double: x })
    points.push({ x, y: numberOf(res.value), error: !!res.error, invalid: isInvalid(res.value) })
    firstError ||= res.error ?? ''
  }
  if (points.every(p => p.error)) {
    svg.innerHTML = ''
    $('curve-hidden').textContent = ''
    empty.textContent = `The function stopped at every input in this range: ${firstError.replace(/^function stopped: /, '')}`
    return
  }
  const same = JSON.stringify(sortKeys(attrValues))
  const examples: ExampleMark[] = []
  let otherAttrs = 0
  for (const [i, c] of tests.entries()) {
    const x = numberOf(c.input)
    if (x === undefined || x < r.from || x > r.to || c.want_error) continue
    if (JSON.stringify(sortKeys(defaultAttributes(contract.attributes ?? [], c.attributes))) !== same) {
      otherAttrs++
      continue
    }
    examples.push({ name: c.name, x, y: numberOf(c.want), invalid: isInvalid(c.want), pass: report?.[i]?.pass })
  }
  $('curve-hidden').textContent = otherAttrs ? `${plural(otherAttrs, 'example')} with other attribute values not shown.` : ''
  const unit = (u?: string) => (u ? ` (${shortUnit(u)})` : '')
  drawCurve(svg, {
    points,
    examples,
    xLabel: `input${unit(contract.input_unit_name)}`,
    yLabel: `output${unit(contract.output_unit_name)}`,
    stale: buildKey() !== builtKey
  })
}

function defaultRange(): { from: number; to: number } {
  const xs = tests.flatMap(c => {
    const n = numberOf(c.input)
    return n === undefined ? [] : [n]
  })
  let from = xs.length ? Math.min(...xs) : 0
  let to = xs.length ? Math.max(...xs) : 10
  if (from === to) [from, to] = [from - 1, to + 1]
  const pad = (to - from) * 0.15
  from = from >= 0 && from - pad < 0 ? 0 : from - pad
  to += pad
  return { from: Number(from.toPrecision(3)), to: Number(to.toPrecision(3)) }
}

function showRange() {
  const r = range ?? defaultRange()
  $<HTMLInputElement>('range-from').value = String(r.from)
  $<HTMLInputElement>('range-to').value = String(r.to)
}

for (const id of ['range-from', 'range-to']) {
  $(id).addEventListener('change', () => {
    const from = Number($<HTMLInputElement>('range-from').value)
    const to = Number($<HTMLInputElement>('range-to').value)
    if (Number.isFinite(from) && Number.isFinite(to) && to > from) {
      range = { from, to }
      void refreshCurve()
    }
  })
}

$('try-input').addEventListener('input', () => void refreshTry())

$('save-example').addEventListener('click', async () => {
  if (!runner) return
  const text = $<HTMLInputElement>('try-input').value
  const input = parseInput(text)
  const r = await runner.evaluate(input)
  if (r.error || input === null) return
  const attrs = Object.fromEntries(Object.entries(attrValues).filter(([, v]) => v !== undefined)) as Record<string, AttrValue>
  tests = [...tests, { name: `${valueText(input)} gives ${valueText(r.value)}`, input, attributes: attrs, want: r.value, tolerance: 1e-9 }]
  showExamples()
  selectTab('examples')
  scheduleCheck(0)
})

function showTryAttributes() {
  const box = $('try-attrs')
  box.replaceChildren()
  for (const d of contract.attributes ?? []) {
    const id = `attr-${d.name}`
    const label = el('label', { for: id, title: d.required ? 'required' : 'optional' }, accessorName(d.name) + (d.required ? '' : '?'))
    const input = el('input', { id, spellcheck: 'false' }) as HTMLInputElement
    const v = attrValues[d.name]
    input.placeholder = d.required ? 'required' : 'not set'
    if (v) input.value = 'double' in v ? String(v.double) : 'value' in v ? String(v.value) : 'boolean' in v ? String(v.boolean) : v.string
    if (d.kind === 'value_with_unit') input.title = `in ${d.unit_name}`
    input.addEventListener('input', () => {
      attrValues[d.name] = parseAttr(d, input.value)
      void refreshTry()
      void refreshCurve()
    })
    box.append(label, input)
  }
}

function parseAttr(d: AttributeDecl, text: string): AttrValue | undefined {
  const t = text.trim()
  if (t === '') return undefined
  switch (d.kind) {
    case 'string_value':
      return { string: text }
    case 'boolean_value':
      return { boolean: t === 'true' }
    case 'value_with_unit':
      return { value: Number(t), unit: d.unit_name ?? '' }
    default:
      return { double: Number(t) }
  }
}

// ---- contract form ----------------------------------------------------------

function showContract() {
  $<HTMLSelectElement>('output-type').value = contract.output_type
  $<HTMLInputElement>('input-unit').value = contract.input_unit_name ?? ''
  $<HTMLInputElement>('output-unit').value = contract.output_unit_name ?? ''
  const list = $('attributes')
  list.replaceChildren()
  for (const [i, a] of (contract.attributes ?? []).entries()) {
    const li = el('li')
    const name = el('input', { value: a.name, 'aria-label': 'Attribute name', spellcheck: 'false' }) as HTMLInputElement
    const remove = el('button', { type: 'button', class: 'remove', 'aria-label': `Remove ${a.name}` }, '×')
    const kind = el('select', { 'aria-label': 'Kind' }) as HTMLSelectElement
    for (const [k, label] of [
      ['double_value', 'number'],
      ['value_with_unit', 'number with unit'],
      ['boolean_value', 'true/false'],
      ['string_value', 'text']
    ]) {
      kind.append(el('option', { value: k }, label))
    }
    kind.value = a.kind
    const unit = el('input', { value: a.unit_name ?? '', placeholder: 'unit', 'aria-label': 'Unit', spellcheck: 'false' }) as HTMLInputElement
    unit.hidden = a.kind !== 'value_with_unit'
    const req = el('input', { type: 'checkbox', 'aria-label': 'Required' }) as HTMLInputElement
    req.checked = !!a.required
    const row2 = el('div', { class: 'row2' }, kind, unit, el('label', {}, req, ' required'))
    const accessor = el('div', { class: 'accessor' }, `ctx.Attributes.${accessorName(a.name)}()`)
    li.append(name, remove, row2, accessor)
    list.append(li)

    const update = () => {
      const attrs = [...(contract.attributes ?? [])]
      const old = attrs[i].name
      attrs[i] = { name: name.value.trim(), kind: kind.value as AttrKind, required: req.checked, ...(kind.value === 'value_with_unit' ? { unit_name: unit.value.trim() } : {}) }
      unit.hidden = kind.value !== 'value_with_unit'
      accessor.textContent = `ctx.Attributes.${accessorName(name.value.trim())}()`
      if (old !== attrs[i].name) {
        attrValues[attrs[i].name] = attrValues[old]
        delete attrValues[old]
      }
      void contractChanged({ ...contract, attributes: attrs }, false)
    }
    name.addEventListener('change', update)
    kind.addEventListener('change', update)
    unit.addEventListener('change', update)
    req.addEventListener('change', update)
    remove.addEventListener('click', () => {
      const attrs = (contract.attributes ?? []).filter((_, j) => j !== i)
      void contractChanged({ ...contract, attributes: attrs }, true)
    })
  }
}

function readContractFields(): Contract {
  const c: Contract = { ...contract, output_type: $<HTMLSelectElement>('output-type').value as OutputType }
  const iu = $<HTMLInputElement>('input-unit').value.trim()
  const ou = $<HTMLInputElement>('output-unit').value.trim()
  if (iu) c.input_unit_name = iu
  else delete c.input_unit_name
  if (ou) c.output_unit_name = ou
  else delete c.output_unit_name
  return c
}

for (const id of ['output-type', 'input-unit', 'output-unit']) {
  $(id).addEventListener('change', () => void contractChanged(readContractFields(), false))
}

$('add-attr').addEventListener('click', () => {
  const attrs = [...(contract.attributes ?? [])]
  let n = attrs.length + 1
  while (attrs.some(a => a.name === `coefficient_${n}`)) n++
  attrs.push({ name: `coefficient_${n}`, kind: 'double_value', required: true })
  void contractChanged({ ...contract, attributes: attrs }, true)
})

async function fetchPrelude(c: Contract): Promise<PreludeResponse> {
  try {
    const http = await fetch('/api/prelude', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(c)
    })
    if (!http.ok) return { error: (await http.text()).trim() || `the server returned ${http.status}` }
    return await http.json()
  } catch (err) {
    return { error: err instanceof Error ? err.message : String(err) }
  }
}

async function contractChanged(next: Contract, redrawForm: boolean) {
  contract = next
  if (redrawForm) showContract()
  const res = await fetchPrelude(contract)
  if (res.error || !res.author_file || !res.prelude || !res.profile) {
    contractOK = false
    $('contract-error').textContent = `The contract can't be used yet: ${res.error || 'the server did not return a prelude'}`
    lamp('check', 'fail', 'fix the contract first')
    return
  }
  contractOK = true
  $('contract-error').textContent = ''
  const set = await checker.setPrelude(res.author_file, res.prelude, res.profile)
  if (set.error) {
    contractOK = false
    $('contract-error').textContent = `The contract can't be used yet: ${set.error}`
    lamp('check', 'fail', 'fix the contract first')
    return
  }
  guide = res.guide ?? []
  showGuide()
  attrValues = Object.fromEntries((contract.attributes ?? []).map(d => [d.name, attrValues[d.name] ?? defaultAttributes([d])[d.name]]))
  showTryAttributes()
  runner = undefined
  builtKey = ''
  markStale()
  await runCheck()
}

// ---- guide --------------------------------------------------------------------

function showGuide() {
  const box = $('guide')
  box.replaceChildren()
  for (const s of guide) {
    box.append(el('h4', {}, s.Title))
    for (const e of s.Entries) {
      const insertable = /^(ctx\.[\w.]+(\(\))?|[A-Z]\w*\(\)|math\.\*)$/.test(e.Name)
      const item = el(insertable ? 'button' : 'div', insertable ? { type: 'button', title: 'Insert at the cursor' } : { class: 'guide-entry' }, el('code', {}, e.Name), el('span', {}, e.Help))
      if (insertable) {
        item.addEventListener('click', () => {
          const text = e.Name === 'math.*' ? 'math.' : e.Name
          editor.executeEdits('guide', [{ range: editor.getSelection()!, text }])
          editor.focus()
          if (text.endsWith('.')) editor.trigger('guide', 'editor.action.triggerSuggest', {})
        })
      }
      box.append(item)
    }
  }
}

// ---- library ----------------------------------------------------------------

async function loadLibrary() {
  library = await (await fetch('/api/library')).json()
  const select = $<HTMLSelectElement>('library')
  select.replaceChildren(el('option', { value: '', disabled: '' }, 'A library function…'))
  for (const f of library) select.append(el('option', { value: f.name }, f.name))
  select.addEventListener('change', () => {
    const f = library.find(x => x.name === select.value)
    if (f) void open(f)
  })
  const first = library.find(f => f.name === 'rating-curve') ?? library[0]
  if (first) {
    select.value = first.name
    await open(first)
  }
}

// openProposal loads a generated function. Its examples stay proposed until
// the user accepts each one, as server.md's Accept step says.
async function openProposal(o: Origin) {
  const p = o.proposal
  $<HTMLSelectElement>('library').value = ''
  await open({ name: p.name || 'new-function', summary: p.reason, contract: p.contract!, source: p.source!, tests: p.tests ?? [] }, o)
  for (const c of tests) proposed.add(c)
  showExamples()
  if (tests.length) selectTab('examples')
}

function showOrigin() {
  const box = $('origin')
  box.hidden = !origin
  if (!origin) return
  const p = origin.proposal
  const what = origin.from === 'code' ? 'your pasted code' : 'your description'
  const stats = `${p.model} · ${plural(p.calls, 'call')} · ${(p.elapsed_ms / 1000).toFixed(0)} s`
  $('origin-text').textContent = p.stopped ? `Written from ${what}, but stopped early: ${p.stopped}. (${stats})` : `Written from ${what}. Review the examples, then the code. (${stats})`
  $('origin-request').textContent = origin.text
  $('origin-notes').replaceChildren(...(p.notes ?? []).map(n => el('li', {}, n)))
  showOriginStale()
}

function showOriginStale() {
  $('origin-stale').hidden = !origin || model.getValue() === origin.proposal.source
}

$('origin-toggle').addEventListener('click', () => {
  const detail = $('origin-detail')
  detail.hidden = !detail.hidden
  $('origin-toggle').setAttribute('aria-expanded', String(!detail.hidden))
  $('origin-toggle').textContent = detail.hidden ? 'Show request' : 'Hide request'
})

async function open(f: LibraryFunction, from?: Origin) {
  origin = from
  proposed = new WeakSet()
  $('fn-title').textContent = f.name
  $('fn-summary').textContent = f.summary
  tests = structuredClone(f.tests ?? [])
  report = undefined
  range = undefined
  const first = tests.find(c => c.input !== null)?.input
  inputKind = first && 'string' in first ? 'string' : first && 'integer' in first ? 'integer' : first && 'boolean' in first ? 'boolean' : 'double'
  attrValues = defaultAttributes(f.contract.attributes ?? [], commonAttributes(tests))
  $<HTMLInputElement>('try-input').value = first ? ('string' in first ? first.string : valueText(first)) : ''
  showRange()
  showExamples()
  contract = structuredClone(f.contract)
  showContract()
  model.setValue(f.source)
  showOrigin()
  await contractChanged(contract, false)
}

// commonAttributes is the attribute set most examples share, so Try it and
// the curve start where the examples are.
function commonAttributes(cs: Case[]): Record<string, AttrValue> | undefined {
  const counts = new Map<string, { n: number; v: Record<string, AttrValue> }>()
  for (const c of cs) {
    if (!c.attributes) continue
    const k = JSON.stringify(sortKeys(c.attributes))
    const e = counts.get(k) ?? { n: 0, v: c.attributes }
    e.n++
    counts.set(k, e)
  }
  return [...counts.values()].sort((a, b) => b.n - a.n)[0]?.v
}

// ---- helpers --------------------------------------------------------------------

function lamp(which: 'check' | 'build' | 'examples', state: 'ok' | 'fail' | 'busy' | 'idle', note: string) {
  const l = $(`lamp-${which}`)
  l.className = `lamp ${state}`
  l.querySelector('.lamp-note')!.textContent = note
}

export function accessorName(name: string): string {
  return name
    .split('_')
    .filter(Boolean)
    .map(p => p[0].toUpperCase() + p.slice(1))
    .join('')
}

function shortUnit(u: string): string {
  return u
    .replace(/\bmeter\b/g, 'm')
    .replace(/\bfoot\b/g, 'ft')
    .replace(/\bsecond\b/g, 's')
    .replace(/\bdegree_Celsius\b|\bdegC\b/g, '°C')
    .replace(/\bdegree_Fahrenheit\b|\bdegF\b/g, '°F')
    .replace(/ \*\* 3/g, '³')
    .replace(/ \*\* 2/g, '²')
    .replace(/ \/ /g, '/')
    .replace(/ \* /g, '·')
}

function plural(n: number, word: string) {
  return `${n} ${word}${n === 1 ? '' : 's'}`
}

function sortKeys<T extends object>(o: T): T {
  return Object.fromEntries(Object.entries(o).sort(([a], [b]) => a.localeCompare(b))) as T
}

function base64Bytes(b64: string): Uint8Array {
  return Uint8Array.from(atob(b64), c => c.charCodeAt(0))
}

function el(tag: string, attrs: Record<string, string> = {}, ...children: (Node | string)[]): HTMLElement {
  const e = document.createElement(tag)
  for (const [k, v] of Object.entries(attrs)) e.setAttribute(k, v)
  e.append(...children)
  return e
}

lamp('check', 'busy', 'loading the checker…')
lamp('build', 'idle', '–')
lamp('examples', 'idle', '–')
setupStart(o => void openProposal(o))
void loadLibrary()
