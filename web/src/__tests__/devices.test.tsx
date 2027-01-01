import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type Login } from '../api/types'
import { ActivityFeed } from '../components/ActivityFeed'
import type { Happening } from '../api/types'
import { DevicesPanel } from '../components/settings/DevicesPanel'
import { sortLogins, usedWords } from '../lib/devices'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ get: vi.fn(), rename: vi.fn(), end: vi.fn(), logOut: vi.fn(), toast: vi.fn() }))
vi.mock('../api/client', () => ({ getLogins: api.get, renameLogin: api.rename, endLogin: api.end, logOut: api.logOut }))

const NOW = Date.parse('2026-03-10T12:00:00Z')
const ago = (hours: number) => new Date(NOW - hours * 3_600_000).toISOString()
const login = (id: string, more: Partial<Login> = {}): Login => ({ id, name: id, created_at: ago(900), last_used_at: ago(5), active: false, current: false, ...more })

const HERE = login('here', { name: 'Firefox on Linux', current: true, active: true })
const PHONE = login('phone', { name: 'Safari on iPhone', last_used_at: ago(3) })
const OLD = login('old', { name: '', last_used_at: ago(100) })

beforeEach(() => {
  vi.useFakeTimers({ toFake: ['Date'], now: NOW })
  Object.values(api).forEach((mock) => mock.mockReset())
  api.get.mockResolvedValue([OLD, PHONE, HERE])
  api.rename.mockResolvedValue(undefined)
  api.end.mockResolvedValue(undefined)
  api.logOut.mockResolvedValue(undefined)
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

const rows = () => within(screen.getByRole('list', { name: 'Devices' })).getAllByRole('listitem')
const row = (name: string) => rows().find((item) => item.textContent?.includes(name))!

async function show() {
  renderInRouter(() => <DevicesPanel toast={api.toast} />)
  await screen.findByRole('list', { name: 'Devices' })
}

describe('usedWords', () => {
  it.each([
    [{ active: true, last_used_at: ago(50) }, 'Active now'],
    [{ active: false, last_used_at: ago(0) }, 'Used in the last hour or so'],
    [{ active: false, last_used_at: ago(0.9) }, 'Used in the last hour or so'],
    [{ active: false, last_used_at: ago(1.5) }, 'Used about 1 hour ago'],
    [{ active: false, last_used_at: ago(47) }, 'Used about 47 hours ago'],
    [{ active: false, last_used_at: ago(72) }, 'Used 3 days ago'],
  ])('%o', (part, words) => {
    expect(usedWords(login('x', part), NOW)).toBe(words)
  })
})

describe('sortLogins', () => {
  it('puts this device first, then the active ones, then by last use', () => {
    const active = login('active', { active: true, last_used_at: ago(200) })
    expect(sortLogins([OLD, PHONE, active, HERE]).map((one) => one.id)).toEqual(['here', 'active', 'phone', 'old'])
  })
})

describe('DevicesPanel', () => {
  it('lists the logins with what is known of each', async () => {
    await show()
    expect(rows()).toHaveLength(3)
    expect(rows()[0]).toHaveTextContent('Firefox on Linux')
    expect(rows()[0]).toHaveTextContent('This device')
    expect(rows()[0]).toHaveTextContent('Active now')
    expect(rows()[1]).toHaveTextContent('Used about 3 hours ago')
    expect(rows()[1]).not.toHaveTextContent('This device')
    expect(rows()[2]).toHaveTextContent('Unknown browser')
    expect(rows()[2]).toHaveTextContent('First logged in')
    expect(screen.getByText(/can do everything that you can do/)).toHaveTextContent('sessionbay logout')
  })

  it('shows a name as text, apart from the direction around it', async () => {
    api.get.mockResolvedValue([login('x', { name: '<img src=x> שלום' })])
    await show()
    expect(screen.getByText('<img src=x> שלום').tagName).toBe('BDI')
    expect(document.querySelector('img')).toBeNull()
  })

  it('says why the list cannot be read', async () => {
    api.get.mockRejectedValue(new Error('no daemon'))
    renderInRouter(() => <DevicesPanel toast={api.toast} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('no daemon')
  })

  it('says that it loads', async () => {
    api.get.mockReturnValue(new Promise(() => {}))
    renderInRouter(() => <DevicesPanel toast={api.toast} />)
    expect(await screen.findByText('Loading the devices…')).toBeInTheDocument()
  })

  const rename = (name: string) => {
    fireEvent.click(screen.getByRole('button', { name: `Rename ${name}` }))
    return screen.getByRole('textbox', { name: 'Name of this login' })
  }

  it('renames in place', async () => {
    await show()
    const input = rename('Safari on iPhone')
    expect(input).toHaveValue('Safari on iPhone')
    api.get.mockResolvedValue([HERE, { ...PHONE, name: 'My phone' }])
    fireEvent.change(input, { target: { value: ' My phone ' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(await screen.findByText('My phone')).toBeInTheDocument()
    expect(api.rename).toHaveBeenCalledWith('phone', 'My phone')
  })

  const pencil = (name: string) => screen.getByRole('button', { name: `Rename ${name}` })

  it('saves when the field is left with another name', async () => {
    await show()
    const input = rename('Safari on iPhone')
    fireEvent.change(input, { target: { value: 'My phone' } })
    await act(async () => void fireEvent.blur(input))
    expect(api.rename).toHaveBeenCalledWith('phone', 'My phone')
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('saves nothing when the field is left as it was', async () => {
    await show()
    fireEvent.blur(rename('Safari on iPhone'))
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(api.rename).not.toHaveBeenCalled()
  })

  it('saves once when Enter is followed by leaving the field', async () => {
    await show()
    const input = rename('Safari on iPhone')
    fireEvent.change(input, { target: { value: 'My phone' } })
    await act(async () => {
      fireEvent.keyDown(input, { key: 'Enter' })
      fireEvent.blur(input)
    })
    expect(api.rename).toHaveBeenCalledTimes(1)
  })

  it.each(['Enter', 'Escape'])('gives the focus back to the Rename button after %s', async (key) => {
    await show()
    const input = rename('Safari on iPhone')
    fireEvent.change(input, { target: { value: 'My phone' } })
    await act(async () => void fireEvent.keyDown(input, { key }))
    await waitFor(() => expect(pencil('Safari on iPhone')).toHaveFocus())
    expect(api.rename).toHaveBeenCalledTimes(key === 'Enter' ? 1 : 0)
  })

  it('leaves Enter and Escape to an input method that puts a word together', async () => {
    await show()
    const input = rename('Safari on iPhone')
    fireEvent.change(input, { target: { value: 'My ph' } })
    fireEvent.keyDown(input, { key: 'Enter', isComposing: true })
    fireEvent.keyDown(input, { key: 'Escape', keyCode: 229 })
    expect(screen.getByRole('textbox')).toHaveValue('My ph')
    expect(api.rename).not.toHaveBeenCalled()
  })

  it('does not take the focus back when the field was left for something else', async () => {
    await show()
    const input = rename('Safari on iPhone')
    fireEvent.change(input, { target: { value: 'My phone' } })
    await act(async () => void fireEvent.blur(input))
    expect(pencil('Safari on iPhone')).not.toHaveFocus()
  })

  it('can be saved again after a failure', async () => {
    await show()
    const input = rename('Safari on iPhone')
    fireEvent.change(input, { target: { value: 'My phone' } })
    api.rename.mockRejectedValueOnce(new Error('offline'))
    await act(async () => void fireEvent.keyDown(input, { key: 'Enter' }))
    await act(async () => void fireEvent.keyDown(screen.getByRole('textbox'), { key: 'Enter' }))
    expect(api.rename).toHaveBeenCalledTimes(2)
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('moves the focus to the heading once another login is ended', async () => {
    await show()
    const dialog = logOutOf('Safari on iPhone')
    api.get.mockResolvedValue([HERE, OLD])
    await confirm(dialog)
    await waitFor(() => expect(screen.getByRole('heading', { name: 'Devices' })).toHaveFocus())
  })

  it('leaves the name on Escape, and on an empty one', async () => {
    await show()
    fireEvent.keyDown(rename('Safari on iPhone'), { key: 'Escape' })
    const input = rename('Safari on iPhone')
    fireEvent.change(input, { target: { value: '   ' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(api.rename).not.toHaveBeenCalled()
  })

  it('keeps the editor and says why a name was refused', async () => {
    api.rename.mockRejectedValue(new APIError('too long', 400))
    await show()
    const input = rename('Safari on iPhone')
    fireEvent.change(input, { target: { value: 'x' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(api.toast).toHaveBeenCalledWith(expect.objectContaining({ description: 'too long' })))
    expect(screen.getByRole('textbox')).toHaveValue('x')
  })

  it('reloads when the renamed login is gone', async () => {
    api.rename.mockRejectedValue(new APIError('no such login', 404))
    await show()
    const input = rename('Safari on iPhone')
    api.get.mockResolvedValue([HERE])
    fireEvent.change(input, { target: { value: 'x' } })
    fireEvent.keyDown(input, { key: 'Enter' })
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(api.toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'That login is gone already' }))
  })

  const logOutOf = (name: string) => {
    fireEvent.click(within(row(name)).getByRole('button', { name: `Log out ${name}` }))
    return screen.getByRole('dialog')
  }
  const confirm = async (dialog: HTMLElement) => act(async () => void fireEvent.click(within(dialog).getByRole('button', { name: 'Log out' })))

  it('asks before it ends another login', async () => {
    await show()
    const dialog = logOutOf('Safari on iPhone')
    expect(api.end).not.toHaveBeenCalled()
    expect(dialog).not.toHaveTextContent('this browser')
    api.get.mockResolvedValue([HERE, OLD])
    await confirm(dialog)
    await waitFor(() => expect(rows()).toHaveLength(2))
    expect(api.end).toHaveBeenCalledWith('phone')
    expect(api.logOut).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('ends nothing when the question is answered with no', async () => {
    await show()
    fireEvent.click(within(logOutOf('Safari on iPhone')).getByRole('button', { name: 'Cancel' }))
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(api.end).not.toHaveBeenCalled()
  })

  it('takes a login that is gone already as done, and reads the list again', async () => {
    api.end.mockRejectedValue(new APIError('no such login', 404))
    await show()
    const dialog = logOutOf('Safari on iPhone')
    api.get.mockResolvedValue([HERE])
    await confirm(dialog)
    await waitFor(() => expect(rows()).toHaveLength(1))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('stays open and says why a login could not be ended', async () => {
    api.end.mockRejectedValue(new APIError('the ledger is busy', 500))
    await show()
    const dialog = logOutOf('Safari on iPhone')
    await confirm(dialog)
    expect(within(dialog).getByRole('alert')).toHaveTextContent('the ledger is busy')
  })

  it('logs this browser out as the Log out button does', async () => {
    await show()
    const dialog = logOutOf('Firefox on Linux')
    expect(dialog).toHaveTextContent('logs this browser out')
    await confirm(dialog)
    expect(api.logOut).toHaveBeenCalled()
    expect(api.end).not.toHaveBeenCalled()
  })
})

describe('ActivityFeed', () => {
  it('leaves out what a newer daemon tells that it has no words for', async () => {
    const items = [
      { at: ago(1), what: 'from_the_future', name: 'unheard of' },
      { at: ago(2), what: 'started', name: 'fix the build' },
    ] as Happening[]
    renderInRouter(() => <ActivityFeed items={items} />)
    expect(await screen.findByText('fix the build')).toBeInTheDocument()
    expect(screen.queryByText('unheard of')).toBeNull()
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
  })
})
