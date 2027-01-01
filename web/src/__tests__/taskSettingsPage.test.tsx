import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { BoardSettings } from '../api/tasks'
import { APIError } from '../api/types'
import { TaskSettingsPage } from '../routes/pages/TaskSettingsPage'
import { renderInRouter } from './renderInRouter'
import { boardOf, boardsOf } from './tasksWorld'

const api = vi.hoisted(() => ({ boards: vi.fn(), read: vi.fn(), check: vi.fn(), save: vi.fn() }))
const toast = vi.hoisted(() => vi.fn())
vi.mock('../api/client', () => ({
  getTaskBoards: () => api.boards(),
  getTaskSettings: (...args: unknown[]) => api.read(...args),
  checkTaskSettings: (...args: unknown[]) => api.check(...args),
  saveTaskSettings: (...args: unknown[]) => api.save(...args),
}))
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ snapshot: null, toast }) }))

const START = { root: '/made/up', backend: 'sqlite', sqlite: { path: '/made/up.db' }, ids: { prefix: 'SHOP' } }
const fileOf = (settings: object | string, more: Partial<BoardSettings> = {}): BoardSettings => ({
  file: '/made/shop.json', text: typeof settings === 'string' ? settings : JSON.stringify(settings), withheld: null, revision: 'r1', error: null,
  fixed: { root: 'it stays', 'ids.prefix': 'the tickets have it' }, ...more,
})
const refusal = (reason: string, key: string, message: string) => new APIError(message, 422, { reason, key })

beforeEach(() => {
  Object.values(api).forEach((call) => call.mockReset())
  toast.mockReset()
  api.boards.mockResolvedValue(boardsOf(boardOf({ id: 'shop', name: 'shop', settings: true }), boardOf({ id: 'plain', name: 'plain' })))
  api.read.mockResolvedValue(fileOf(START))
  api.check.mockResolvedValue(undefined)
  api.save.mockResolvedValue(undefined)
})

const open = async () => {
  renderInRouter(TaskSettingsPage, '/tasks/settings', '/tasks/settings?board=shop')
  await screen.findByRole('textbox', { name: 'Settings as text' })
}
const text = () => screen.getByRole<HTMLTextAreaElement>('textbox', { name: 'Settings as text' })
const settings = () => JSON.parse(text().value) as Record<string, unknown>
const saved = () => JSON.parse(api.save.mock.calls[0][1] as string) as unknown

describe('the settings of a board', () => {
  it('changes one and keeps all others', async () => {
    await open()
    expect(screen.queryByRole('button', { name: 'Save' })).toBeNull()
    await userEvent.type(screen.getByRole('textbox', { name: 'Daily backups' }), '3')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'Settings saved' })))
    expect(saved()).toEqual({ ...START, backup: { keep: 3 } })
    expect(api.save.mock.calls[0].slice(0, 1).concat(api.save.mock.calls[0][2])).toEqual(['shop', 'r1'])
  })

  it('shows what is fixed, with the reason, and no field of the other store', async () => {
    await open()
    const prefix = screen.getByRole<HTMLInputElement>('textbox', { name: 'Prefix' })
    expect([prefix.value, prefix.readOnly]).toEqual(['SHOP', true])
    expect(prefix).toHaveAccessibleDescription(/the tickets have it/)
    expect(screen.queryByRole('textbox', { name: 'Folder of the tickets' })).toBeNull()
  })

  it('says at the field what is wrong, and saves nothing until it is right', async () => {
    api.check.mockRejectedValue(refusal('settings_invalid', 'backup.keep', 'must be from 0 to 1000'))
    await open()
    await userEvent.type(screen.getByRole('textbox', { name: 'Daily backups' }), '-4')
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('must be from 0 to 1000')
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    expect(screen.getByRole('textbox', { name: 'Daily backups' })).toHaveAccessibleDescription(/must be from 0 to 1000/)
    await userEvent.click(within(alert).getByRole('button', { name: 'Go to it' }))
    expect(screen.getByRole('textbox', { name: 'Daily backups' })).toHaveFocus()
    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))
    expect(screen.queryByRole('alert')).toBeNull()
    expect(settings()).toEqual(START)
    expect(api.save).not.toHaveBeenCalled()
  })

  it('makes an axis, and takes it out again', async () => {
    await open()
    await userEvent.click(screen.getByRole('button', { name: 'Add an axis' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Name' }), 'area')
    await userEvent.type(screen.getByRole('textbox', { name: 'Values, one on each line' }), 'web{Enter}till')
    await userEvent.click(screen.getByRole('switch', { name: 'Every new ticket needs one' }))
    expect(settings().labels).toEqual({ axes: [{ name: 'area', values: ['web', 'till'], required: true }] })
    await userEvent.click(screen.getByRole('button', { name: 'Remove area' }))
    expect(settings()).toEqual(START)
  })

  it('does not save a part that is no JSON yet', async () => {
    await open()
    const report = screen.getByRole('textbox', { name: 'Report' })
    fireEvent.change(report, { target: { value: '{"axis":' } })
    expect(screen.getByText('This is not valid JSON yet.')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Save' })).toBeDisabled()
    fireEvent.change(report, { target: { value: '{"axis": "release"}' } })
    expect(settings().release).toEqual({ axis: 'release' })
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('asks before a new command may run', async () => {
    await open()
    await userEvent.type(screen.getByRole('textbox', { name: 'Command that knows them' }), './names{Enter}--all tests')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('./names "--all tests"')
    expect(api.save).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.save).toHaveBeenCalledTimes(1))
  })

  it('only stops publishing', async () => {
    api.read.mockResolvedValue(fileOf({ ...START, publish: { remote: 'git@host.example:a.git' } }))
    await open()
    expect(screen.getByText('git@host.example:a.git', { selector: 'section *' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Stop publishing' }))
    expect(settings()).toEqual(START)
  })

  it('keeps what was typed when the file was changed meanwhile', async () => {
    await open()
    await userEvent.type(screen.getByRole('textbox', { name: 'Daily backups' }), '3')
    api.save.mockRejectedValueOnce(new APIError('changed', 409, { reason: 'settings_changed' }))
    api.read.mockResolvedValue(fileOf({ ...START, backup: { keep: 9 } }, { revision: 'r2' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Keep my text' }))
    expect(settings().backup).toEqual({ keep: 3 })
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.save).toHaveBeenCalledTimes(2))
    expect(api.save.mock.calls[1][2]).toBe('r2')
  })

  it('takes a correction of the text where the fields cannot read it', async () => {
    api.read.mockResolvedValue(fileOf('{', { error: { key: '', message: 'is not valid JSON' } }))
    await open()
    expect(screen.getByRole('alert')).toHaveTextContent('The board cannot be used')
    fireEvent.change(text(), { target: { value: JSON.stringify(START) } })
    expect(await screen.findByRole('textbox', { name: 'Daily backups' })).toBeInTheDocument()
  })

  it('shows no text that has a login in it', async () => {
    api.read.mockResolvedValue(fileOf('', { text: null, withheld: 'there is a login' }))
    renderInRouter(TaskSettingsPage, '/tasks/settings', '/tasks/settings?board=shop')
    expect(await screen.findByRole('alert')).toHaveTextContent('there is a login')
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('says so where no board has settings', async () => {
    api.boards.mockResolvedValue(boardsOf(boardOf()))
    renderInRouter(TaskSettingsPage, '/tasks/settings')
    await act(async () => {})
    expect(await screen.findByText('No board here has settings of its own.')).toBeInTheDocument()
    expect(api.read).not.toHaveBeenCalled()
  })
})
