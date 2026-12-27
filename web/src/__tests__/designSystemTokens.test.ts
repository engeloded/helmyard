import { describe, it, expect } from 'vitest'
import { readFileSync, readdirSync, statSync } from 'node:fs'
import path from 'node:path'
import { INDEX_CSS, parseScopedTokens } from '../../scripts/contrast-floor-lint.mjs'

// Pins three G6 design-system-foundation fixes that are structural (not covered by
// the contrast-floor or off-token lints, which check different properties):
// (1) the `.text-warning` collision is resolved and stays resolved,
// (2) `--radius`-derived radius primitives replace the old one-off arbitrary
//     pixel values,
// (3) the overlay token is declared in BOTH scopes (root already asserted for other
//     tokens by contrastFloor.test.ts's "success tokens exist in both scopes"
//     pattern — mirrored here for --overlay).

const WEB_ROOT = path.resolve(path.dirname(INDEX_CSS), '..')
const SRC_DIR = path.join(WEB_ROOT, 'src')

function listTsFiles(dir: string): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir)) {
    const full = path.join(dir, entry)
    const st = statSync(full)
    if (st.isDirectory()) out.push(...listTsFiles(full))
    else if (/\.(ts|tsx)$/.test(entry)) out.push(full)
  }
  return out
}

describe('design-system tokens — text-warning collision stays resolved', () => {
  const css = readFileSync(INDEX_CSS, 'utf8')

  it('index.css no longer hand-rolls a colliding .text-warning rule', () => {
    // A hand-written `.text-warning { color: hsl(var(--warning-foreground)); }` used
    // to SHADOW the Tailwind-generated `.text-warning` (backed by `--warning`
    // DEFAULT) with a different token value — the collision. It must not come back.
    expect(css).not.toMatch(/\.text-warning\s*\{/)
  })

  it('no production source uses the bare text-warning class (only text-warning-foreground)', () => {
    const offenders: string[] = []
    for (const file of listTsFiles(SRC_DIR)) {
      if (/\.test(-d)?\.(ts|tsx)$/.test(file)) continue
      const text = readFileSync(file, 'utf8')
      // Bare `text-warning` NOT immediately followed by `-` (which would make it
      // `text-warning-foreground`, the correct spelling every call site now uses).
      if (/\btext-warning\b(?!-)/.test(text)) {
        offenders.push(path.relative(WEB_ROOT, file))
      }
    }
    expect(offenders).toEqual([])
  })
})

describe('design-system tokens — --overlay scrim', () => {
  it('is declared in BOTH :root and .dark', () => {
    const css = readFileSync(INDEX_CSS, 'utf8')
    const { root, dark } = parseScopedTokens(css)
    expect(root['--overlay']).toBeDefined()
    expect(dark['--overlay']).toBeDefined()
  })

  it('no dialog/sheet/alert-dialog primitive references a raw bg-black literal', () => {
    for (const rel of ['components/ui/dialog.tsx', 'components/ui/sheet.tsx', 'components/ui/alert-dialog.tsx']) {
      const text = readFileSync(path.join(SRC_DIR, rel), 'utf8')
      expect(text).not.toMatch(/bg-black/)
      expect(text).toMatch(/bg-overlay/)
    }
  })
})

describe('design-system tokens — cross-page error-row legibility', () => {
  it('HomePage/SessionDetailPage do not pair a soft destructive tint with the (near-white) -foreground text', () => {
    // The bug: `bg-destructive/10` (a soft light tint) + `text-destructive-foreground`
    // (designed to sit on a FULL `bg-destructive` fill, not a 10% tint) is illegible
    // in light mode. The fix mirrors WebTerminal's own prior fix for the identical
    // pattern: `text-destructive` (the base token, legible on the soft tint).
    for (const rel of ['routes/pages/HomePage.tsx', 'routes/pages/SessionDetailPage.tsx']) {
      const text = readFileSync(path.join(SRC_DIR, rel), 'utf8')
      expect(text).not.toMatch(/text-destructive-foreground/)
    }
  })
})

describe('design-system tokens — radius derived from --radius', () => {
  it('tailwind.config.ts derives xl/2xl from --radius (no independent literal)', () => {
    const configText = readFileSync(path.join(WEB_ROOT, 'tailwind.config.ts'), 'utf8')
    expect(configText).toMatch(/xl:\s*'calc\(var\(--radius\)[^']*\)'/)
    expect(configText).toMatch(/'2xl':\s*'calc\(var\(--radius\)[^']*\)'/)
  })

  it('card.tsx and RootLayout.tsx no longer hardcode an arbitrary rounded-[Npx] literal', () => {
    const cardText = readFileSync(path.join(SRC_DIR, 'components/ui/card.tsx'), 'utf8')
    const rootLayoutText = readFileSync(path.join(SRC_DIR, 'routes/RootLayout.tsx'), 'utf8')
    expect(cardText).not.toMatch(/rounded-\[\d+px\]/)
    expect(rootLayoutText).not.toMatch(/rounded-\[\d+px\]/)
  })
})
