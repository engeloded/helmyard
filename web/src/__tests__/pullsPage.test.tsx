import { describe, it, expect, vi, beforeEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { Pull, PullList } from '../api/types'
import { PullsPage } from '../routes/pages/PullsPage'
import * as pane from '../lib/workspace/pane'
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
  it('lists by state, shows text only as text, links to native details, and filters', async () => {
    api.get.mockResolvedValue(list({ items: [failed, pull('waits'), pull('asked', { role: 'review', group: undefined, reason: undefined, author: 'colleague' })], truncated: true, partial: true }))
    const { container } = page()
    const region = await screen.findByRole('region', { name: 'Failed' })
    expect(screen.getAllByRole('region').map((r) => r.getAttribute('aria-label'))).toEqual(['Failed', 'Waiting', 'For your review'])
    const title = within(region).getByRole('link', { name: '<img src=x onerror=alert(1)>' })
    expect(title).toHaveAttribute('href', '/pulls?pr=https%3A%2F%2Fgithub.com%2Facme%2Fshop%2Fpull%2F12')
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

  it('opens and switches details, and closes back to the filtered list', async () => {
    api.get.mockResolvedValue(list({ items: [pull('a'), pull('b', { number: 15, url: 'https://github.com/acme/shop/pull/15' }), pull('other', { branch: 'feat/other' })] }))
    page()
    const filter = await screen.findByRole('searchbox', { name: 'Filter pull requests' })
    fireEvent.change(filter, { target: { value: 'cart' } })
    fireEvent.click(screen.getByRole('link', { name: 'Title of a' }))
    const detail = await screen.findByRole('region', { name: 'Pull request details' })
    expect(detail).toHaveFocus()
    expect(within(detail).getByRole('heading', { name: 'Title of a' })).toBeInTheDocument()
    expect(within(detail).getByText('Needs a review')).toBeInTheDocument()
    const github = within(detail).getByRole('link', { name: 'Open on GitHub' })
    expect(github).toHaveAttribute('href', 'https://github.com/acme/shop/pull/12')
    expect(github).toHaveAttribute('target', '_blank')
    expect(github).toHaveAttribute('rel', 'noopener noreferrer')
    fireEvent.click(screen.getByRole('link', { name: 'Title of b' }))
    expect(await within(detail).findByRole('heading', { name: 'Title of b' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Title of b' })).toHaveAttribute('aria-current', 'page')
    fireEvent.click(within(detail).getByRole('link', { name: 'Close details' }))
    await waitFor(() => expect(detail).not.toBeInTheDocument())
    expect(filter).toHaveValue('cart')
    expect(screen.getByRole('link', { name: 'Title of b' })).toHaveFocus()
    expect(screen.queryByRole('link', { name: 'Title of other' })).toBeNull()
  })

  it('opens cached PRs from a notification or canonical GitHub address', async () => {
    api.get.mockResolvedValue(list({ items: [pull('a'), pull('b', { number: 15, url: 'https://github.com/acme/shop/pull/15', checks: { total: 2, passed: 1, running: 1, failed: 0 } })] }))
    for (const target of ['b', 'https://github.com/ACME/shop/pull/15']) {
      const view = page('/pulls?pr=' + encodeURIComponent(target))
      const detail = await screen.findByRole('region', { name: 'Pull request details' })
      expect(await within(detail).findByRole('heading', { name: 'Title of b' })).toBeInTheDocument()
      expect(within(detail).getByText('1 passed · 1 running')).toBeInTheDocument()
      view.unmount()
    }
  })

  it('opens an uncached GitHub address with its identity and an explicit GitHub link', async () => {
    api.get.mockResolvedValue(list({ status: 'off' }))
    page('/pulls?pr=https%3A%2F%2Fgithub.com%2Facme%2Fshop%2Fpull%2F33')
    const detail = await screen.findByRole('region', { name: 'Pull request details' })
    expect(within(detail).getByRole('heading', { name: 'acme/shop #33' })).toBeInTheDocument()
    expect(within(detail).getByText('SessionBay has no cached details for this pull request.')).toBeInTheDocument()
    expect(within(detail).getByRole('link', { name: 'Open on GitHub' })).toHaveAttribute('href', 'https://github.com/acme/shop/pull/33')
    fireEvent.click(within(detail).getByRole('link', { name: 'Close details' }))
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Pull requests' })).toHaveFocus())
  })

  it('reports a missing notification target without claiming it closed', async () => {
    api.get.mockResolvedValue(list())
    page('/pulls?pr=gone')
    expect(await screen.findByText('SessionBay has no cached details for this pull request.')).toBeInTheDocument()
    expect(screen.queryByRole('link', { name: 'Open on GitHub' })).toBeNull()
  })

  it('does not take keyboard focus when a background pane restores PR details', async () => {
    const focus = vi.spyOn(pane, 'mayTakeFocus').mockReturnValue(false)
    try {
      api.get.mockResolvedValue(list({ items: [pull('a')] }))
      page('/pulls?pr=a')
      const detail = await screen.findByRole('region', { name: 'Pull request details' })
      expect(await within(detail).findByRole('heading', { name: 'Title of a' })).toBeInTheDocument()
      expect(detail).not.toHaveFocus()
    } finally {
      focus.mockRestore()
    }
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
