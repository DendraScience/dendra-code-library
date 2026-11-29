// The response curve: the compiled function swept across an input range,
// drawn as output against input, with the examples on top. A failing
// example sits visibly off the line.

import { formatNumber } from './runner.ts'

export interface CurvePoint {
  x: number
  y?: number // undefined: no value, invalid, or an error
  error?: boolean
  invalid?: boolean
}

export interface ExampleMark {
  name: string
  x: number
  y?: number // expected; undefined when the example expects no value or invalid
  invalid?: boolean
  pass?: boolean
}

export interface CurveData {
  points: CurvePoint[]
  examples: ExampleMark[]
  xLabel: string
  yLabel: string
  stale: boolean
}

const W = 320
const H = 210
const PAD = { left: 46, right: 12, top: 12, bottom: 34 }

export function drawCurve(svg: SVGSVGElement, d: CurveData) {
  const ys = [...d.points.flatMap(p => (p.y === undefined ? [] : [p.y])), ...d.examples.flatMap(e => (e.y === undefined ? [] : [e.y]))]
  const xs = d.points.map(p => p.x)
  svg.setAttribute('viewBox', `0 0 ${W} ${H}`)
  svg.classList.toggle('stale', d.stale)
  if (!xs.length) {
    svg.innerHTML = ''
    return
  }
  let [y0, y1] = ys.length ? [Math.min(...ys), Math.max(...ys)] : [0, 1]
  if (y0 === y1) [y0, y1] = [y0 - 1, y1 + 1]
  const padY = (y1 - y0) * 0.08
  y0 -= padY
  y1 += padY
  const [x0, x1] = [xs[0], xs[xs.length - 1]]
  const sx = (x: number) => PAD.left + ((x - x0) / (x1 - x0 || 1)) * (W - PAD.left - PAD.right)
  const sy = (y: number) => H - PAD.bottom - ((y - y0) / (y1 - y0)) * (H - PAD.top - PAD.bottom)

  const parts: string[] = []
  for (const t of ticks(x0, x1, 5)) {
    parts.push(`<line class="grid" x1="${sx(t)}" x2="${sx(t)}" y1="${PAD.top}" y2="${H - PAD.bottom}"/>`)
    parts.push(`<text class="tick" x="${sx(t)}" y="${H - PAD.bottom + 13}" text-anchor="middle">${formatNumber(t)}</text>`)
  }
  for (const t of ticks(y0, y1, 4)) {
    parts.push(`<line class="grid" x1="${PAD.left}" x2="${W - PAD.right}" y1="${sy(t)}" y2="${sy(t)}"/>`)
    parts.push(`<text class="tick" x="${PAD.left - 5}" y="${sy(t) + 3}" text-anchor="end">${formatNumber(t)}</text>`)
  }
  parts.push(`<text class="axis" x="${(PAD.left + W - PAD.right) / 2}" y="${H - 4}" text-anchor="middle">${esc(d.xLabel)}</text>`)
  parts.push(`<text class="axis" transform="translate(11 ${(PAD.top + H - PAD.bottom) / 2}) rotate(-90)" text-anchor="middle">${esc(d.yLabel)}</text>`)

  // The line breaks wherever the function returns no value or Invalid().
  // Invalid inputs are also marked along the top edge, errors along the bottom.
  let path = ''
  let pen = false
  for (const p of d.points) {
    if (p.y === undefined) {
      pen = false
      continue
    }
    path += `${pen ? 'L' : 'M'}${sx(p.x).toFixed(1)},${sy(p.y).toFixed(1)}`
    pen = true
  }
  parts.push(`<path class="line" d="${path}"/>`)
  for (const p of d.points) {
    if (p.error) parts.push(`<line class="err" x1="${sx(p.x)}" x2="${sx(p.x)}" y1="${H - PAD.bottom - 5}" y2="${H - PAD.bottom}"/>`)
    if (p.invalid) parts.push(`<line class="inv" x1="${sx(p.x)}" x2="${sx(p.x)}" y1="${PAD.top}" y2="${PAD.top + 5}"/>`)
  }
  for (const e of d.examples) {
    const cls = e.pass === undefined ? 'ex' : e.pass ? 'ex pass' : 'ex fail'
    let shape: string
    let note = ''
    if (e.invalid) {
      const [x, y] = [sx(e.x), PAD.top]
      shape = `<path class="${cls}" d="M${x},${y - 5}L${x + 5},${y}L${x},${y + 5}L${x - 5},${y}Z"/>`
      note = ' (expects invalid)'
    } else if (e.y === undefined) {
      const y = H - PAD.bottom
      shape = `<rect class="${cls}" x="${sx(e.x) - 4}" y="${y - 4}" width="8" height="8"/>`
      note = ' (expects no value)'
    } else {
      shape = `<circle class="${cls}" cx="${sx(e.x)}" cy="${sy(e.y)}" r="4.5"/>`
    }
    parts.push(`<g><title>${esc(e.name)}${note}</title>${shape}</g>`)
  }
  svg.innerHTML = parts.join('')
}

function ticks(a: number, b: number, n: number): number[] {
  const span = b - a
  if (!(span > 0)) return [a]
  const step0 = span / n
  const mag = 10 ** Math.floor(Math.log10(step0))
  const step = [1, 2, 5, 10].map(m => m * mag).find(s => s >= step0) ?? step0
  const out: number[] = []
  for (let t = Math.ceil(a / step) * step; t <= b + 1e-9; t += step) out.push(Number(t.toPrecision(12)))
  return out
}

function esc(s: string): string {
  return s.replace(/[&<>"]/g, c => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' })[c]!)
}
