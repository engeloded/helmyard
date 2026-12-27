import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'

// Pin the contract that index.html references the PWA manifest + theme-color.
// vite-plugin-pwa also injects the manifest link via transformIndexHtml at
// build time, but having it in the SOURCE keeps it visible (and testable)
// rather than relying on a build-time side effect. A 404 on /manifest.webmanifest
// in dev is fine — the plugin serves it via a virtual module in dev and writes
// the file at build time.
const indexHtml = readFileSync(resolve(__dirname, '..', '..', 'index.html'), 'utf8')

describe('index.html PWA wiring', () => {
  it('references the manifest', () => {
    expect(indexHtml).toContain('<link rel="manifest" href="/manifest.webmanifest" crossorigin="use-credentials"')
  })

  it('declares the dark theme-color so the Android splash blends into the app shell', () => {
    expect(indexHtml).toContain('<meta name="theme-color" content="#07130b"')
  })

  it('uses viewport-fit=cover so the installable shell fills the device safe area', () => {
    expect(indexHtml).toContain('viewport-fit=cover')
  })
})
