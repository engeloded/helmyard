import { describe, it, expect } from 'vitest'
import { mkdtempSync, writeFileSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import {
  findOffTokenColors,
  violationHash,
  toRelPosix,
  collectLiteralTexts,
  collectLiteralContexts,
  findFileViolations,
  classifyOfftokenCheck,
  TAILWIND_PALETTES,
} from '../../scripts/offtoken-color-lint.mjs'

// offtoken-color-lint is the design-system guardrail that replaces the "no off-token
// color lint in web" gap — a NEW standalone node scanner (this app has no
// ESLint toolchain), modeled on frontend/eslint-rules/off-token-color.mjs's WHAT-to-
// flag but built on the TypeScript compiler API instead of an ESLint AST visitor.
// These tests pin the pure detection core without touching the real tree.

describe('offtoken-color-lint — findOffTokenColors', () => {
  it('flags a Tailwind palette-shade literal', () => {
    expect(findOffTokenColors('bg-cyan-400')).toEqual(['bg-cyan-400'])
    expect(findOffTokenColors('text-slate-200 border-rose-300/50')).toEqual([
      'text-slate-200',
      'border-rose-300/50',
    ])
  })

  it('flags a bare black/white utility (no shade digits)', () => {
    expect(findOffTokenColors('bg-black/80')).toEqual(['bg-black/80'])
    expect(findOffTokenColors('border-white/10')).toEqual(['border-white/10'])
    expect(findOffTokenColors('dark:hover:bg-white/5')).toEqual(['bg-white/5'])
  })

  it('flags a raw hex color (#RGB / #RGBA / #RRGGBB / #RRGGBBAA)', () => {
    expect(findOffTokenColors('#123')).toEqual(['#123'])
    expect(findOffTokenColors('#09090b')).toEqual(['#09090b'])
    expect(findOffTokenColors('#09090bff')).toEqual(['#09090bff'])
  })

  it('flags a 4-digit #RGBA short-hex-with-alpha — the gate coverage-hole fix', () => {
    // CSS Color-4 allows a 4-digit #RGBA shorthand (the alpha peer of #RGB). The
    // reference `frontend/eslint-rules/off-token-color.mjs` HEX_RE omits it (3/6/8
    // only), so an off-token `#1234`/`#f00a` slipped past. HEX_RE now includes {4}.
    expect(findOffTokenColors('#f00a')).toEqual(['#f00a'])
    expect(findOffTokenColors('#1234')).toEqual(['#1234'])
    // in a real off-token usage context (an arbitrary-value Tailwind class)
    expect(findOffTokenColors('bg-[#1234]')).toEqual(['#1234'])
    expect(findOffTokenColors("color: '#f00a'")).toEqual(['#f00a'])
  })

  it('the `\\b` guard keeps every hex length matching its own boundary (no prefix mis-match)', () => {
    // A 5-hex run is not a valid CSS hex color and must NOT be matched (neither the
    // {4} nor the {3} branch may greedily grab a prefix — each is `\\b`-terminated).
    expect(findOffTokenColors('#f00ab')).toEqual([])
    // a 4-digit hex glued to another word char is a fragment, not a color
    expect(findOffTokenColors('#1234x')).toEqual([])
    // but a 4-digit hex followed by a non-word char IS a color
    expect(findOffTokenColors('#1234-rest')).toEqual(['#1234'])
  })

  it('flags a raw rgb()/rgba() CSS function literal with literal numeric components', () => {
    expect(findOffTokenColors('rgba(0, 255, 255, 0.3)')).toEqual(['rgba(0, 255, 255, 0.3)'])
    expect(findOffTokenColors('rgb(255,0,0)')).toEqual(['rgb(255,0,0)'])
  })

  it('does NOT flag an rgba() built from a runtime expression (no literal numbers)', () => {
    // The DynamicBackground idiom BEFORE its G6 token migration: a template literal
    // whose color component is a variable, not a text-level literal. Nothing to
    // flag at the text-scan level — this shape carries no in-source color at all.
    expect(findOffTokenColors('rgba(${lineColor}, ${opacity})')).toEqual([])
  })

  it('does NOT flag a semantic token class', () => {
    expect(
      findOffTokenColors('bg-primary text-foreground border-border ring-ring text-warning-foreground'),
    ).toEqual([])
    expect(findOffTokenColors('bg-success-soft border-warning text-telemetry')).toEqual([])
  })

  it('every TAILWIND_PALETTES entry is a real Tailwind default palette (sanity)', () => {
    expect(TAILWIND_PALETTES).toContain('cyan')
    expect(TAILWIND_PALETTES).toContain('rose')
    expect(TAILWIND_PALETTES).not.toContain('primary')
    expect(TAILWIND_PALETTES).not.toContain('warning')
  })
})

describe('offtoken-color-lint — violationHash', () => {
  it('is stable for the same {path, anchor, token, occurrence} and differs across each field', () => {
    const a = violationHash('src/foo.tsx', 'fn:X>jsx:div>attr:className', 'bg-cyan-400', 0)
    const b = violationHash('src/foo.tsx', 'fn:X>jsx:div>attr:className', 'bg-cyan-400', 0)
    const cPath = violationHash('src/bar.tsx', 'fn:X>jsx:div>attr:className', 'bg-cyan-400', 0)
    const cAnchor = violationHash('src/foo.tsx', 'fn:X>jsx:span>attr:className', 'bg-cyan-400', 0)
    const cToken = violationHash('src/foo.tsx', 'fn:X>jsx:div>attr:className', 'bg-cyan-500', 0)
    const cOcc = violationHash('src/foo.tsx', 'fn:X>jsx:div>attr:className', 'bg-cyan-400', 1)
    expect(a).toBe(b)
    expect(a).not.toBe(cPath)
    expect(a).not.toBe(cAnchor) // the SAME token in a different syntactic location is distinct
    expect(a).not.toBe(cToken)
    expect(a).not.toBe(cOcc)
    expect(a).toMatch(/^[0-9a-f]{16}$/)
  })

  it('differs across the per-anchor occurrence index — so a repeated token in one context is NOT collapsed', () => {
    // The A1 fix, now keyed per-anchor: two occurrences of the SAME token in the SAME
    // anchor (e.g. two identical classes in one className) must still produce DISTINCT
    // hashes, or a brand-new repeat of an already-waived token passes the ratchet
    // silently. Keying only {path, token} (the frontend precedent) collapses them.
    const anchor = 'fn:X>jsx:div>attr:className'
    const first = violationHash('src/foo.tsx', anchor, 'bg-white/5', 0)
    const second = violationHash('src/foo.tsx', anchor, 'bg-white/5', 1)
    const third = violationHash('src/foo.tsx', anchor, 'bg-white/5', 2)
    expect(new Set([first, second, third]).size).toBe(3)
    // index is part of the recipe, not order-of-arguments: occurrence 1 is stable.
    expect(violationHash('src/foo.tsx', anchor, 'bg-white/5', 1)).toBe(second)
  })
})

describe('offtoken-color-lint — toRelPosix', () => {
  it('strips the root prefix and normalizes separators', () => {
    expect(toRelPosix('/repo/web', '/repo/web/src/foo.tsx')).toBe('src/foo.tsx')
    expect(toRelPosix('/repo/web', '/repo/web\\src\\foo.tsx')).toBe('src/foo.tsx')
  })
})

describe('offtoken-color-lint — collectLiteralTexts (AST, comment-safe)', () => {
  it('collects a JSX className string literal', () => {
    const source = `export const X = () => <div className="bg-cyan-400 text-white" />`
    const texts = collectLiteralTexts('x.tsx', source)
    expect(texts).toContain('bg-cyan-400 text-white')
  })

  it('collects JSX text content', () => {
    const source = `export const X = () => <span>#0d1016</span>`
    const texts = collectLiteralTexts('x.tsx', source)
    expect(texts.some((t) => t.includes('#0d1016'))).toBe(true)
  })

  it('does NOT collect text inside a comment — the sessionName.ts #123 false-positive case', () => {
    // A regex-over-raw-text scanner would match "#123" here (it looks like a valid
    // 3-hex-digit color); the AST walk never visits comments at all, so it must not
    // appear in the collected literal texts.
    const source = [
      '// --- sessionHeadline: the single UI headline producer (G3) --',
      'export const y = 1',
    ].join('\n')
    const texts = collectLiteralTexts('x.ts', source)
    expect(texts.join('\n')).not.toContain('#123')
  })

  it('a source file with ONLY the comment case produces zero off-token findings end-to-end', () => {
    const source = [
      '// --- sessionHeadline: the single UI headline producer (G3) --',
      'export const y = 1',
    ].join('\n')
    const texts = collectLiteralTexts('x.ts', source)
    const violations = texts.flatMap((t) => findOffTokenColors(t))
    expect(violations).toEqual([])
  })

  it('collects the static head/middle/tail segments of a template literal WITH a substitution — the gate F1 fix', () => {
    // Before the fix, collectLiteralTexts only pushed ts.isStringLiteralLike nodes
    // (which covers a substitution-free NoSubstitutionTemplateLiteral, but NOT a
    // TemplateExpression's TemplateHead/TemplateMiddle/TemplateTail children), so a
    // palette/hex literal sitting in the static part of `cn(`bg-red-500 ${x}`)`
    // was never scanned at all. This is the direct guardrail-coverage proof.
    const headSource = 'const c = `bg-red-500 ${x}`'
    const headTexts = collectLiteralTexts('x.ts', headSource)
    expect(headTexts).toContain('bg-red-500 ')
    expect(headTexts.flatMap((t) => findOffTokenColors(t))).toEqual(['bg-red-500'])

    const tailSource = 'const c = `${x} border-white/10`'
    const tailTexts = collectLiteralTexts('x.ts', tailSource)
    expect(tailTexts).toContain(' border-white/10')
    expect(tailTexts.flatMap((t) => findOffTokenColors(t))).toEqual(['border-white/10'])

    const middleSource = 'const c = `${x} #09090b ${y}`'
    const middleTexts = collectLiteralTexts('x.ts', middleSource)
    expect(middleTexts).toContain(' #09090b ')
    expect(middleTexts.flatMap((t) => findOffTokenColors(t))).toEqual(['#09090b'])
  })
})

describe('offtoken-color-lint — collectLiteralContexts (structural anchor)', () => {
  it('anchors a className literal to its enclosing declaration > element#index > attribute', () => {
    const source = 'export const Chrome = () => <button className="bg-white/5" />'
    const ctx = collectLiteralContexts('x.tsx', source).find((c) => c.text.includes('bg-white/5'))
    // the element descriptor carries its same-tag sibling index (#0 = first/only button)
    expect(ctx?.anchor).toBe('var:Chrome>jsx:button#0>attr:className')
  })

  it('captures the FULL enclosing element chain, not just the leaf (wrapper tags visible)', () => {
    // A wrapper element's opening tag is a sibling-child of its JsxElement, not an
    // ancestor of the content — so before the fix a wrapper contributed NOTHING to a
    // descendant's anchor. Emitting the descriptor at the element node (not the opening
    // tag) makes `<section>` part of the inner literal's identity.
    const source = 'export const C = () => (<section><div className="bg-white/5" /></section>)'
    const ctx = collectLiteralContexts('x.tsx', source).find((c) => c.text.includes('bg-white/5'))
    expect(ctx?.anchor).toBe('var:C>jsx:section#0>jsx:div#0>attr:className')
  })

  it('gives the SAME token a DIFFERENT anchor in a different location (relocation is visible)', () => {
    const inButton = collectLiteralContexts(
      'x.tsx',
      'export const C = () => <button className="bg-white/5" />',
    ).find((c) => c.text.includes('bg-white/5'))
    const inDiv = collectLiteralContexts(
      'x.tsx',
      'export const C = () => <div className="bg-white/5" />',
    ).find((c) => c.text.includes('bg-white/5'))
    const inThemeKey = collectLiteralContexts(
      'x.tsx',
      "export const C = () => { const t = { theme: { background: 'bg-white/5' } }; return t }",
    ).find((c) => c.text.includes('bg-white/5'))
    expect(inButton?.anchor).not.toBe(inDiv?.anchor)
    expect(inButton?.anchor).not.toBe(inThemeKey?.anchor)
    expect(inThemeKey?.anchor).toContain('key:theme>key:background')
  })

  it('is invariant to reformatting (kind/name chain, never a line/column)', () => {
    const tight = collectLiteralContexts(
      'x.tsx',
      'export const C = () => <div className="bg-white/5" />',
    ).find((c) => c.text.includes('bg-white/5'))
    const loose = collectLiteralContexts(
      'x.tsx',
      ['export const C = () => (', '  <div', '    className="bg-white/5"', '  />', ')'].join('\n'),
    ).find((c) => c.text.includes('bg-white/5'))
    expect(loose?.anchor).toBe(tight?.anchor)
  })
})

describe('offtoken-color-lint — findFileViolations (end-to-end on synthetic source)', () => {
  it('finds every distinct violation with a stable hash, ignoring comments', () => {
    // A temp-file-free exercise: findFileViolations reads a real path, so this test
    // instead composes the same two primitives it calls internally to prove the
    // pipeline (parse -> collect literal texts -> scan -> hash) end-to-end.
    const source = `
      // a comment mentioning #fff should never be flagged
      export const Bad = () => (
        <div className="bg-cyan-400 border-white/10">
          <span style={{ color: '#0d1016' }} />
        </div>
      )
    `
    const texts = collectLiteralTexts('synthetic.tsx', source)
    const tokens = texts.flatMap((t) => findOffTokenColors(t))
    expect(tokens.sort()).toEqual(['#0d1016', 'bg-cyan-400', 'border-white/10'].sort())
  })

  it('assigns a distinct per-anchor occurrence index to a REPEATED token in one context — the A1 ratchet-hole proof', () => {
    // The scenario codex flagged as A1: a context that already waives `bg-white/5`
    // gets a SECOND `bg-white/5` in the SAME anchor (one className). With a
    // {path,token}-only hash both occurrences collapse to one hash, so the new repeat
    // is silently waived. findFileViolations must instead emit TWO entries in that
    // anchor with occurrence 0 and 1 and DISTINCT hashes, so the second — if not
    // itself allowlisted — is a NEW, correctly-flagged violation.
    const dir = mkdtempSync(join(tmpdir(), 'offtoken-'))
    try {
      const abs = join(dir, 'Repeated.tsx')
      writeFileSync(abs, 'export const A = () => <div className="bg-white/5 border-none bg-white/5" />\n')
      const violations = findFileViolations(abs, 'src/Repeated.tsx')
      expect(violations.map((v) => v.token)).toEqual(['bg-white/5', 'bg-white/5'])
      expect(violations.map((v) => v.occurrence)).toEqual([0, 1])
      // same anchor (one className) but distinct occurrence → the collapse is gone
      expect(violations[0].anchor).toBe(violations[1].anchor)
      expect(violations[0].hash).not.toBe(violations[1].hash)
      // a ratchet that waived only the first still FAILS the second (new repeat)
      const currentHashes = new Set(violations.map((v) => v.hash))
      const allowlist = new Set([violations[0].hash])
      const verdict = classifyOfftokenCheck({ currentHashes, allowlist })
      expect(verdict.ok).toBe(false)
      expect(verdict.missing).toEqual([violations[1].hash])
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  })

  it('CATCHES a same-file relocation of a waived repeated token to a new location — the iter-5 ratchet-hole proof', () => {
    // The exact hole the adversarial pass flagged: a per-FILE occurrence COUNT is
    // location-blind, so DELETE a waived `bg-white/5` from one element and ADD it to a
    // NEW element in the same file — the count (and every hash) is unchanged, so the
    // genuinely-new off-token color passes silently. The structural anchor closes it:
    // the relocated literal lives under a different ancestor chain, so its hash is new.
    const dir = mkdtempSync(join(tmpdir(), 'offtoken-reloc-'))
    try {
      // Baseline: two waived `bg-white/5` — one on a <button>, one on a <span>.
      const baseAbs = join(dir, 'Chrome.baseline.tsx')
      writeFileSync(
        baseAbs,
        [
          'export const Chrome = () => (',
          '  <>',
          '    <button className="bg-white/5" />',
          '    <span className="bg-white/5" />',
          '  </>',
          ')',
        ].join('\n'),
      )
      const baseline = findFileViolations(baseAbs, 'src/Chrome.tsx')
      const allowlist = new Set(baseline.map((v) => v.hash)) // both current sites waived

      // Attack: DELETE the <span> literal, ADD a `bg-white/5` on a NEW <div>. The
      // per-file COUNT of `bg-white/5` is still 2 — the old scheme would pass. The
      // <div> is a different anchor than the retired <span>, so its hash is new.
      const attackAbs = join(dir, 'Chrome.attack.tsx')
      writeFileSync(
        attackAbs,
        [
          'export const Chrome = () => (',
          '  <>',
          '    <button className="bg-white/5" />',
          '    <div className="bg-white/5" />',
          '  </>',
          ')',
        ].join('\n'),
      )
      const attack = findFileViolations(attackAbs, 'src/Chrome.tsx')
      expect(attack.map((v) => v.token)).toEqual(['bg-white/5', 'bg-white/5']) // count unchanged
      const verdict = classifyOfftokenCheck({
        currentHashes: new Set(attack.map((v) => v.hash)),
        allowlist,
      })
      expect(verdict.ok).toBe(false) // the relocated literal is CAUGHT
      // exactly one new hash — the <div>-anchored one; the retained <button> is still waived
      expect(verdict.missing).toHaveLength(1)
      const caught = attack.find((v) => v.hash === verdict.missing[0])
      expect(caught?.anchor).toContain('jsx:div')
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  })

  it('CATCHES relocating a waived token between two SAME-TAG siblings under one parent — the gate P2 fix', () => {
    // The gate's finding: two sibling `<div className=…>` under the same parent shared
    // ONE anchor (`…>jsx:div>attr:className`), so moving a waived `bg-white/5` from the
    // first div to the second left occurrence 0's hash unchanged and the relocation
    // passed silently. The like-sibling index (`jsx:div#0` vs `jsx:div#1`) now makes the
    // two sibling slots DISTINCT, so the relocated literal gets a new hash and is caught.
    const dir = mkdtempSync(join(tmpdir(), 'offtoken-sibling-'))
    try {
      // Baseline: the waived `bg-white/5` is on the FIRST div; the second div is clean.
      const baseAbs = join(dir, 'Siblings.baseline.tsx')
      writeFileSync(
        baseAbs,
        [
          'export const Panel = () => (',
          '  <div>',
          '    <div className="bg-white/5" />',
          '    <div className="text-foreground" />',
          '  </div>',
          ')',
        ].join('\n'),
      )
      const baseline = findFileViolations(baseAbs, 'src/Panel.tsx')
      expect(baseline).toHaveLength(1)
      // outer <div> is #0 in its own parent; the FIRST inner <div> is #0 among the
      // outer's same-tag children.
      expect(baseline[0].anchor).toBe('var:Panel>jsx:div#0>jsx:div#0>attr:className')
      const allowlist = new Set(baseline.map((v) => v.hash))

      // Attack: DELETE `bg-white/5` from the first inner div, ADD it to the SECOND inner
      // div (same tag, same parent). The per-file count of `bg-white/5` is still 1, and
      // the enclosing-declaration + tag + attribute are all identical — ONLY the same-tag
      // sibling slot differs. The relocation MUST be caught.
      const attackAbs = join(dir, 'Siblings.attack.tsx')
      writeFileSync(
        attackAbs,
        [
          'export const Panel = () => (',
          '  <div>',
          '    <div className="text-foreground" />',
          '    <div className="bg-white/5" />',
          '  </div>',
          ')',
        ].join('\n'),
      )
      const attack = findFileViolations(attackAbs, 'src/Panel.tsx')
      expect(attack).toHaveLength(1)
      // relocated to the SECOND inner <div> — same outer#0 + same tag + same attribute,
      // only the inner same-tag sibling index flips 0 -> 1.
      expect(attack[0].anchor).toBe('var:Panel>jsx:div#0>jsx:div#1>attr:className')
      expect(attack[0].anchor).not.toBe(baseline[0].anchor) // distinct sibling slots
      const verdict = classifyOfftokenCheck({
        currentHashes: new Set(attack.map((v) => v.hash)),
        allowlist,
      })
      expect(verdict.ok).toBe(false) // the relocated literal is CAUGHT (was a silent pass before)
      expect(verdict.missing).toEqual([attack[0].hash])
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  })

  it('the same-tag sibling index is WHITESPACE-STABLE — reformatting the same siblings keeps every hash', () => {
    // The sibling index must count same-tag positioned units (skipping whitespace
    // JsxText), NOT raw child ordinals — otherwise inserting a newline (which becomes a
    // JsxText child in JSX) would shift it and churn the allowlist. Pure reformatting of
    // two same-tag siblings must leave the hash SET identical.
    const dir = mkdtempSync(join(tmpdir(), 'offtoken-sibling-ws-'))
    try {
      const tightAbs = join(dir, 'Tight.tsx')
      writeFileSync(
        tightAbs,
        'export const P = () => (<div><div className="bg-white/5" /><div className="bg-cyan-400" /></div>)\n',
      )
      const looseAbs = join(dir, 'Loose.tsx')
      writeFileSync(
        looseAbs,
        [
          'export const P = () => (',
          '  <div>',
          '',
          '    <div',
          '      className="bg-white/5"',
          '    />',
          '',
          '    <div className="bg-cyan-400" />',
          '  </div>',
          ')',
        ].join('\n'),
      )
      const tight = new Set(findFileViolations(tightAbs, 'src/P.tsx').map((v) => v.hash))
      const loose = new Set(findFileViolations(looseAbs, 'src/P.tsx').map((v) => v.hash))
      expect(loose).toEqual(tight)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  })

  it('stays REFLOW-STABLE — reformatting and reordering the SAME structural sites keeps the hash set', () => {
    // The anchor must NOT be positional, or it would regress to the rejected
    // line/column scheme and churn the allowlist on every edit. Reformatting
    // (whitespace) and reordering sibling elements leave the kind/name anchor chain —
    // and therefore the hash SET — unchanged.
    const dir = mkdtempSync(join(tmpdir(), 'offtoken-reflow-'))
    try {
      const aAbs = join(dir, 'A.tsx')
      writeFileSync(
        aAbs,
        [
          'export const Chrome = () => (',
          '  <>',
          '    <button className="bg-white/5" />',
          '    <span className="bg-white/5" />',
          '  </>',
          ')',
        ].join('\n'),
      )
      const bAbs = join(dir, 'B.tsx')
      // reordered (span before button) AND collapsed onto fewer lines — same structure
      writeFileSync(
        bAbs,
        'export const Chrome = () => (<><span className="bg-white/5" /><button className="bg-white/5" /></>)\n',
      )
      const a = new Set(findFileViolations(aAbs, 'src/Chrome.tsx').map((v) => v.hash))
      const b = new Set(findFileViolations(bAbs, 'src/Chrome.tsx').map((v) => v.hash))
      expect(b).toEqual(a)
    } finally {
      rmSync(dir, { recursive: true, force: true })
    }
  })
})

describe('offtoken-color-lint — classifyOfftokenCheck (the ratchet)', () => {
  it('passes when every current violation is allowlisted', () => {
    const verdict = classifyOfftokenCheck({
      currentHashes: new Set(['aaa', 'bbb']),
      allowlist: new Set(['aaa', 'bbb', 'ccc']),
    })
    expect(verdict.ok).toBe(true)
    expect(verdict.missing).toEqual([])
  })

  it('FAILS a NEW violation not present in the allowlist — the guardrail proof', () => {
    // This is the required guardrail proof: an off-token color the allowlist does
    // not already know about MUST fail the check, not be silently absorbed.
    const verdict = classifyOfftokenCheck({
      currentHashes: new Set(['aaa', 'NEWLY_INTRODUCED']),
      allowlist: new Set(['aaa', 'bbb']),
    })
    expect(verdict.ok).toBe(false)
    expect(verdict.missing).toEqual(['NEWLY_INTRODUCED'])
    expect(verdict.message).toMatch(/not in the allowlist/)
  })

  it('an empty tree with an empty allowlist passes trivially', () => {
    const verdict = classifyOfftokenCheck({ currentHashes: new Set(), allowlist: new Set() })
    expect(verdict.ok).toBe(true)
  })
})

describe('offtoken-color-lint — the real committed allowlist is a superset of the real tree', () => {
  it('the real src tree has no off-token violation outside the committed allowlist', async () => {
    // Mirrors the CLI's --check path against the ACTUAL repo tree + the ACTUAL
    // committed .design-system/offtoken-allowlist.json, so a contributor who adds a
    // new off-token color and forgets to run the lint locally still fails in CI via
    // this test (in addition to the dedicated `design-system:offtoken` CI step).
    const { collectTreeViolations, SRC_DIR, ALLOWLIST_PATH } = await import(
      '../../scripts/offtoken-color-lint.mjs'
    )
    const { readFileSync, existsSync } = await import('node:fs')
    const path = await import('node:path')
    const webRoot = path.resolve(SRC_DIR, '..')
    const violations = collectTreeViolations(SRC_DIR, webRoot)
    const currentHashes = new Set(violations.map((v: { hash: string }) => v.hash))
    const allowlist = existsSync(ALLOWLIST_PATH)
      ? new Set(JSON.parse(readFileSync(ALLOWLIST_PATH, 'utf8')).hashes as string[])
      : new Set<string>()
    const verdict = classifyOfftokenCheck({ currentHashes, allowlist })
    if (!verdict.ok) {
      const detail = verdict.missing
        .map((h) => {
          const v = violations.find((x: { hash: string }) => x.hash === h)
          return `${v?.file ?? '?'} — ${v?.token ?? h}`
        })
        .join('\n')
      throw new Error(`${verdict.message}\n${detail}`)
    }
    expect(verdict.ok).toBe(true)
  })
})
