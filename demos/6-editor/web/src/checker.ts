// The main-thread side of the checker worker. Monaco counts UTF-16 code
// units; Go counts bytes, so offsets are converted here.

import type { Request, Response } from './checker.worker.ts'
import type { Diagnostic, Member } from './types.ts'

type Op = Request['op']

export class Checker {
  private worker = new Worker(new URL('./checker.worker.ts', import.meta.url))
  private seq = 0
  private pending = new Map<number, (r: Response) => void>()

  constructor() {
    this.worker.onmessage = (e: MessageEvent<Response>) => {
      this.pending.get(e.data.id)?.(e.data)
      this.pending.delete(e.data.id)
    }
  }

  private send<T>(op: Op, fields: Record<string, unknown>): Promise<{ result: T; ms: number }> {
    const id = ++this.seq
    return new Promise((resolve, reject) => {
      this.pending.set(id, r => (r.error ? reject(new Error(r.error)) : resolve({ result: r.result as T, ms: r.ms })))
      this.worker.postMessage({ id, op, ...fields })
    })
  }

  // setPrelude installs the prelude the server rendered. The checker does
  // not render one, and it does not return the author guide.
  async setPrelude(authorFile: string, prelude: string, profile: string): Promise<{ error?: string }> {
    return (await this.send<{ error?: string }>('prelude', { authorFile, prelude, profile })).result
  }

  check(source: string): Promise<{ result: Diagnostic[]; ms: number }> {
    return this.send<Diagnostic[]>('check', { source })
  }

  async members(source: string, utf16Offset: number): Promise<Member[]> {
    return (await this.send<Member[]>('members', { source, offset: byteOffset(source, utf16Offset) })).result
  }

  async hover(source: string, utf16Offset: number): Promise<string> {
    return (await this.send<string>('hover', { source, offset: byteOffset(source, utf16Offset) })).result
  }
}

const encoder = new TextEncoder()

export function byteOffset(text: string, utf16Offset: number): number {
  return encoder.encode(text.slice(0, utf16Offset)).length
}
