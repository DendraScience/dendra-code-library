import { defineConfig } from 'vite'

// In development, Vite serves the editor and sends /api to the Go server.
export default defineConfig({
  server: {
    port: 5186,
    proxy: { '/api': 'http://localhost:8086' }
  },
  // The checker worker is a classic worker so it can importScripts Go's
  // wasm_exec.js.
  worker: { format: 'iife' }
})
