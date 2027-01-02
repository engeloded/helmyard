import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, screen, fireEvent, within, waitFor } from '@testing-library/react'
import { ElsewhereNotes } from '../components/tasks/ElsewhereNotes'
import { SessionTicket } from '../components/tasks/SessionTicket'
import { tellBoards, tellOrigin } from '../lib/tasks/origins'
import { TasksPage } from '../routes/pages/TasksPage'
import { make, resetWorld, snapshotOf, world } from './homeWorld'
import { renderInRouter } from './renderInRouter'
import { boardOf, boardsOf, onScreen, serve, taskApi, taskOf } from './tasksWorld'

vi.mock('../api/tasks', async () => (await import('./tasksWorld')).taskClient)
vi.mock('../api/client', async () => {
  const { world } = await import('./homeWorld')
  const { taskClient } = await import('./tasksWorld')
  return { ...taskClient, getAgents: () => Promise.resolve(world.agents), getAgentConfig: () => Promise.resolve(world.agentConfig), getAgentModels: (agent: string) => world.modelsOf(agent) }
})
vi.mock('../routes/shellContext', async () => {
  const { world } = await import('./homeWorld')
  return { useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast }) }
})

beforeEach(() => {
  resetWorld()
  sessionStorage.clear()
  Object.values(taskApi).forEach((call) => call.mockReset())
  world.snapshot = snapshotOf([])
  onScreen(true)
  serve([taskOf('A-1', { title: 'Of the first source' })])
})
afterEach(() => vi.unstubAllGlobals())

/** The Tasks page, with what the shell shows over every page. */
const openPage = (search: string) => renderInRouter(() => <><TasksPage /><ElsewhereNotes /></>, '/tasks', `/tasks${search}`)
const session = make({ id: 's2', label: 'Stop double refunds' })
const openSession = (ticket?: object) =>
  renderInRouter(() => (
    <>
      <SessionTicket session={session} project="P" ticket={ticket as never} stamp="1" onLinked={() => {}} />
      <ElsewhereNotes />
    </>
  ))
const linkedTo = { key: 'A-1', title: 'Of the first source', project: 'P', board: 'b' }

let count = 0
/** The daemon tells another source, which has these boards. */
const change = (board = boardOf({ origin: 'new' })) => {
  serve([taskOf('A-1', { title: 'Of the new source' })], board)
  return act(async () => tellOrigin('P', `new ${++count}`))
}
const kept = () => screen.findByRole('dialog', { name: 'What you had typed' })
const type = (field: HTMLElement, value: string) => fireEvent.change(field, { target: { value } })

describe('tickets that come from somewhere else now', () => {
  beforeEach(() => tellOrigin('P', 'first'))

  it('are read anew at once, which is said', async () => {
    openPage('?ticket=A-1')
    await screen.findByRole('region', { name: 'Ticket A-1' })
    await change()
    expect(await screen.findByRole('heading', { name: 'Of the new source' })).toBeInTheDocument()
    expect(world.toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'The tickets of P were read anew' }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it.each([['the same board', boardOf({ origin: 'new' })], ['a board of another name', boardOf({ id: 'other', origin: 'new' })]])('show a typed comment to copy, with %s', async (_what, board) => {
    openPage('?board=b&ticket=A-1')
    type(await screen.findByRole('textbox', { name: 'New comment' }), 'Half a thought')
    await change(board)
    const dialog = await kept()
    expect(dialog).toHaveTextContent('A-1, comment')
    expect(dialog).toHaveTextContent('Half a thought')
    if (board.id === 'b') expect(await screen.findByRole('textbox', { name: 'New comment', hidden: true })).toHaveValue('')
    else expect(await screen.findByText(/There is no board of that name/)).toBeInTheDocument()
    expect(world.toast).not.toHaveBeenCalled()
    // Enter at once does not drop the only copy, and nothing but its own button closes it.
    expect(within(dialog).getByRole('button', { name: 'Copy all' })).toHaveFocus()
    expect(within(dialog).queryByRole('button', { name: 'Close' })).toBeNull()
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(sessionStorage).toHaveLength(1)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Close and drop it' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(sessionStorage).toHaveLength(0)
  })

  it('show a title, a new ticket and a label, and begin without them', async () => {
    openPage('?ticket=A-1')
    fireEvent.click(await screen.findByRole('button', { name: 'Edit title' }))
    type(screen.getByRole('textbox', { name: 'Title' }), 'Half a title')
    type(screen.getByRole('combobox', { name: 'Add to labels' }), 'half a label')
    fireEvent.click(screen.getByRole('button', { name: 'New ticket' }))
    type(within(await screen.findByRole('dialog', { name: 'New ticket' })).getByLabelText('Title'), 'A new one')
    await change()
    const dialog = await kept()
    for (const text of ['Half a title', 'half a label', 'A new one']) expect(dialog).toHaveTextContent(text)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Close and drop it' }))
    expect(await screen.findByRole('heading', { name: 'Of the new source' })).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'New ticket' }))
    expect(within(await screen.findByRole('dialog', { name: 'New ticket' })).getByLabelText('Title')).toHaveValue('')
  })

  it('do not get a line back whose answer comes only then', async () => {
    let fail = (_: Error) => {}
    taskApi.change.mockReturnValue(new Promise((_, reject) => (fail = reject)))
    openPage('?ticket=A-1')
    fireEvent.click(await screen.findByRole('button', { name: 'Edit title' }))
    const title = screen.getByRole('textbox', { name: 'Title' })
    type(title, 'Half a title')
    fireEvent.keyDown(title, { key: 'Enter' })
    await waitFor(() => expect(taskApi.change).toHaveBeenCalled())
    await change()
    fireEvent.click(within(await kept()).getByRole('button', { name: 'Close and drop it' }))
    await act(async () => fail(new Error('No answer.')))
    expect(await screen.findByRole('heading', { name: 'Of the new source' })).toBeInTheDocument()
    expect(screen.queryByRole('textbox', { name: 'Title' })).toBeNull()
  })

  it('show the prompt of a start', async () => {
    taskApi.prompt.mockResolvedValue({ prompt: 'do A-1', agent: 'work', cwd: '/w', label: 'A-1', uses: [], unfilled: [] })
    serve([taskOf('A-1', { actions: [{ name: 'build', label: 'Build' }] })])
    openPage('')
    fireEvent.click(await screen.findByRole('button', { name: 'Build' }))
    const prompt = await screen.findByLabelText('Prompt')
    await waitFor(() => expect(prompt).toHaveValue('do A-1'))
    type(prompt, 'do it my way')
    type(screen.getByLabelText('Name'), 'my name for it')
    await change()
    expect(await kept()).toHaveTextContent('do it my way')
    expect(await kept()).toHaveTextContent('my name for it')
    expect(screen.queryByLabelText('Prompt')).toBeNull()
  })

  it.each([
    ['is being worked on', { key: 'A-1', done: false, confirm: true }, 'A-1 is being worked on'],
    ['was changed', { key: 'A-1', done: false, conflict: { field: 'status', from: 'Open', now: 'Shut', to: 'Doing', seen: 'Shut' } }, 'Somebody else changed this'],
  ])('end the question on the page of a session about a ticket that %s', async (_what, outcome, name) => {
    taskApi.change.mockResolvedValue([outcome])
    openSession(linkedTo)
    type(await screen.findByRole('combobox', { name: 'Status' }), 'Doing')
    await screen.findByRole('dialog', { name })
    await change()
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(taskApi.change).toHaveBeenCalledTimes(1)
  })

  it('do not drop the question of a change that is made as soon as the page shows the ticket', async () => {
    taskApi.change.mockResolvedValue([{ key: 'A-1', done: false, confirm: true }])
    // At once after the field is in the page, and before React runs the effects that can wait.
    const shown = new MutationObserver(() => {
      const status = screen.queryByRole('combobox', { name: 'Status' })
      if (!status) return
      shown.disconnect()
      type(status, 'Doing')
    })
    shown.observe(document.body, { childList: true, subtree: true })
    openSession(linkedTo)
    expect(await screen.findByRole('dialog', { name: 'A-1 is being worked on' })).toBeInTheDocument()
  })

  it('end the offer to link a ticket again that was made in the old source', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf('A-9'), lost: [] })
    taskApi.link.mockRejectedValue(new Error('No line.'))
    openSession()
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Create' }))
    await screen.findByRole('button', { name: 'Link again' })
    await change()
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(taskApi.link).toHaveBeenCalledTimes(1)
  })

  it('show what was written for a new ticket of a session, also if the board is gone', async () => {
    openSession()
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
    type(await screen.findByLabelText('Text (optional)'), 'What it is about')
    await change(boardOf({ id: 'other', origin: 'new' }))
    expect(await kept()).toHaveTextContent('What it is about')
    expect(screen.queryByRole('button', { name: 'Create' })).toBeNull()
  })

  it('leave what another frame of the window put aside to the window', async () => {
    renderInRouter(() => <ElsewhereNotes />)
    sessionStorage.setItem('sessionbay.kept-typed', JSON.stringify([{ project: 'P', label: 'A-1, comment', text: 'From a pane' }]))
    act(() => void window.dispatchEvent(new StorageEvent('storage')))
    expect(await kept()).toHaveTextContent('From a pane')
  })

  /** The daemon tells these boards, and the page reads them: with another one here, as only an end is told at once. */
  const tell = async (...boards: ReturnType<typeof boardOf>[]) => {
    const told = boards.map(({ id, origin }) => ({ id, origin }))
    const asked = taskApi.boards.mock.calls.length
    taskApi.boards.mockResolvedValue(boardsOf(...boards))
    await act(async () => {
      tellBoards('P', 'of', [...told, { id: 'passing by', origin: 'of 0' }])
      tellBoards('P', 'of', told)
    })
    await waitFor(() => expect(taskApi.boards.mock.calls.length).toBeGreaterThan(asked))
  }
  const begin = (...boards: ReturnType<typeof boardOf>[]) => {
    serve([taskOf('A-1')])
    taskApi.boards.mockResolvedValue(boardsOf(...boards))
    tellBoards('P', 'of', boards)
  }
  const [mine, other] = [boardOf({ origin: 'of 1' }), boardOf({ id: 'other', name: 'Other', origin: 'of 2' })]

  it.each(['?ticket=A-1', '?board=b&ticket=A-1'])('keep a typed comment in its field while their board has a problem that passes, at %s', async (address) => {
    begin(mine)
    openPage(address)
    type(await screen.findByRole('textbox', { name: 'New comment' }), 'Half a thought')
    // As after a restart: the source is slow, and so are its tickets.
    taskApi.list.mockRejectedValue(new Error('Not yet.'))
    taskApi.ticket.mockRejectedValue(new Error('Not yet.'))
    await tell({ ...mine, fields: [], can: { ...mine.can, comment: false }, problem: 'Jira is being asked.' })
    expect(await screen.findByText(/Jira is being asked/)).toBeVisible()
    expect(screen.getByRole('textbox', { name: 'New comment' })).toHaveValue('Half a thought')
    await tell(mine)
    await waitFor(() => expect(screen.queryByText(/Jira is being asked/)).toBeNull())
    expect(screen.getByRole('textbox', { name: 'New comment' })).toHaveValue('Half a thought')
    expect(sessionStorage).toHaveLength(0)
    expect(world.toast).not.toHaveBeenCalled()
  })

  it.each(['?ticket=A-1', '?board=b&ticket=A-1'])('stay open when another board is another one, is gone or is new, at %s', async (address) => {
    begin(mine, other)
    openPage(address)
    type(await screen.findByRole('textbox', { name: 'New comment' }), 'Half a thought')
    for (const boards of [[mine, { ...other, origin: 'of 3' }], [mine], [boardOf({ id: 'a', name: 'A new one', origin: 'of 4' }), mine]]) {
      await tell(...boards)
      expect(screen.getByRole('textbox', { name: 'New comment' })).toHaveValue('Half a thought')
    }
    expect(sessionStorage).toHaveLength(0)
    await tell(boardOf({ origin: 'of 5' }))
    expect(await kept()).toHaveTextContent('Half a thought')
  })

  it('keep the dialog that links one of this board when another board is another one, without what was written for that', async () => {
    begin(mine, other)
    openSession()
    fireEvent.click(await screen.findByRole('button', { name: 'Link a ticket' }))
    const write = async (text: string) => {
      fireEvent.click(await screen.findByRole('button', { name: 'New ticket from this session' }))
      type(await screen.findByLabelText('Text (optional)'), text)
    }
    type(await screen.findByRole('combobox', { name: 'Board' }), 'other')
    await write('For the other')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByLabelText('Text (optional)')).toBeNull())
    type(await screen.findByRole('combobox', { name: 'Board' }), 'b')
    await write('For mine')
    await tell(mine, { ...other, origin: 'of 3' })
    expect(screen.getByLabelText('Text (optional)')).toHaveValue('For mine')
    await tell(boardOf({ origin: 'of 5' }), { ...other, origin: 'of 3' })
    await waitFor(() => expect(screen.queryByLabelText('Text (optional)')).toBeNull())
    expect(await kept()).toHaveTextContent('For mine')
  })
})
