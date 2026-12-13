// The checker runs here, off the main thread: Go's go/types, compiled to
// WebAssembly (wasm/build.sh). The server has already rendered the prelude.
// This worker only checks the author file against those bytes.

declare const self: DedicatedWorkerGlobalScope & {
  Go: new () => { importObject: WebAssembly.Imports; run(i: WebAssembly.Instance): Promise<void> }
  dendra: {
    setPrelude(authorFile: string, prelude: string, profile: string): string
    check(source: string): string
    members(source: string, offset: number): string
    hover(source: string, offset: number): string
  }
}

export type Request =
  | { id: number; op: 'prelude'; authorFile: string; prelude: string; profile: string }
  | { id: number; op: 'check'; source: string }
  | { id: number; op: 'members'; source: string; offset: number }
  | { id: number; op: 'hover'; source: string; offset: number }

export interface Response {
  id: number
  result?: unknown
  error?: string
  ms: number
}

const ready = (async () => {
  const base = self.location.origin
  self.importScripts(`${base}/wasm_exec.js`)
  const go = new self.Go()
  const { instance } = await WebAssembly.instantiateStreaming(fetch(`${base}/check.wasm`), go.importObject)
  void go.run(instance)
})()

self.onmessage = async (e: MessageEvent<Request>) => {
  const req = e.data
  try {
    await ready
    const start = performance.now()
    let result: unknown
    switch (req.op) {
      case 'prelude':
        result = JSON.parse(self.dendra.setPrelude(req.authorFile, req.prelude, req.profile))
        break
      case 'check':
        result = JSON.parse(self.dendra.check(req.source)) ?? []
        break
      case 'members':
        result = JSON.parse(self.dendra.members(req.source, req.offset)) ?? []
        break
      case 'hover':
        result = self.dendra.hover(req.source, req.offset)
        break
    }
    self.postMessage({ id: req.id, result, ms: performance.now() - start } satisfies Response)
  } catch (err) {
    self.postMessage({ id: req.id, error: String(err), ms: 0 } satisfies Response)
  }
}
