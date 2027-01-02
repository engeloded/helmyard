import { describe, it, expect } from 'vitest'
import { pwaConfig, pwaManifest, pwaWorkbox, DARK_BG } from '@/pwa/pwaConfig'

// The PWA config is the load-bearing source of truth for the installable
// shell. These tests pin the invariants the review cares about:
//   - standalone display (installable home-screen app)
//   - icons at both required sizes (192 + 512, regular + maskable)
//   - SPA shell fallback to index.html for client routes
//   - /api/* EXCLUDED from the SPA fallback (API routes are not SPA routes)
//   - no answer of the API is cached
//   - the SW is disabled in `vite dev` (only the built bundle is installable)
describe('pwaConfig', () => {
  it('is registerType:"prompt" (autoUpdate never fires onNeedRefresh, which silently parked every update)', () => {
    expect(pwaConfig.registerType).toBe('prompt')
  })

  it('starts in the dark background of the default palette', () => {
    // editorTheme.test.ts holds the palettes to index.css.
    expect(DARK_BG).toBe('#10192d')
    expect(pwaManifest.theme_color).toBe(DARK_BG)
    expect(pwaManifest.background_color).toBe(DARK_BG)
  })

  it('uses injectManifest strategy so the custom SW owns push + notificationclick', () => {
    // generateSW emits a Workbox-only SW that silently drops Web Push (the
    // daemon sends pushes but nothing calls showNotification). injectManifest
    // lets us ship src/sw.ts with the push + notificationclick handlers G13's
    // cross-device needs-you ping requires.
    expect(pwaConfig.strategies).toBe('injectManifest')
    expect(pwaConfig.filename).toBe('sw.ts')
    expect(pwaConfig.srcDir).toBe('src')
  })

  it('does not auto-inject registration (main.tsx owns the wiring)', () => {
    expect(pwaConfig.injectRegister).toBe(false)
  })

  it('declares a standalone installable manifest with the dark theme color', () => {
    expect(pwaManifest.name).toBe('SessionBay')
    expect(pwaManifest.short_name).toBe('SessionBay')
    expect(pwaManifest.display).toBe('standalone')
    expect(pwaManifest.start_url).toBe('/')
    expect(pwaManifest.scope).toBe('/')
    // The page background at night (#10192d ≈ --background, hsl(221 48% 12%), from src/index.css).
    expect(pwaManifest.theme_color).toBe('#10192d')
    expect(pwaManifest.background_color).toBe('#10192d')
  })

  it('declares 192 + 512 icons in regular and maskable variants', () => {
    const icons = pwaManifest.icons ?? []
    const sizes = icons.map((i) => i.sizes)
    expect(sizes).toContain('192x192')
    expect(sizes).toContain('512x512')
    const maskable = icons.filter((i) => i.purpose === 'maskable')
    // Two maskable variants (192 + 512) so Android adaptive icons render.
    expect(maskable.length).toBe(2)
    expect(maskable.map((i) => i.sizes).sort()).toEqual(['192x192', '512x512'])
  })

  it('falls back to index.html for SPA client routes but denies /api/*', () => {
    expect(pwaWorkbox?.navigateFallback).toBe('index.html')
    const denylist = pwaWorkbox?.navigateFallbackDenylist ?? []
    // The /api denylist pattern must reject any path that starts with /api/.
    const denies = denylist.some((re) => re.test('/api/sessions'))
    expect(denies).toBe(true)
  })

  it('keeps no answer of the API: it would stay on disk after a logout', () => {
    expect(pwaWorkbox?.runtimeCaching).toBeUndefined()
  })

  it('excludes /api/* from the SPA fallback', () => {
    // The daemon's mux already routes /api/* to API handlers (more specific
    // than the catch-all SPA handler), but the denylist is the second line
    // of defense inside the SW itself.
    const deny = pwaWorkbox?.navigateFallbackDenylist ?? []
    expect(deny.some((re) => re.test('/api/notifications/ws'))).toBe(true)
    // The editor's pages are its own.
    expect(['/vscode', '/vscode/', '/vscode/?folder=/tmp', '/vscodes'].map((path) => deny.some((re) => re.test(path)))).toEqual([true, true, true, false])
  })

  it('disables the SW in vite dev (only the built bundle is installable)', () => {
    expect(pwaConfig.devOptions?.enabled).toBe(false)
  })
})
