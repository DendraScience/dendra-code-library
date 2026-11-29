// The Start from dialog: a description or pasted code goes to the generator
// (demo 4) on the server, which streams its steps and then a proposal. A
// function proposal opens in the editor; the no-code answers are shown here.

import { formatNumber } from './runner.ts'
import type { Origin, Proposal } from './types.ts'

type From = Origin['from']

const copy: Record<From, { title: string; lede: string; placeholder: string; samples: [string, string][] }> = {
  description: {
    title: 'Start from a description',
    lede: 'Say what the function should do in your own words. Name the coefficients that change from one datastream to the next, and give any numbers you know. Examples are written from your words first, then the code is written and checked against them.',
    placeholder: 'e.g. Discharge in m³/s from stage in metres, using a power-law rating curve Cr × (stage − zero_flow)^exponent. No value below zero flow.',
    samples: [
      ['Rating curve', 'Discharge in m³/s from stream stage in metres with a power-law rating curve: Cr × (stage − zero_flow) ^ exponent. Below zero flow there is no discharge, so return no value.'],
      ['Humidity cap', 'Relative humidity in percent. Readings a little over 100 are sensor noise: report 100. Above 108 the sensor is wet or broken: no value.'],
      ['Inches to mm', 'Convert rainfall from inches to millimetres.']
    ]
  },
  code: {
    title: 'Start from pasted code',
    lede: 'Paste a Python function that turns one reading into one value. Its first parameter is the reading; any others become attributes you set on each datastream. It is translated, never run.',
    placeholder: 'def pressure(v):\n    return v / 0.59 + 903',
    samples: [
      ['GOES pressure', '# The GOES transmitter packs barometric pressure as (hPa - 903) * 0.59.\ndef unpack_pressure(v):\n    return v / 0.59 + 903'],
      ['Rating curve', 'def discharge(stage, Cr, zero_flow, exponent):\n    if stage < zero_flow:\n        return None\n    return Cr * (stage - zero_flow) ** exponent'],
      ['°F to °C', 'def to_celsius(f):\n    return (f - 32) * 5 / 9']
    ]
  }
}

const steps: Record<string, string> = {
  plan: 'Deciding what is needed',
  tests: 'Writing examples from your request (without seeing any code)',
  code: 'Writing the code and checking it against the examples',
  script: 'Writing a test script'
}

const $ = <T extends HTMLElement = HTMLElement>(id: string) => document.getElementById(id) as T

export function setupStart(open: (origin: Origin) => void) {
  const dialog = $<HTMLDialogElement>('start-dialog')
  const text = $<HTMLTextAreaElement>('start-text')
  const go = $<HTMLButtonElement>('start-go')
  const close = $<HTMLButtonElement>('start-close')
  const list = $('start-steps')
  const result = $('start-result')
  const error = $('start-error')
  const drafts: Record<From, string> = { description: '', code: '' }
  let from: From = 'description'
  let running: AbortController | undefined
  let timer = 0

  void fetch('/api/config')
    .then(r => r.json())
    .then((c: { generate: boolean; model: string; reason: string }) => {
      for (const id of ['start-description', 'start-code']) {
        const b = $<HTMLButtonElement>(id)
        b.disabled = !c.generate
        b.title = c.generate ? `Writes a function with ${c.model}` : `Generation is off on this server: ${c.reason}`
      }
      $('start-model').textContent = c.generate ? c.model : ''
    })

  const show = (f: From) => {
    drafts[from] = text.value
    from = f
    const c = copy[f]
    $('start-title').textContent = c.title
    $('start-lede').textContent = c.lede
    text.placeholder = c.placeholder
    text.value = drafts[f]
    text.classList.toggle('code', f === 'code')
    const samples = $('start-samples')
    samples.replaceChildren(
      ...c.samples.map(([label, value]) => {
        const b = document.createElement('button')
        b.type = 'button'
        b.className = 'sample'
        b.textContent = label
        b.addEventListener('click', () => {
          text.value = value
          text.focus()
        })
        return b
      })
    )
    reset()
    dialog.showModal()
    text.focus()
  }

  const reset = () => {
    list.hidden = true
    list.replaceChildren()
    result.hidden = true
    result.replaceChildren()
    error.textContent = ''
    setRunning(false)
  }

  const setRunning = (on: boolean) => {
    text.disabled = on
    go.disabled = on
    go.textContent = on ? 'Writing…' : 'Write the function'
    close.textContent = on ? 'Stop' : 'Cancel'
    if (!on) {
      clearInterval(timer)
      running = undefined
      list.querySelector('.now')?.classList.remove('now')
    }
  }

  // step adds a line for a step starting, or counts a repeat of the last one.
  const step = (name: string, started: number) => {
    const last = list.lastElementChild as HTMLLIElement | null
    if (last?.dataset.step === name) {
      const n = Number(last.dataset.n) + 1
      last.dataset.n = String(n)
      last.firstChild!.textContent = `${steps[name] ?? name} (try ${n}) `
      return
    }
    last?.classList.remove('now')
    const li = document.createElement('li')
    li.dataset.step = name
    li.dataset.n = '1'
    li.className = 'now'
    li.append(`${steps[name] ?? name} `, Object.assign(document.createElement('span'), { className: 't' }))
    list.append(li)
    const t = li.querySelector('.t')!
    clearInterval(timer)
    const t0 = performance.now()
    timer = window.setInterval(() => {
      t.textContent = `${Math.round((performance.now() - t0) / 1000)} s · ${Math.round((performance.now() - started) / 1000)} s in all`
    }, 500)
  }

  const run = async () => {
    const request = text.value.trim()
    if (!request) {
      error.textContent = from === 'code' ? 'Paste some code first.' : 'Write a description first.'
      return
    }
    reset()
    setRunning(true)
    list.hidden = false
    const ctl = new AbortController()
    running = ctl
    const started = performance.now()
    try {
      const res = await fetch('/api/generate', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ from, text: request }),
        signal: ctl.signal
      })
      if (!res.ok) throw new Error((await res.text()).trim())
      let proposal: Proposal | undefined
      for await (const e of lines(res.body!)) {
        if (e.step) step(e.step, started)
        if (e.error) throw new Error(e.error)
        if (e.proposal) proposal = e.proposal
      }
      if (!proposal) throw new Error('The server stopped without a proposal.')
      setRunning(false)
      finish({ from, text: request, proposal })
    } catch (err) {
      setRunning(false)
      error.textContent = ctl.signal.aborted ? 'Stopped. Nothing was changed.' : `Couldn't write the function: ${(err as Error).message}`
    }
  }

  const finish = (origin: Origin) => {
    const p = origin.proposal
    if (p.kind === 'function' && p.source && p.contract) {
      dialog.close()
      open(origin)
      return
    }
    const para = (s: string) => Object.assign(document.createElement('p'), { textContent: s })
    result.hidden = false
    close.textContent = 'Close'
    switch (p.kind) {
      case 'unit_setting': {
        const s = p.setting!
        result.append(
          para('No code needed. This is a unit conversion Dendra already does.'),
          para(`On the field mapping, set the input unit to ${s.input_unit}. On the datastream, set the unit to ${s.datastream_unit}.`),
          para(`Check: ${s.datastream_unit} = ${s.input_unit} × ${formatNumber(s.scale)}${s.offset ? ` + ${formatNumber(s.offset)}` : ''}.`)
        )
        break
      }
      case 'coalesce':
        result.append(
          para('No code needed. Map these fields to the output in this order; the first one with a value is used:'),
          para(p.fields!.join(', '))
        )
        break
      case 'refuse':
        result.append(para('This can’t be a function that works on one reading at a time.'), para(p.reason))
        break
      default:
        result.append(para(p.stopped ? `Stopped before any code was written: ${p.stopped}` : p.reason))
    }
    for (const n of p.notes ?? []) result.append(para(`Note: ${n}`))
  }

  $('start-description').addEventListener('click', () => show('description'))
  $('start-code').addEventListener('click', () => show('code'))
  $('start-form').addEventListener('submit', e => {
    e.preventDefault()
    void run()
  })
  text.addEventListener('keydown', e => {
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) void run()
  })
  close.addEventListener('click', () => (running ? running.abort() : dialog.close()))
  dialog.addEventListener('cancel', e => {
    if (running) {
      e.preventDefault()
      running.abort()
    }
  })
  dialog.addEventListener('close', () => {
    drafts[from] = text.value
  })
}

interface Event {
  step?: string
  proposal?: Proposal
  error?: string
}

// lines reads a stream of JSON objects, one per line.
async function* lines(body: ReadableStream<Uint8Array>): AsyncGenerator<Event> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let buf = ''
  for (;;) {
    const { value, done } = await reader.read()
    buf += decoder.decode(value, { stream: !done })
    let i
    while ((i = buf.indexOf('\n')) >= 0) {
      const line = buf.slice(0, i).trim()
      buf = buf.slice(i + 1)
      if (line) yield JSON.parse(line) as Event
    }
    if (done) break
  }
  if (buf.trim()) yield JSON.parse(buf) as Event
}
