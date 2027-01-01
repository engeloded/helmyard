import { describe, it, expect } from 'vitest'
import { readFileSync } from 'node:fs'
import {
  parseScopedTokens,
  parseHslTriple,
  hslToRgb,
  contrastRatio,
  contrastRatioWithAlpha,
  scanOpacityVariants,
  scanGroupSelfContrast,
  lintContrastFloor,
  evaluateGlass,
  paletteNames,
  TOKEN_PAIRS,
  SEMANTIC_TEXT_TOKENS,
  FILL_TOKENS_WITH_FOREGROUND,
  INDEX_CSS,
  SRC_DIR,
  listSourceFiles,
} from '../../scripts/contrast-floor-lint.mjs'
import { PALETTES } from '../lib/palette'

// contrast-floor-lint is the WCAG-AA guardrail for SessionBay's design tokens. These
// tests pin its PURE detection core: the real index.css MUST clear the floor in BOTH
// scopes (light + dark parity), a deliberately sub-floor token MUST fail (the ratchet
// — a green-only lint that cannot fail is not a guardrail), and the opacity-variant
// scanner recognizes semantic tokens while ignoring raw-palette classes the off-token
// rule owns.

const REAL_CSS = readFileSync(INDEX_CSS, 'utf8')

describe('contrast-floor-lint — pure detection core', () => {
  it('black on white is the maximum 21:1 ratio', () => {
    // Sanity-check the WCAG math itself before exercising it on tokens.
    const black: [number, number, number] = [0, 0, 0]
    const white: [number, number, number] = [0, 0, 100]
    expect(contrastRatio(black, white)).toBeCloseTo(21, 1)
  })

  it('parses an HSL triple and rejects non-HSL values', () => {
    expect(parseHslTriple('18 78% 42%')).toEqual([18, 78, 42])
    expect(parseHslTriple('1.1rem')).toBeNull()
  })

  it('hslToRgb produces a dark color for a low-lightness triple', () => {
    const rgb = hslToRgb([220, 22, 12])
    expect(rgb[0]).toBeLessThan(0.2)
    expect(rgb[1]).toBeLessThan(0.2)
    expect(rgb[2]).toBeLessThan(0.2)
  })
})

describe('contrast-floor-lint — real index.css clears the AA floor in BOTH scopes', () => {
  it('every declared token pair clears its floor in light (:root) and dark (.dark)', () => {
    const { failures } = lintContrastFloor(REAL_CSS)
    if (failures.length > 0) {
      // Surface the failing pair(s) so a regression names the offender, not just a count.
      const detail = failures
        .map((f) => `${f.palette}/${f.scope}/${f.name} ${f.ratio.toFixed(2)}:1 (floor ${f.floor})`)
        .join('\n')
      throw new Error(`sub-floor token pairs:\n${detail}`)
    }
    expect(failures).toHaveLength(0)
  })

  it('the success affordance tokens exist in BOTH scopes', () => {
    // Guards the G1 --success/--positive addition: asserts the tokens are actually
    // parsed in both scopes (a complementary check to the fail-closed pair check,
    // which now flags a missing token directly rather than silently skipping it).
    const scopes = parseScopedTokens(REAL_CSS)
    for (const scope of ['root', 'dark'] as const) {
      expect(scopes[scope]['--success']).toBeDefined()
      expect(scopes[scope]['--success-foreground']).toBeDefined()
      expect(scopes[scope]['--success-soft']).toBeDefined()
      expect(scopes[scope]['--success-border']).toBeDefined()
    }
  })

  it('the success pair is modeled in TOKEN_PAIRS', () => {
    // A pair that is not modeled cannot fail — assert the success pairs are in the table.
    const names = TOKEN_PAIRS.map((p) => p.name)
    expect(names.some((n) => n.includes('success'))).toBe(true)
  })

  it('the G6-added contrast pairs (primary on bg, muted-fg on muted) are modeled', () => {
    // source-scan halves + design-system:contrast were missing these two pairs
    // entirely — a pair that is not modeled cannot fail. Assert they exist AND clear
    // the floor in both scopes via the real-CSS sweep above; this pins presence.
    const names = TOKEN_PAIRS.map((p) => p.name)
    expect(names).toContain('primary on background (link)')
    expect(names).toContain('muted-foreground on muted (label on muted surface)')
  })

  it('the destructive-text pair (G6 iteration-2 gate fix) is modeled', () => {
    // The fix (text-destructive-foreground -> text-destructive) shipped a NEW
    // under-AA regression (--destructive only clears ~3.55:1/2.84:1 against
    // --background in light/dark, and ~3.12:1/2.72:1 against the soft
    // bg-destructive/10 tint the same error banners use — both sub-4.5 body-text
    // floor) that this pair table did not catch because no pair for it existed. The
    // fix added a dedicated --destructive-text token for this exact use, tuned to
    // clear the floor in both scopes; assert it is present so a future regression
    // here is caught by the real-CSS sweep above, not silently unmodeled again.
    const names = TOKEN_PAIRS.map((p) => p.name)
    expect(names).toContain('destructive-text on background (error body text)')
  })

  it('--destructive-text exists in BOTH scopes and clears 4.5:1 against --background', () => {
    const scopes = parseScopedTokens(REAL_CSS)
    for (const scope of ['root', 'dark'] as const) {
      const fg = scopes[scope]['--destructive-text']
      const bg = scopes[scope]['--background']
      expect(fg).toBeDefined()
      expect(bg).toBeDefined()
      expect(contrastRatio(fg!, bg!)).toBeGreaterThanOrEqual(4.5)
    }
  })
})

describe('contrast-floor-lint — ratchet (a sub-floor token MUST fail)', () => {
  it('a deliberately sub-floor foreground on background is flagged', () => {
    // Two near-identical light grays: foreground and background both ~97% lightness.
    // That is a ~1:1 ratio — far below the 4.5 body floor — so the lint MUST fail it.
    // This is the guardrail ratchet: if this stops failing, the lint is dead weight.
    const subFloorCss = `
      :root {
        --background: 0 0% 97%;
        --foreground: 0 0% 96%;
        --success: 152 65% 28%;
        --success-foreground: 0 0% 100%;
        --success-soft: 150 52% 92%;
      }
      .dark {
        --background: 220 26% 7%;
        --foreground: 220 26% 8%;
        --success: 150 65% 58%;
        --success-foreground: 220 35% 12%;
        --success-soft: 150 50% 14%;
      }
    `
    const { failures } = lintContrastFloor(subFloorCss)
    expect(failures.length).toBeGreaterThan(0)
    // The foreground-on-background pair must be among the failures in BOTH scopes.
    const fgFails = failures.filter((f) => f.name.includes('foreground on background'))
    expect(fgFails.length).toBeGreaterThanOrEqual(2)
  })

  it('alpha compositing strictly lowers contrast vs full opacity', () => {
    // The opacity-variant blind spot: a pair that clears at 100% can be sub-floor
    // composited at low alpha. Verify the math direction (alpha lowers ratio).
    const fg: [number, number, number] = [220, 22, 12]
    const bg: [number, number, number] = [36, 22, 97]
    const full = contrastRatio(fg, bg)
    const faded = contrastRatioWithAlpha(fg, bg, 0.4)
    expect(faded).toBeLessThan(full)
  })

  it('a missing declared token in a scope FAILS (not silently skipped)', () => {
    // The fail-closed ratchet: evaluatePairs used to `continue` past a pair whose
    // tokens were absent in a scope, which made it unable to catch a deleted token
    // (e.g. --warning-foreground dropped from .dark) — the lint passed unchecked.
    // It now records a 0-ratio failure naming the unresolved token. All TOKEN_PAIRS
    // are declared in BOTH scopes today, so a missing token is always a regression.
    const cssMissingDarkWarningFg = `
      :root {
        --background: 36 22% 97%;
        --foreground: 220 22% 12%;
        --warning-soft: 36 92% 92%;
        --warning-foreground: 30 95% 24%;
      }
      .dark {
        --background: 220 26% 7%;
        --foreground: 210 30% 92%;
        --warning-soft: 36 60% 14%;
        /* --warning-foreground intentionally absent in .dark */
      }
    `
    const { results, failures } = lintContrastFloor(cssMissingDarkWarningFg)
    const darkWarn = results.find(
      (r) =>
        r.scope === 'dark' &&
        r.name === 'warning-foreground on warning-soft (warn text)',
    )
    expect(darkWarn).toBeDefined()
    expect(darkWarn!.pass).toBe(false)
    expect(darkWarn!.ratio).toBe(0)
    expect(darkWarn!.unresolved).toBe('--warning-foreground')
    expect(failures).toContain(darkWarn)
    // The :root scope still resolves its tokens -> no unresolved marker there.
    const rootWarn = results.find(
      (r) =>
        r.scope === 'root' &&
        r.name === 'warning-foreground on warning-soft (warn text)',
    )
    expect(rootWarn).toBeDefined()
    expect(rootWarn!.unresolved).toBeUndefined()
  })
})

describe('contrast-floor-lint — palettes and glass', () => {
  it('checks every palette of the page, each in its own colours', () => {
    expect(paletteNames(REAL_CSS)).toEqual(Object.keys(PALETTES))
    const { results } = lintContrastFloor(REAL_CSS)
    for (const palette of paletteNames(REAL_CSS)) {
      for (const scope of ['root', 'dark']) {
        for (const surface of ['glass', 'amber glass', 'scene']) {
          expect(results.some((r) => r.palette === palette && r.scope === scope && r.name.endsWith(` on ${surface}`))).toBe(true)
        }
      }
    }
    expect(parseScopedTokens(REAL_CSS, 'iris').root['--background']![0]).toBe(262)
    expect(parseScopedTokens(REAL_CSS, 'iris').dark['--cove-near']).toEqual([252, 42, 11])
  })

  it('fails when a pane lets through more light than its text bears', () => {
    const brighter = REAL_CSS.replace(/(:root\.dark\[data-palette='paper'\] \{[^}]*--glass-lit: )[\d.]+;/, '$10.4;')
    expect(evaluateGlass(REAL_CSS, 'paper').failures).toEqual([])
    expect(evaluateGlass(brighter, 'paper').failures.map((f) => f.name)).toContain('muted-foreground on glass')
  })

  it('fails when the scene of one palette alone is too bright', () => {
    const bright = REAL_CSS.replace(/(:root\.dark\[data-palette='lagoon'\] \{[^}]*--cove-near: )[^;]+;/, '$1180 40% 60%;')
    expect(new Set(lintContrastFloor(bright).failures.map((f) => f.palette))).toEqual(new Set(['lagoon']))
  })

  it('fails when a token of the glass is missing', () => {
    const { failures } = evaluateGlass(REAL_CSS.replace(/--amber-beam: [\d.]+;/, ''), 'paper')
    expect(failures.every((f) => f.scope === 'root' && f.unresolved === '--amber-beam')).toBe(true)
    expect(failures.length).toBeGreaterThan(0)
  })
})

describe('contrast-floor-lint — opacity-variant scanner', () => {
  it('recognizes semantic token opacity variants and ignores raw palette', () => {
    // The raw-palette classes (white, cyan-400) are assembled via concatenation so
    // the literal off-token class never appears in source (the off-token grep must
    // return zero repo-wide outside the WebTerminal waiver); the runtime scanner
    // still sees the assembled string and must reject it as non-semantic.
    const rawWhite = ['text', 'white/80'].join('-')
    const rawCyan = ['text', 'cyan-400/30'].join('-')
    const source = `
      <span class="text-foreground/50" />
      <span class="text-muted-foreground/70" />
      <span class="text-success/80" />
      <span class="${rawWhite}" />
      <span class="${rawCyan}" />
    `
    const found = scanOpacityVariants(source)
    const utilities = found.map((u) => u.utility).sort()
    // white/cyan-400 are raw palette → owned by the off-token rule, NOT recognized here.
    expect(utilities).toEqual(['text-foreground', 'text-muted-foreground', 'text-success'])
  })

  it('SEMANTIC_TEXT_TOKENS includes the success family', () => {
    expect(SEMANTIC_TEXT_TOKENS).toContain('success')
    expect(SEMANTIC_TEXT_TOKENS).toContain('success-foreground')
  })
})

describe('contrast-floor-lint — group-variant self-contrast scanner', () => {
  // The destructive-toast close-button regression (codex A2): a `group-[.X]:text-X`
  // class renders the fill token as its OWN foreground on the `.X`/`bg-X` group
  // background — ~1:1, an invisible dismiss affordance. evaluatePairs checks token
  // VALUE pairs (which contrast fine) and the opacity-variant scanner only sees
  // `/NN` variants, so neither caught it. scanGroupSelfContrast is the only net.
  it('FILL_TOKENS_WITH_FOREGROUND carries every fill with a -foreground companion', () => {
    // destructive has destructive-foreground -> included. bare `foreground` has no
    // `foreground-foreground` companion -> excluded (text-foreground is never a self-
    // contrast bug).
    expect(FILL_TOKENS_WITH_FOREGROUND).toContain('destructive')
    expect(FILL_TOKENS_WITH_FOREGROUND).not.toContain('foreground')
  })

  it('flags the regression: group-[.destructive]:text-destructive', () => {
    // The exact class that shipped invisibly in iter-2 (the fill on its own bg).
    const source = `'group-[.destructive]:text-destructive group-[.destructive]:hover:text-destructive-foreground'`
    const hits = scanGroupSelfContrast(source)
    expect(hits).toHaveLength(1)
    expect(hits[0]!.token).toBe('destructive')
    expect(hits[0]!.classText).toBe('group-[.destructive]:text-destructive')
  })

  it('does NOT flag the fix: group-[.destructive]:text-destructive-foreground', () => {
    // The -foreground companion is the token designed to contrast with the fill. The
    // greedy `[a-z-]+` captures `destructive-foreground`, which then fails the post-match
    // token-equality guard (`destructive` != `destructive-foreground`), so no hit.
    const source = `'group-[.destructive]:text-destructive-foreground group-[.destructive]:hover:text-destructive-foreground'`
    expect(scanGroupSelfContrast(source)).toHaveLength(0)
  })

  it('flags the opacity variant too (group-[.destructive]:text-destructive/80)', () => {
    // Full-opacity self-contrast is 1:1; an /NN alpha is still self-contrast (a strictly
    // lower ratio vs the background, never the fix). The bug class does not require /NN,
    // but neither is it exempt.
    const source = `'group-[.destructive]:text-destructive/80'`
    expect(scanGroupSelfContrast(source)).toHaveLength(1)
  })

  it('ignores a non-fill group token (group-[.foo]:text-foo)', () => {
    // `foo` is not a FILL_TOKENS_WITH_FOREGROUND (no foo-foreground companion) -> not a
    // modeled self-contrast bug, even though selector and text token match.
    const source = `'group-[.foo]:text-foo'`
    expect(scanGroupSelfContrast(source)).toHaveLength(0)
  })
})

// The status colours say different things, so no two of one palette may look alike. Measured as the
// distance in OKLab, where about 0.02 is the least that is seen at all.
describe('status colours of one palette stay apart', () => {
  const oklab = (token: [number, number, number]) => {
    const [r, g, b] = hslToRgb(token).map((c) => (c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4))
    const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b)
    const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b)
    const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b)
    return [0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s, 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s, 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s]
  }
  const distance = (a: [number, number, number], b: [number, number, number]) => Math.hypot(...oklab(a).map((v, i) => v - oklab(b)[i]))
  const SETS = [
    ['--telemetry', '--success', '--warning-foreground', '--destructive-text', '--news-text'],
    ['--telemetry', '--success', '--warning', '--destructive', '--news'],
  ]
  // Where the palette's own colour is a green, what the agent does and what went well share it. The
  // words on the badge tell them apart there.
  const GREEN = ['fern', 'lagoon', 'lichen', 'bay dark']

  it.each(paletteNames(REAL_CSS).flatMap((palette) => (['root', 'dark'] as const).map((scope) => [palette, scope] as const)))('%s, %s', (palette, scope) => {
    const tokens = parseScopedTokens(REAL_CSS, palette)[scope]
    const green = GREEN.includes(palette) || GREEN.includes(`${palette} ${scope}`)
    const alike = SETS.flatMap((set) => set.flatMap((a, i) => set.slice(i + 1).flatMap((b) => {
      if (green && a === '--telemetry' && b === '--success') return []
      const apart = distance(tokens[a]!, tokens[b]!)
      return apart < 0.04 ? [`${a} and ${b}: ${apart.toFixed(3)}`] : []
    })))
    expect(alike).toEqual([])
  })
})

describe('the banners wear the tokens of their palette', () => {
  it('no source draws an error or a warning panel from the fill at an opacity', () => {
    const offenders = listSourceFiles(SRC_DIR)
      .filter((file) => !/\.test\.tsx?$/.test(file))
      .filter((file) => /(?<!hover:)\b(bg|border)-(destructive|warning|success)\/\d/.test(readFileSync(file, 'utf8')))
    expect(offenders).toEqual([])
  })
})
