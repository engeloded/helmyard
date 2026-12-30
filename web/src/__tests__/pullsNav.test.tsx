import { describe, it, expect, vi } from 'vitest'
import { screen, within } from '@testing-library/react'
import type { Healthz } from '../api/types'
import { navItems } from '../routes/Nav'
import { Dock } from '../routes/Dock'
import { renderInRouter } from './renderInRouter'

const shell = vi.hoisted(() => ({ healthz: null as Healthz | null }))
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))
vi.mock('../components/LiveNow', () => ({ LiveNow: () => null }))

const all: Healthz = { status: 'ok', github: 'on', tasks: 'jira', editor: { installed: true, running: true } }

it('has a place in the menu only while it is on', () => {
  const labels = (healthz: Healthz) => navItems(healthz).map((item) => item.label)
  expect(labels({ status: 'ok', github: 'off' })).toEqual(['Overview', 'History', 'Browser', 'Settings'])
  expect(labels({ status: 'ok', github: 'on' })).toEqual(['Overview', 'History', 'Pull requests', 'Browser', 'Settings'])
})

describe('the dock of a phone', () => {
  const dock = async (healthz: Healthz) => {
    shell.healthz = healthz
    renderInRouter(() => <Dock place="thumb" onNew={() => {}} onResume={() => {}} />)
    const nav = await screen.findByRole('navigation', { name: 'Mobile primary' })
    return within(nav).getAllByRole('link').map((link) => link.textContent)
  }
  it('calls it PRs', async () => {
    expect(await dock({ status: 'ok', github: 'on' })).toEqual(['Overview', 'PRs', 'Settings'])
  })
  it('leaves it out when there are five pages', async () => {
    expect(await dock(all)).toEqual(['Overview', 'Tasks', 'Editor', 'Settings'])
  })
  it('has it with four', async () => {
    expect(await dock({ ...all, tasks: 'off' })).toEqual(['Overview', 'PRs', 'Editor', 'Settings'])
  })
})
