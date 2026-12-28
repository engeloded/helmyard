import { describe, it, expect, vi, beforeEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { Pull, PullList } from '../api/types'
import { PullsPage } from '../routes/pages/PullsPage'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ get: vi.fn(), refresh: vi.fn(), connect: vi.fn() }))
vi.mock('../api/client', () => ({ getPulls: api.get, refreshPulls: api.refresh, connectGitHub: api.connect }))
const shell = vi.hoisted(() => ({ snapshot: null, healthz: null }))
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))

const pull = (id: string, more: Partial<Pull> = {}): Pull => ({
  id, role: 'mine', repo: 'acme/shop', number: 12, title: `Title of ${id}`, url: 'https://github.com/acme/shop/pull/12', branch: 'feat/cart',
  base: 'main', draft: false, auto_merge: false, group: 'waiting', reason: 'review', updated_at: new Date(Date.now() - 3600_000).toISOString(), ...more,
})
const list = (more: Partial<PullList> = {}): PullList => ({
  status: 'on', login: 'someone', fetched_at: new Date(Date.now() - 120_000).toISOString(), stale: false, refreshing: false, truncated: false, partial: false, items: [], ...more,
})

const failed = pull('failed', {
  group: 'failed', reason: undefined, title: '<img src=x onerror=alert(1)>',
  checks: { total: 8, passed: 1, failed: 7, running: 0, failures: [{ name: 'lint', url: 'https://ci.example.com/1' }, { name: 'unit', url: 'javascript:alert(1)' }] },
})

beforeEach(() => Object.values(api).forEach((call) => call.mockReset()))

const page = (entry = '/pulls') => renderInRouter(PullsPage, '/pulls', entry)

describe('PullsPage', () => {
  it('lists by state, shows text only as text, links to GitHub, and filters', async () => {
    api.get.mockResolvedValue(list({ items: [failed, pull('waits'), pull('asked', { role: 'review', group: undefined, reason: undefined, author: 'colleague' })], truncated: true, partial: true }))
    const { container } = page()
    const region = await screen.findByRole('region', { name: 'Failed' })
    expect(screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toEqual(['Failed', 'Waiting', 'For your review'])
    const title = within(region).getByRole('link', { name: '<img src=x onerror=alert(1)>' })
    expect(title).toHaveAttribute('rel', 'noopener noreferrer')
    expect(title).toHaveAttribute('target', '_blank')
    expect(container.querySelector('img')).toBeNull()
    expect(within(region).getByRole('link', { name: 'lint' })).toHaveAttribute('href', 'https://ci.example.com/1')
    expect(within(region).queryByRole('link', { name: 'unit' })).toBeNull()
    expect(within(region).getByText('and 5 more')).toBeInTheDocument()
    expect(within(region).getAllByText('7 of 8 failed').length).toBeGreaterThan(0)
    expect(screen.getByText('Showing the 50 that changed last.')).toBeInTheDocument()
    expect(screen.getByText(/Some organizations did not answer/)).toBeInTheDocument()

    const filter = screen.getByRole('searchbox', { name: 'Filter pull requests' })
    fireEvent.change(filter, { target: { value: 'waits' } })
    expect(screen.queryByRole('region', { name: 'Failed' })).toBeNull()
    fireEvent.change(filter, { target: { value: 'nothing such' } })
    expect(screen.getByText('No pull request matches the filter.')).toBeInTheDocument()
  })

  it('goes to the one an alert names, or says that it is gone', async () => {
    api.get.mockResolvedValue(list({ items: [pull('a'), pull('b')] }))
    const first = page('/pulls?pr=b')
    await screen.findByText('Title of b')
    await waitFor(() => expect(document.activeElement).toHaveAttribute('data-pull', 'b'))
    first.unmount()
    page('/pulls?pr=gone')
    expect(await screen.findByText('This pull request is no longer open.')).toBeInTheDocument()
  })

  it('says why the list is old, and tries again unless GitHub said to wait', async () => {
    const error = { reason: 'auth', message: 'gh is not logged in.', since: '' }
    api.get.mockResolvedValue(list({ items: [pull('a')], stale: true, error }))
    api.refresh.mockResolvedValue(list({ items: [pull('a')] }))
    const first = page()
    expect(await screen.findByRole('alert')).toHaveTextContent('gh is not logged in. Showing what was read 2m ago.')
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
    fireEvent.click(screen.getByRole('button', { name: 'Read GitHub again' }))
    expect(api.refresh).toHaveBeenCalledTimes(2)
    first.unmount()

    api.get.mockResolvedValue(list({ error: { ...error, must_wait: true, retry_at: new Date(Date.now() + 600_000).toISOString() } }))
    page()
    expect(await screen.findByRole('alert')).toHaveTextContent('Next try at')
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Read GitHub again' })).toBeDisabled()
  })

  it('offers to turn it on', async () => {
    api.get.mockResolvedValue(list({ status: 'off', fetched_at: undefined }))
    api.connect.mockResolvedValue(list({ fetched_at: undefined, refreshing: false }))
    page()
    fireEvent.click(await screen.findByRole('button', { name: 'Turn on' }))
    expect(api.connect).toHaveBeenCalledWith(true)
    expect(await screen.findByText('Reading your pull requests…')).toBeInTheDocument()
  })

  it('says what is needed without gh, what there is none of, and what failed', async () => {
    api.get.mockResolvedValue(list({ status: 'missing' }))
    const first = page()
    expect(await screen.findByText('This needs the program gh')).toBeInTheDocument()
    first.unmount()
    api.get.mockResolvedValue(list())
    const second = page()
    expect(await screen.findByText('You have no open pull requests.')).toBeInTheDocument()
    second.unmount()
    api.get.mockRejectedValue(new Error('no daemon'))
    page()
    expect(await screen.findByRole('alert')).toHaveTextContent('The pull requests could not be read: no daemon')
  })
})
