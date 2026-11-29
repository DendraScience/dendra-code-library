// A browser host for a compiled record_evaluate module: the same ABI as
// lib/host (guest-abi.md), written against WebAssembly in the page. The
// server compiles; the browser runs the module, so Try it and the response
// curve answer without a round trip.

import type { AttrValue, AttributeDecl, Contract, Value } from './types.ts'

const fieldType = { BOOLEAN: 1, INTEGER: 2, DOUBLE: 3, STRING: 4, DATE: 5, TIME: 6, DATETIME: 7 } as const
const attrKind = { boolean_value: 1, double_value: 2, string_value: 3, value_with_unit: 6 } as const

const IN = { type: 0, strLen: 4, bits: 8, num: 16, time: 24 }
const OUT = { bits: 0, num: 8, strLen: 16 }
const SPECIAL_INVALID = 1n
const SLOT = { size: 32, kind: 0, strOff: 4, num0: 8, num1: 16, strLen: 24, unitLen: 28 }
const IN_STR_CAP = 4096
const OUT_STR_CAP = 4096
const ATTR_STR_CAP = 8192
const LOG_CAP = 1024

export interface Result {
  value: Value
  error?: string
  logs: string[]
}

interface Exports {
  memory: WebAssembly.Memory
  _initialize?: () => void
  dendra_abi(): number
  dendra_profile(): number
  dendra_in(): number
  dendra_in_str(): number
  dendra_out(): number
  dendra_out_str(): number
  dendra_attr(): number
  dendra_attr_len(): number
  dendra_attr_str(): number
  evaluate(): number
}

const utf8 = new TextEncoder()
const fromUtf8 = new TextDecoder()

export class Runner {
  private ex!: Exports
  private ptr = { in: 0, inStr: 0, out: 0, outStr: 0, attr: 0, attrStr: 0 }
  private logs: string[] = []
  private lastTrap = ''
  private slots = new Uint8Array(0)
  private strArea = new Uint8Array(0)

  private constructor(
    private module: WebAssembly.Module,
    private contract: Contract
  ) {}

  static async load(wasm: Uint8Array, contract: Contract): Promise<Runner> {
    const r = new Runner(await WebAssembly.compile(wasm as BufferSource), contract)
    await r.start()
    return r
  }

  private async start() {
    const instance = await WebAssembly.instantiate(this.module, {
      env: {
        log: (ptr: number, n: number) => {
          const line = fromUtf8.decode(new Uint8Array(this.ex.memory.buffer, ptr, Math.min(n, LOG_CAP)))
          if (line.startsWith('trap: ')) this.lastTrap = line.slice(6)
          else this.logs.push(line)
        }
      }
    })
    this.ex = instance.exports as unknown as Exports
    this.ex._initialize?.()
    if (this.ex.dendra_abi() !== 1) throw new Error(`module ABI is ${this.ex.dendra_abi()}; this host speaks 1`)
    if (this.ex.dendra_profile() !== 1) throw new Error('module is not a record_evaluate function')
    const n = this.ex.dendra_attr_len()
    if (n !== (this.contract.attributes ?? []).length) throw new Error(`module has ${n} attribute slots; the contract declares ${this.contract.attributes?.length ?? 0}`)
    this.ptr = {
      in: this.ex.dendra_in(),
      inStr: this.ex.dendra_in_str(),
      out: this.ex.dendra_out(),
      outStr: this.ex.dendra_out_str(),
      attr: this.ex.dendra_attr(),
      attrStr: this.ex.dendra_attr_str()
    }
    this.writeAttributes()
  }

  // bind writes attribute values into the module. It returns the problem
  // the query planner would report, or undefined.
  bind(values: Record<string, AttrValue | undefined>): string | undefined {
    const decls = this.contract.attributes ?? []
    const slots = new Uint8Array(decls.length * SLOT.size)
    const dv = new DataView(slots.buffer)
    const area: number[] = []
    for (const [i, d] of decls.entries()) {
      const v = values[d.name]
      if (v === undefined) {
        if (d.required) return `attribute "${d.name}" is required by the function and has no value`
        continue
      }
      const base = i * SLOT.size
      const kind = attrKind[d.kind]
      dv.setInt32(base + SLOT.kind, kind, true)
      if (d.kind === 'boolean_value' && 'boolean' in v) dv.setFloat64(base + SLOT.num0, v.boolean ? 1 : 0, true)
      else if (d.kind === 'double_value' && 'double' in v) dv.setFloat64(base + SLOT.num0, v.double, true)
      else if (d.kind === 'value_with_unit' && 'value' in v) {
        dv.setFloat64(base + SLOT.num0, v.value, true)
        const unit = utf8.encode(v.unit)
        dv.setInt32(base + SLOT.strOff, area.length, true)
        dv.setInt32(base + SLOT.unitLen, unit.length, true)
        area.push(...unit)
      } else if (d.kind === 'string_value' && 'string' in v) {
        const s = utf8.encode(v.string)
        dv.setInt32(base + SLOT.strOff, area.length, true)
        dv.setInt32(base + SLOT.strLen, s.length, true)
        area.push(...s)
      } else return `attribute "${d.name}" has the wrong kind of value for a ${d.kind}`
    }
    if (area.length > ATTR_STR_CAP) return `attribute text is over ${ATTR_STR_CAP} bytes`
    this.slots = slots
    this.strArea = new Uint8Array(area)
    this.writeAttributes()
    return undefined
  }

  private writeAttributes() {
    const mem = new Uint8Array(this.ex.memory.buffer)
    mem.set(this.slots, this.ptr.attr)
    mem.fill(0, this.ptr.attrStr, this.ptr.attrStr + ATTR_STR_CAP)
    mem.set(this.strArea, this.ptr.attrStr)
  }

  // evaluate calls the function once. A trap restarts the instance, with
  // the same attributes, so the next call works.
  async evaluate(input: Value, timeUnixMilli = 0): Promise<Result> {
    this.logs = []
    if (input === null) return { value: null, error: "a record function is never called without a sample, so the input can't be Null()", logs: [] }
    if ('special' in input) return { value: null, error: "a record function reads from a table, which never stores Invalid(), so the input can't be Invalid()", logs: [] }
    const dv = new DataView(this.ex.memory.buffer)
    const h = this.ptr.in
    dv.setInt32(h + IN.strLen, 0, true)
    dv.setBigInt64(h + IN.bits, 0n, true)
    dv.setFloat64(h + IN.num, 0, true)
    dv.setBigInt64(h + IN.time, BigInt(timeUnixMilli), true)
    if ('double' in input) {
      dv.setInt32(h + IN.type, fieldType.DOUBLE, true)
      dv.setFloat64(h + IN.num, input.double, true)
    } else if ('integer' in input) {
      dv.setInt32(h + IN.type, fieldType.INTEGER, true)
      dv.setBigInt64(h + IN.bits, BigInt(Math.trunc(input.integer)), true)
    } else if ('boolean' in input) {
      dv.setInt32(h + IN.type, fieldType.BOOLEAN, true)
      dv.setBigInt64(h + IN.bits, input.boolean ? 1n : 0n, true)
    } else if ('string' in input) {
      const s = utf8.encode(input.string)
      if (s.length > IN_STR_CAP) return { value: null, error: `input string is ${s.length} bytes; the limit is ${IN_STR_CAP}`, logs: [] }
      dv.setInt32(h + IN.type, fieldType.STRING, true)
      dv.setInt32(h + IN.strLen, s.length, true)
      new Uint8Array(this.ex.memory.buffer).set(s, this.ptr.inStr)
    } else {
      const [k, v] = Object.entries(input)[0] as [keyof typeof fieldType, number]
      dv.setInt32(h + IN.type, fieldType[k.toUpperCase() as keyof typeof fieldType], true)
      dv.setBigInt64(h + IN.bits, BigInt(v), true)
    }

    let ok: number
    try {
      ok = this.ex.evaluate()
    } catch (err) {
      const reason = this.lastTrap || (String(err).includes('unreachable') ? `the code panicked (${err})` : String(err))
      this.lastTrap = ''
      const logs = this.logs
      await this.start()
      return { value: null, error: `function stopped: ${reason}`, logs }
    }
    if (ok === 0) return { value: null, logs: this.logs }
    const out = new DataView(this.ex.memory.buffer)
    const o = this.ptr.out
    if (ok === 2) {
      const kind = out.getBigInt64(o + OUT.bits, true)
      if (kind === SPECIAL_INVALID) return { value: { special: 'invalid' }, logs: this.logs }
      return { value: null, error: `evaluate returned special value ${kind}, which this host doesn't know`, logs: this.logs }
    }
    if (ok !== 1) return { value: null, error: `evaluate returned ${ok}; want 0, 1, or 2`, logs: this.logs }
    switch (this.contract.output_type) {
      case 'DOUBLE': {
        const v = out.getFloat64(o + OUT.num, true)
        if (!Number.isFinite(v)) return { value: null, error: "the function returned NaN or Inf; return Null() for no sample, or Invalid() when the value can't be computed", logs: this.logs }
        return { value: { double: v }, logs: this.logs }
      }
      case 'STRING': {
        const n = out.getInt32(o + OUT.strLen, true)
        if (n < 0 || n > OUT_STR_CAP) return { value: null, error: `output string length ${n} is over the cap`, logs: this.logs }
        return { value: { string: fromUtf8.decode(new Uint8Array(this.ex.memory.buffer, this.ptr.outStr, n)) }, logs: this.logs }
      }
      case 'BOOLEAN':
        return { value: { boolean: out.getBigInt64(o + OUT.bits, true) !== 0n }, logs: this.logs }
      case 'INTEGER':
        return { value: { integer: Number(out.getBigInt64(o + OUT.bits, true)) }, logs: this.logs }
      default: {
        const key = this.contract.output_type.toLowerCase() as 'date' | 'time' | 'datetime'
        return { value: { [key]: Number(out.getBigInt64(o + OUT.bits, true)) } as Value, logs: this.logs }
      }
    }
  }
}

// defaultAttributes picks values for Try it: the first example's, else a
// neutral 1 for numbers.
export function defaultAttributes(decls: AttributeDecl[], example?: Record<string, AttrValue>): Record<string, AttrValue | undefined> {
  const out: Record<string, AttrValue | undefined> = {}
  for (const d of decls) {
    const v = example?.[d.name]
    if (v) out[d.name] = v
    else if (!d.required) out[d.name] = undefined
    else if (d.kind === 'value_with_unit') out[d.name] = { value: 1, unit: d.unit_name ?? '' }
    else if (d.kind === 'boolean_value') out[d.name] = { boolean: false }
    else if (d.kind === 'string_value') out[d.name] = { string: '' }
    else out[d.name] = { double: 1 }
  }
  return out
}

export function isInvalid(v: Value): boolean {
  return v !== null && 'special' in v && v.special === 'invalid'
}

export function numberOf(v: Value): number | undefined {
  if (v === null) return undefined
  if ('double' in v) return v.double
  if ('integer' in v) return v.integer
  return undefined
}

export function valueText(v: Value): string {
  if (v === null) return 'no value'
  if ('special' in v) return 'invalid'
  if ('double' in v) return formatNumber(v.double)
  if ('integer' in v) return String(v.integer)
  if ('boolean' in v) return String(v.boolean)
  if ('string' in v) return JSON.stringify(v.string)
  const [k, n] = Object.entries(v)[0]
  return `${k} ${new Date(n as number).toISOString()}`
}

export function formatNumber(n: number): string {
  if (n === 0) return '0'
  const a = Math.abs(n)
  if (a >= 1e6 || a < 1e-4) return n.toExponential(4)
  return String(Number(n.toPrecision(6)))
}
