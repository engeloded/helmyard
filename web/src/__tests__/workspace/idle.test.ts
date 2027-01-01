import { describe, expect, it } from 'vitest'
import { idleCommands } from '@/lib/workspace/idle'
import { addPane, closePane, startWith, stepTab } from '@/lib/workspace/state'

describe('the commands that would change nothing', () => {
  it('are all but new ones for a page alone', () => {
    const idle = idleCommands(startWith('/'), 2)
    expect(idle).toEqual(expect.arrayContaining(['reopen', 'close', 'enlarge', 'left', 'next', 'tab 1', 'tab 7']))
    for (const command of ['split right', 'split down', 'new tab']) expect(idle).not.toContain(command)
  })

  it('go by the place of the pane', () => {
    const two = addPane(startWith('/'), '/history', 'right', 2)
    expect(idleCommands(two, 2)).toEqual(['reopen', 'left', 'up', 'down', 'next tab', 'previous tab', 'tab 2', 'tab 3', 'tab 4', 'tab 5', 'tab 6', 'tab 7', 'tab 8', 'tab 9'])
    expect(idleCommands(two, 3)).toContain('right')
    expect(idleCommands(two, 3)).not.toContain('left')
    expect(idleCommands(closePane(two, 3), 2)).not.toContain('reopen')
  })
})

describe('a step from tab to tab', () => {
  it('goes round, and nowhere with one tab', () => {
    const one = startWith('/')
    expect(stepTab(one, 'next')).toEqual(one)
    expect(idleCommands(one, 2)).toEqual(expect.arrayContaining(['next tab', 'previous tab']))
    const two = addPane(one, '/history', 'tab', 2)
    expect(idleCommands(two, 2)).not.toContain('next tab')
    expect(two.current).not.toBe(1)
    expect([stepTab(two, 'next').current, stepTab(two, 'previous').current]).toEqual([1, 1])
    expect(stepTab(stepTab(two, 'next'), 'next').current).toBe(two.current)
  })
})
