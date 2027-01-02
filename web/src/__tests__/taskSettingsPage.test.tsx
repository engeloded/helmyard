import { createMemoryHistory } from '@tanstack/react-router'
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { BoardSettings, TaskBoards } from '../api/tasks'
import { APIError } from '../api/types'
import { hasEdits, PAGE } from '../lib/workspace/edits'
import { TaskSettingsPage } from '../routes/pages/TaskSettingsPage'
import { ElsewhereNotes } from '../components/tasks/ElsewhereNotes'
import { tellBoards, tellOrigin } from '../lib/tasks/origins'
import { renderInRouter } from './renderInRouter'
import { boardOf, boardsOf, projectOf } from './tasksWorld'

const api = vi.hoisted(() => ({ projects: vi.fn(), boards: vi.fn(), read: vi.fn(), check: vi.fn(), save: vi.fn() }))
const toast = vi.hoisted(() => vi.fn())
vi.mock('../api/tasks', () => ({
  getTaskProjects: () => api.projects(),
  getTaskBoards: async (project: string) => {
    const told = (await api.boards(project)) as TaskBoards
    return { ...told, boards: told.boards.map((board) => ({ ...board, project })) }
  },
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

const ofBoards = (name: string) => ({ ...projectOf(name), source: { id: 'builtin', name: 'SessionBay Tasks' } })

beforeEach(() => {
  Object.values(api).forEach((call) => call.mockReset())
  toast.mockReset()
  localStorage.clear()
  api.projects.mockResolvedValue([ofBoards('store')])
  api.boards.mockResolvedValue(boardsOf(boardOf({ id: 'shop', name: 'shop', settings: true }), boardOf({ id: 'plain', name: 'plain' })))
  api.read.mockResolvedValue(fileOf(START))
  api.check.mockResolvedValue(undefined)
  api.save.mockResolvedValue({ revision: 'r9' })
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
    expect(api.save.mock.calls[0].slice(0, 1).concat(api.save.mock.calls[0][2])).toEqual([{ project: 'store', id: 'shop', origin: 'seen' }, 'r1'])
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
    await userEvent.type(screen.getByRole('textbox', { name: 'Command that knows them' }), './names "--all  tests" ""')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent('./names "--all  tests" ""', { normalizeWhitespace: false })
    expect(api.save).not.toHaveBeenCalled()
    await userEvent.click(within(dialog).getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(api.save).toHaveBeenCalledTimes(1))
    expect(saved()).toMatchObject({ test_labels: { command: ['./names', '--all  tests', ''] } })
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

  it('shows the boards of the project that is chosen, and never guesses one', async () => {
    api.projects.mockResolvedValue([projectOf('jira'), ofBoards('store'), ofBoards('till')])
    const history = createMemoryHistory({ initialEntries: ['/tasks/settings?board=shop'] })
    renderInRouter(TaskSettingsPage, '/tasks/settings', undefined, history)
    expect(await screen.findByText(/Choose the one that is meant/)).toBeInTheDocument()
    expect(api.boards).not.toHaveBeenCalled()
    const chooser = screen.getByRole('combobox', { name: 'Project' })
    expect(within(chooser).queryByRole('option', { name: 'jira' })).toBeNull()
    await userEvent.selectOptions(chooser, 'till')
    await screen.findByRole('textbox', { name: 'Settings as text' })
    expect(api.read).toHaveBeenCalledWith({ project: 'till', id: 'shop' })
    await waitFor(() => expect(history.location.search).toBe('?project=till&board=shop'))
    expect(screen.getByRole('link', { name: 'Tasks' })).toHaveAttribute('href', '/tasks?project=till&board=shop')
  })

  it('keeps the board of the address when its project is chosen, and not when another one is', async () => {
    api.projects.mockResolvedValue([ofBoards('store'), ofBoards('garden')])
    api.boards.mockResolvedValue(boardsOf(boardOf({ id: 'beds', name: 'beds', settings: true }), boardOf({ id: 'trees', name: 'trees', settings: true })))
    const history = createMemoryHistory({ initialEntries: ['/tasks/settings?board=trees'] })
    renderInRouter(TaskSettingsPage, '/tasks/settings', undefined, history)
    await userEvent.selectOptions(await screen.findByRole('combobox', { name: 'Project' }), 'garden')
    await screen.findByRole('textbox', { name: 'Settings as text' })
    expect(history.location.search).toBe('?project=garden&board=trees')
    expect(api.read.mock.calls).toEqual([[{ project: 'garden', id: 'trees' }]])
    await userEvent.selectOptions(screen.getByRole('combobox', { name: 'Project' }), 'store')
    await waitFor(() => expect(history.location.search).toBe('?project=store&board=beds'))
  })

  it('names a project that is not there', async () => {
    renderInRouter(TaskSettingsPage, '/tasks/settings', '/tasks/settings?project=gone')
    expect(await screen.findByText('There is no project of that name.')).toBeInTheDocument()
  })

  it('has nothing for a project whose tickets come from elsewhere', async () => {
    api.projects.mockResolvedValue([projectOf('jira'), ofBoards('store')])
    renderInRouter(TaskSettingsPage, '/tasks/settings', '/tasks/settings?project=jira')
    expect(await screen.findByText('This project has no boards with settings of their own.')).toBeInTheDocument()
    expect(api.boards).not.toHaveBeenCalled()
  })

  it('says so where no board has settings', async () => {
    api.boards.mockResolvedValue(boardsOf(boardOf()))
    renderInRouter(TaskSettingsPage, '/tasks/settings')
    await act(async () => {})
    expect(await screen.findByText('No board here has settings of its own.')).toBeInTheDocument()
    expect(api.read).not.toHaveBeenCalled()
  })

  it('saves only by Save, also while something else is changed', async () => {
    api.read.mockResolvedValue(fileOf({ ...START, publish: { remote: 'git@host.example:a.git' } }))
    await open()
    await userEvent.type(screen.getByRole('textbox', { name: 'Daily backups' }), '3')
    await userEvent.click(screen.getByRole('button', { name: 'Add an axis' }))
    await userEvent.click(screen.getByRole('button', { name: 'Remove Axis 1' }))
    await userEvent.click(screen.getByRole('button', { name: 'Stop publishing' }))
    expect(api.save).not.toHaveBeenCalled()
  })

  it('goes to the part of an axis that is refused', async () => {
    api.check.mockRejectedValue(refusal('settings_invalid', 'labels.axes[0].name', 'must not be empty'))
    await open()
    await userEvent.click(screen.getByRole('button', { name: 'Add an axis' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Go to it' }))
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveFocus()
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveAccessibleDescription(/must not be empty/)
  })

  it('can be saved after a check that got no answer', async () => {
    api.check.mockRejectedValue(new APIError('gone for a moment', 503, {}))
    await open()
    await userEvent.type(screen.getByRole('textbox', { name: 'Daily backups' }), '3')
    expect(await screen.findByRole('alert')).toHaveTextContent('gone for a moment')
    expect(screen.getByRole('button', { name: 'Save' })).toBeEnabled()
  })

  it('has nothing unsaved after a save, even if the file cannot be read again', async () => {
    await open()
    await userEvent.type(screen.getByRole('textbox', { name: 'Daily backups' }), '3')
    api.read.mockRejectedValue(new Error('gone'))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.queryByRole('button', { name: 'Discard' })).toBeNull())
    expect(settings().backup).toEqual({ keep: 3 })
  })

  it('leaves a late answer about a conflict after Discard', async () => {
    await open()
    let answer = (_: BoardSettings) => {}
    api.check.mockRejectedValue(new APIError('changed', 409, { reason: 'settings_changed' }))
    api.read.mockImplementation(() => new Promise<BoardSettings>((done) => (answer = done)))
    await userEvent.type(screen.getByRole('textbox', { name: 'Daily backups' }), '3')
    await waitFor(() => expect(api.read).toHaveBeenCalledTimes(2))
    await userEvent.click(screen.getByRole('button', { name: 'Discard' }))
    await act(async () => answer(fileOf(START, { revision: 'r2' })))
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('keeps what is half typed in a field while the text is broken', async () => {
    await open()
    fireEvent.change(screen.getByRole('textbox', { name: 'Report' }), { target: { value: '{"axis":' } })
    const before = text().value
    fireEvent.change(text(), { target: { value: '{' } })
    expect(screen.getByRole('textbox', { name: 'Report' })).toBeDisabled()
    fireEvent.change(text(), { target: { value: before } })
    expect(screen.getByRole('textbox', { name: 'Report' })).toHaveValue('{"axis":')
  })

  it('has the window know of changes, which closes tabs and panes', async () => {
    await open()
    expect(hasEdits(PAGE)).toBe(false)
    fireEvent.change(text(), { target: { value: '{' } })
    expect(hasEdits(PAGE)).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: 'Discard' }))
    expect(hasEdits(PAGE)).toBe(false)
  })

  it('stays with its board when another comes first in the list', async () => {
    const history = createMemoryHistory({ initialEntries: ['/tasks/settings'] })
    renderInRouter(TaskSettingsPage, '/tasks/settings', undefined, history)
    await screen.findByRole('textbox', { name: 'Settings as text' })
    expect(history.location.search).toBe('?project=store&board=shop')
  })

  it('names the error of the switch of an axis', async () => {
    api.check.mockRejectedValue(refusal('settings_invalid', 'labels.axes[0].required', 'must be true or false'))
    await open()
    await userEvent.click(screen.getByRole('button', { name: 'Add an axis' }))
    await screen.findByRole('alert')
    expect(screen.getByRole('switch', { name: 'Every new ticket needs one' })).toHaveAccessibleDescription(/must be true or false/)
  })

  it('leaves a command alone that a field would change', async () => {
    api.read.mockResolvedValue(fileOf({ ...START, test_labels: { command: ['./names', 'a\r\nb'] } }))
    await open()
    expect(screen.getByRole('textbox', { name: 'Command that knows them' })).toHaveAttribute('readonly')
    expect(screen.getByText(/change the command in the text below/)).toBeInTheDocument()
  })
})

describe('settings whose board comes from somewhere else now', () => {
  it('are shown to copy, also a field that could not be read yet, and the form goes', async () => {
    tellOrigin('store', 'first')
    renderInRouter(() => <><TaskSettingsPage /><ElsewhereNotes /></>, '/tasks/settings', '/tasks/settings?project=store&board=shop')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Daily backups' }), '3')
    fireEvent.change(screen.getByRole('textbox', { name: 'Report' }), { target: { value: '{"axis": half' } })
    api.boards.mockResolvedValue(boardsOf(boardOf({ id: 'other', settings: true })))
    await act(async () => tellOrigin('store', 'second'))
    const dialog = await screen.findByRole('dialog', { name: 'What you had typed' })
    expect(dialog).toHaveTextContent('"keep": 3')
    expect(dialog).toHaveTextContent('{"axis": half')
    expect(await screen.findByText('There is no board of that name.')).toBeInTheDocument()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Close and drop it' }))
  })

  it('stay as they are typed when a repair tells where the board is', async () => {
    tellBoards('store', 'of', [{ id: 'shop', origin: 'of' }])
    api.boards.mockResolvedValue(boardsOf(boardOf({ id: 'shop', settings: true, origin: 'of', problem: 'A slip.' }), boardOf({ id: 'other', settings: true, origin: 'of 1' })))
    renderInRouter(() => <><TaskSettingsPage /><ElsewhereNotes /></>, '/tasks/settings', '/tasks/settings?project=store&board=shop')
    await userEvent.type(await screen.findByRole('textbox', { name: 'Daily backups' }), '3')
    const reads = api.read.mock.calls.length
    api.boards.mockResolvedValue(boardsOf(boardOf({ id: 'shop', settings: true, origin: 'of 7' })))
    const asked = api.boards.mock.calls.length
    await act(async () => {
      tellBoards('store', 'of', [{ id: 'shop', origin: 'of 7' }, { id: 'other', origin: 'of 1' }])
      tellBoards('store', 'of', [{ id: 'shop', origin: 'of 7' }])
    })
    await waitFor(() => expect(api.boards.mock.calls.length).toBeGreaterThan(asked))
    expect(screen.getByRole('textbox', { name: 'Daily backups' })).toHaveValue('3')
    expect(api.read).toHaveBeenCalledTimes(reads)
  })
})
