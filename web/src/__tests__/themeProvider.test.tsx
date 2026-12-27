import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { render } from '@testing-library/react'
import { ThemeProvider } from '@/components/ui/theme-provider'
import { PALETTES } from '@/lib/palette'

const { dark: DARK_BG, light: LIGHT_BG } = PALETTES.fern

// Regression: the live <meta name="theme-color"> sync used to live inside
// ModeToggle, which only mounts AFTER RootLayout's token gate passes
// (TokenPrompt renders first for a returning user with no/rejected token —
// see src/routes/RootLayout.tsx). That left every token-gate/login screen
// stuck on index.html's static dark default regardless of the user's
// persisted theme. ThemeProvider is the ONE component mounted
// unconditionally at the app root (src/main.tsx), so it now owns the sync —
// these tests render ThemeProvider WITHOUT ModeToggle (or any consumer) to
// prove the fix does not depend on ModeToggle ever mounting.

function seedMetaThemeColor(initial: string) {
  document.head.querySelectorAll('meta[name="theme-color"]').forEach((el) => el.remove())
  const meta = document.createElement('meta')
  meta.setAttribute('name', 'theme-color')
  meta.setAttribute('content', initial)
  document.head.appendChild(meta)
  return meta
}

function metaContent() {
  return document.querySelector('meta[name="theme-color"]')?.getAttribute('content')
}

describe('ThemeProvider — live theme-color meta sync (no ModeToggle mounted)', () => {
  beforeEach(() => {
    localStorage.clear()
  })

  it('mounts with a persisted "light" theme and the meta already reads LIGHT_BG, with no toggle UI rendered', () => {
    localStorage.setItem('theme-provider-test-persisted-light', 'light')
    seedMetaThemeColor(DARK_BG) // index.html's static dark default
    render(
      <ThemeProvider defaultTheme="dark" storageKey="theme-provider-test-persisted-light">
        <div>token gate placeholder — no ModeToggle here</div>
      </ThemeProvider>,
    )
    expect(metaContent()).toBe(LIGHT_BG)
  })

  it('mounts with a persisted "dark" theme and the meta already reads DARK_BG', () => {
    localStorage.setItem('theme-provider-test-persisted-dark', 'dark')
    seedMetaThemeColor(LIGHT_BG)
    render(
      <ThemeProvider defaultTheme="light" storageKey="theme-provider-test-persisted-dark">
        <div>token gate placeholder</div>
      </ThemeProvider>,
    )
    expect(metaContent()).toBe(DARK_BG)
  })

  it('falls back to defaultTheme (dark) and syncs the meta accordingly when nothing is persisted yet', () => {
    seedMetaThemeColor(LIGHT_BG)
    render(
      <ThemeProvider defaultTheme="dark" storageKey="theme-provider-test-no-persisted-value">
        <div>token gate placeholder</div>
      </ThemeProvider>,
    )
    expect(metaContent()).toBe(DARK_BG)
  })
})

describe('ThemeProvider — "system" theme resolves to a concrete meta color', () => {
  const originalMatchMedia = window.matchMedia

  beforeEach(() => {
    localStorage.clear()
  })

  afterEach(() => {
    window.matchMedia = originalMatchMedia
  })

  function mockMatchMedia(matches: boolean) {
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })) as unknown as typeof window.matchMedia
  }

  it('resolves system+dark-preferred to DARK_BG', () => {
    mockMatchMedia(true)
    seedMetaThemeColor(LIGHT_BG)
    render(
      <ThemeProvider defaultTheme="system" storageKey="theme-provider-test-system-dark">
        <div>placeholder</div>
      </ThemeProvider>,
    )
    expect(metaContent()).toBe(DARK_BG)
  })

  it('resolves system+light-preferred to LIGHT_BG', () => {
    mockMatchMedia(false)
    seedMetaThemeColor(DARK_BG)
    render(
      <ThemeProvider defaultTheme="system" storageKey="theme-provider-test-system-light">
        <div>placeholder</div>
      </ThemeProvider>,
    )
    expect(metaContent()).toBe(LIGHT_BG)
  })
})
