import { mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { findInSource, isStatusBox, lintStatusBoxes } from '../../scripts/status-box-lint.mjs'

// The guard against a banner or a chip made by hand, and against a state that looks its own way on one
// surface (docs/design.md).

const boxes = (tsx: string) => findInSource('Example.tsx', tsx).boxes.map((box) => box.classes)

describe('status-box-lint', () => {
  it('the sources have none', () => {
    expect(lintStatusBoxes('src')).toEqual([])
  })

  it.each([
    ['a banner', '<p className="rounded-md border border-destructive/50 bg-destructive/10 px-3 py-2">No</p>'],
    ['a tint with room', "<div className={cn('px-4', bad && 'bg-warning-soft')} />"],
    ['a constant that an element names', "const NOTE = 'px-2 py-1'\nconst x = <p className={cn(NOTE, 'bg-success-soft')} />"],
    ['a map of looks', "const MARKS = { error: 'border-destructive-border text-destructive-text' }"],
    ['an edge from a variable', '<span className="border border-[hsl(var(--news-border)/0.6)]" />'],
  ])('fails on %s', (_, tsx) => {
    expect(boxes(tsx)).toHaveLength(1)
  })

  it.each([
    ['a progress segment', '<div className="h-full rounded-full bg-success" />'],
    ['a row of a diff', "<span data-line={1} className={cn('pr-3', added && 'bg-success-soft')} />"],
    ['a card that waits', '<section data-asks><h2 className="border-b bg-warning-soft px-4">Waiting</h2></section>'],
    ['a control', '<Link to="/" className="border-warning-border bg-warning-soft px-2" />'],
    ['words in a status colour', '<p className="px-2 text-warning-foreground">Careful</p>'],
  ])('lets %s be', (_, tsx) => {
    expect(boxes(tsx)).toEqual([])
  })

  it('names what to use instead', () => {
    expect(isStatusBox('bg-news-soft px-2')).toBe(true)
    const dir = mkdtempSync(path.join(tmpdir(), 'boxes-'))
    writeFileSync(path.join(dir, 'Bad.tsx'), '<p className="bg-news-soft px-2">New</p>')
    const [message] = lintStatusBoxes(dir)
    rmSync(dir, { recursive: true })
    expect(message).toMatch(/Bad\.tsx:1 .*Alert or Badge .*docs\/design\.md/)
  })

  it('fails on something that pulses', () => {
    const dir = mkdtempSync(path.join(tmpdir(), 'pulse-'))
    writeFileSync(path.join(dir, 'Bad.tsx'), '<p className="animate-pulse">Loading</p>')
    const [message] = lintStatusBoxes(dir)
    rmSync(dir, { recursive: true })
    expect(message).toMatch(/Bad\.tsx:1 pulses/)
  })

  it('fails on a face that is not one of the three', () => {
    const dir = mkdtempSync(path.join(tmpdir(), 'face-'))
    writeFileSync(path.join(dir, 'Bad.tsx'), `<p className="font-serif" />\n<p className="font-['Arial']" />\n<p style={{ fontFamily: 'Arial' }} />\n<p className="[font-family:Arial]" />\n<text fontFamily="Arial" />\n<p className="font-[inherit] font-sans font-[550]" />`)
    writeFileSync(path.join(dir, 'bad.css'), "a { font-family: 'Geist', sans-serif; }\nb { font-family: Arial; }")
    const found = lintStatusBoxes(dir)
    rmSync(dir, { recursive: true })
    expect(found.map((message) => message.slice(0, 9)).sort()).toEqual(['Bad.tsx:1', 'Bad.tsx:2', 'Bad.tsx:3', 'Bad.tsx:4', 'Bad.tsx:5', 'bad.css:2'])
  })

  it('fails on a text size that is not on the scale', () => {
    const dir = mkdtempSync(path.join(tmpdir(), 'size-'))
    writeFileSync(path.join(dir, 'Bad.tsx'), `<p className="text-[13px]" />\n<p className="md:text-[1.1rem]" />\n<p className="font-mono text-[15px]" />\n<p className="font-mono text-[13px]" />\n<h1 className="font-display text-[2rem]" />\n<p className="text-sm text-[0.5em]" />\n<p className="text-[13px]">a</p><code className="font-mono" />\n<p className="text-[length:13px]" />\n<p className="text-[clamp(13px,2vw,15px)]" />\n<p style={{ fontSize: 13 }} />\n<h1 className="font-display text-[clamp(1rem,2cqw,2rem)]" />\n<p className="text-[3vw]" />\n<p style={{ fontSize: '0.5em' }} />\nconst terminal = { fontSize: 14 }`)
    writeFileSync(path.join(dir, 'bad.css'), 'a { font-size: 13px; }\nb { font-size: clamp(1rem, 2vw, 2rem); }\nc { font-size: 0.5em; }')
    const found = lintStatusBoxes(dir)
    rmSync(dir, { recursive: true })
    expect(found.map((message) => message.slice(0, 9))).toEqual(['Bad.tsx:1', 'Bad.tsx:2', 'Bad.tsx:3', 'Bad.tsx:7', 'Bad.tsx:8', 'Bad.tsx:9', 'Bad.tsx:1', 'Bad.tsx:1', 'bad.css:1', 'bad.css:2'])
  })

  it('fails on a state that looks its own way', () => {
    const { looks } = findInSource('Example.tsx', '<><StateDot tone="live" label="" /><Badge variant="news">finished</Badge></>')
    expect(looks).toHaveLength(2)
  })
})
