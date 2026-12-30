import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, it, expect } from 'vitest'
import { navItems } from '../routes/Nav'
import type { Healthz } from '../api/types'

describe('Tasks', () => {
  it('has a place in the menu only when the daemon says so', () => {
    const labels = (healthz: Healthz | null) => navItems(healthz).map((item) => item.label)
    expect(labels(null)).toEqual(['Overview', 'History', 'Browser', 'Settings'])
    expect(labels({ status: 'ok', tasks: 'off' })).toEqual(['Overview', 'History', 'Browser', 'Settings'])
    expect(labels({ status: 'ok', tasks: 'jira' })).toEqual(['Overview', 'History', 'Tasks', 'Browser', 'Settings'])
    expect(labels({ status: 'ok', editor: { installed: false, running: false } })).toEqual(['Overview', 'History', 'Browser', 'Settings'])
    // Also while it does not run: its page says what to do.
    expect(labels({ status: 'ok', editor: { installed: true, running: false } })).toEqual(['Overview', 'History', 'Editor', 'Browser', 'Settings'])
  })

  it('shows no text as HTML anywhere in the app', () => {
    const src = join(import.meta.dirname, '..')
    const files = readdirSync(src, { recursive: true, encoding: 'utf8' })
      .filter((f) => /\.tsx?$/.test(f) && !f.startsWith('__tests__'))
    expect(files.length).toBeGreaterThan(20)
    expect(files.filter((f) => /dangerouslySetInnerHTML|\.innerHTML\b/.test(readFileSync(join(src, f), 'utf8')))).toEqual([])
  })
})
