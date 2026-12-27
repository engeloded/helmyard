import { describe, it, expect, beforeEach } from 'vitest'
import { render, screen, fireEvent } from '@testing-library/react'
import { ModeToggle } from '@/components/ui/mode-toggle'
import { ThemeProvider } from '@/components/ui/theme-provider'
import { PALETTES } from '@/lib/palette'

const { dark: DARK_BG, light: LIGHT_BG } = PALETTES.fern

// the static <meta name="theme-color"> in index.html never updated on
// toggle, so a light-mode user kept the dark Android-splash/browser-chrome
// color regardless of their choice. The live meta tag now tracks every theme
// change (click OR mount), from the same tokens pwaConfig.ts declares
// (pwaConfig.test.ts pins the token values themselves). These are end-to-end
// tests through ModeToggle+ThemeProvider together (a click calls setTheme,
// which ThemeProvider's effect turns into the meta update); the sync itself
// is OWNED by ThemeProvider (see themeProvider.test.tsx), not ModeToggle —
// ThemeProvider is the one component mounted unconditionally at the app
// root, so the sync also holds on screens that render before ModeToggle ever
// mounts (e.g. RootLayout's token-gate screen).

function renderToggle(defaultTheme: 'dark' | 'light' = 'dark') {
  return render(
    <ThemeProvider defaultTheme={defaultTheme} storageKey="mode-toggle-test-theme">
      <ModeToggle />
    </ThemeProvider>,
  )
}

function seedMetaThemeColor(initial: string) {
  document.head.querySelectorAll('meta[name="theme-color"]').forEach((el) => el.remove())
  const meta = document.createElement('meta')
  meta.setAttribute('name', 'theme-color')
  meta.setAttribute('content', initial)
  document.head.appendChild(meta)
  return meta
}

describe('ModeToggle — live theme-color meta update', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('updates <meta name="theme-color"> to LIGHT_BG when toggling dark→light', () => {
    seedMetaThemeColor(DARK_BG)
    renderToggle('dark')
    fireEvent.click(screen.getByRole('button', { name: 'Switch to light mode' }))
    expect(document.querySelector('meta[name="theme-color"]')?.getAttribute('content')).toBe(LIGHT_BG)
  })

  it('updates <meta name="theme-color"> to DARK_BG when toggling light→dark', () => {
    seedMetaThemeColor(LIGHT_BG)
    renderToggle('light')
    fireEvent.click(screen.getByRole('button', { name: 'Switch to dark mode' }))
    expect(document.querySelector('meta[name="theme-color"]')?.getAttribute('content')).toBe(DARK_BG)
  })

  it('does not throw when the meta tag is absent (defensive optional chaining)', () => {
    document.head.querySelectorAll('meta[name="theme-color"]').forEach((el) => el.remove())
    renderToggle('dark')
    expect(() =>
      fireEvent.click(screen.getByRole('button', { name: 'Switch to light mode' })),
    ).not.toThrow()
  })

  it('syncs <meta name="theme-color"> to the persisted theme on initial render, before any click', () => {
    // Simulate a returning light-mode user: index.html ships the static dark
    // default, ThemeProvider restores "light" from localStorage on mount —
    // the meta tag must already read LIGHT_BG once mounted, with no toggle.
    seedMetaThemeColor(DARK_BG)
    renderToggle('light')
    expect(document.querySelector('meta[name="theme-color"]')?.getAttribute('content')).toBe(LIGHT_BG)
  })

  it('syncs <meta name="theme-color"> to a persisted dark theme on initial render too', () => {
    seedMetaThemeColor(LIGHT_BG)
    renderToggle('dark')
    expect(document.querySelector('meta[name="theme-color"]')?.getAttribute('content')).toBe(DARK_BG)
  })
})

// ModeToggle hardcoded `w-full` — a vertical-nav leftover that
// distorted its sizing in the header/overflow-Sheet row usages (callers size
// it, not the toggle itself); and its two icons carried asymmetric color
// classes (Moon forced `text-foreground`, Sun did not), a stray inconsistency
// with no design intent behind it. Both are pinned here so they don't regress.
describe('ModeToggle — sizing + icon-color symmetry', () => {
  it('does not render with a w-full class (callers size it)', () => {
    renderToggle('dark')
    const btn = screen.getByRole('button', { name: 'Switch to light mode' })
    expect(btn.className.split(/\s+/)).not.toContain('w-full')
  })

  it('neither the Sun nor the Moon icon forces an explicit text-foreground override (symmetric coloring)', () => {
    // Two independent renders (not a rerender of the same tree) — each theme
    // gets its own container so both icons are queried unambiguously.
    const dark = renderToggle('dark')
    // Dark theme renders the Sun icon (click target: switch to light).
    const sunIcon = dark.getByRole('button', { name: 'Switch to light mode' }).querySelector('svg')
    expect(sunIcon?.getAttribute('class') ?? '').not.toContain('text-foreground')

    const light = render(
      <ThemeProvider defaultTheme="light" storageKey="mode-toggle-test-theme-2">
        <ModeToggle />
      </ThemeProvider>,
    )
    const moonIcon = light.getByRole('button', { name: 'Switch to dark mode' }).querySelector('svg')
    expect(moonIcon?.getAttribute('class') ?? '').not.toContain('text-foreground')
  })
})
