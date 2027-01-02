import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent, within, waitFor } from '@testing-library/react'
import type { TaskLook } from '../api/tasks'
import { APIError } from '../api/types'
import { orderPlan, partsIn, shifted } from '../lib/tasks/plans'
import { resetWorld, world } from './homeWorld'
import { boardOf, detailOf, field, onScreen, readOnly, serve, taskApi, taskOf } from './tasksWorld'
import { openPage } from './tasksHarness'

vi.mock('../api/tasks', async () => (await import('./tasksWorld')).taskClient)
vi.mock('../api/client', async () => {
  const { world, calls } = await import('./homeWorld')
  const { taskClient } = await import('./tasksWorld')
  return {
    ...taskClient,
    getAgents: () => Promise.resolve(world.agents),
    getAgentConfig: () => Promise.resolve(world.agentConfig),
    getAgentModels: (agent: string) => world.modelsOf(agent),
    launchSession: (request: unknown) => calls.launch(request),
  }
})
vi.mock('../routes/shellContext', async () => {
  const { world } = await import('./homeWorld')
  return { useShell: () => ({ snapshot: world.snapshot, healthz: world.healthz, toast: world.toast }) }
})

const plain = boardOf()
const board = boardOf({
  can: { ...plain.can, merge: true, split: true, order: true, bulk: 'together' },
  fields: [...plain.fields, field('type', 'choice', { values: ['Task', 'Epic'], new: true }), field('effort', 'choice', { values: ['S'], bulk: true }), field('size', 'choice', { values: ['S'], bulk: true }), field('area', 'choice', { values: ['web'], bulk: true })],
})
const one = taskOf('A-1', { title: 'First', parent: 'A-9' })
const two = taskOf('A-2', { title: 'Second', parent: 'A-9' })
const three = taskOf('A-3', { title: 'Third' })
const epic = taskOf('A-9', { title: 'Big', is_epic: true })
const ref = ({ key, title, status, state }: typeof one) => ({ key, title, status, state })

const look = (more: Partial<TaskLook> = {}): TaskLook => ({ code: 'c1', done: false, created: [], closed: [], changed: [], holders: [], active: [], notes: [], problems: [], ...more })

beforeEach(() => {
  resetWorld()
  Object.values(taskApi).forEach((call) => call.mockReset())
  onScreen(true)
  vi.stubGlobal('ResizeObserver', class { observe() {} unobserve() {} disconnect() {} })
  serve([one, two, three, epic], board)
  taskApi.look.mockResolvedValue(look())
  taskApi.apply.mockResolvedValue(look({ done: true }))
})
afterEach(() => vi.unstubAllGlobals())

const dialog = () => screen.findByRole('dialog')
/** Radix opens a menu for a key. */
const openMenu = (button: HTMLElement) => fireEvent.keyDown(button, { key: 'Enter' })
const choose = async (name: string) => fireEvent.click(await screen.findByRole('menuitem', { name }))

async function select(...keys: string[]) {
  openPage()
  for (const key of keys) fireEvent.click(await screen.findByRole('checkbox', { name: `Select ${key}` }))
  return screen.getByRole('toolbar', { name: 'Selected tickets' })
}

async function fromPanel(key: string, what: string) {
  openPage(`?ticket=${key}`)
  openMenu(await screen.findByRole('button', { name: `More for ${key}` }))
  await choose(what)
  return dialog()
}

const press = async (where: HTMLElement, name: string) => {
  const button = within(where).getByRole('button', { name })
  await waitFor(() => expect(button).toBeEnabled())
  fireEvent.click(button)
}

describe('merging', () => {
  it('shows what happens before it does, and then does just that', async () => {
    taskApi.look.mockResolvedValue(look({ closed: [{ ...ref(one), by: ['A-3'] }], changed: [{ ...ref(three), fields: ['Description'] }], notes: ['A-5 waits for A-3 now'], copy: true }))
    const bar = await select('A-1', 'A-3')
    fireEvent.click(within(bar).getByRole('button', { name: 'Merge' }))
    const box = await dialog()
    fireEvent.click(within(box).getByRole('radio', { name: /A-3/ }))
    await waitFor(() => expect(taskApi.look).toHaveBeenLastCalledWith('b', { merge: { keys: ['A-1'], into: 'A-3' } }))
    await within(box).findByText('A-5 waits for A-3 now')
    const steps = within(box).getByRole('region', { name: 'What will happen' })
    expect(steps).toHaveTextContent('A-1 closes and leads to A-3')
    expect(steps).toHaveTextContent('A-3 changes: Description')
    expect(steps).toHaveTextContent('A backup is made before.')
    expect(taskApi.apply).not.toHaveBeenCalled()
    await press(box, 'Merge 2')
    await waitFor(() => expect(taskApi.apply).toHaveBeenCalledWith('b', { merge: { keys: ['A-1'], into: 'A-3' } }, 'c1', []))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(world.toast).toHaveBeenCalledWith({ title: 'A-1 merged into A-3' })
    expect(screen.queryByRole('toolbar')).toBeNull()
  })

  it('asks before it touches what somebody works on', async () => {
    taskApi.look.mockResolvedValue(look({ active: [ref(one)] }))
    const bar = await select('A-1', 'A-3')
    fireEvent.click(within(bar).getByRole('button', { name: 'Merge' }))
    const box = await dialog()
    const sure = await within(box).findByRole('checkbox', { name: /A-1 is being worked on/ })
    expect(within(box).getByRole('button', { name: 'Merge 2' })).toBeDisabled()
    fireEvent.click(sure)
    await press(box, 'Merge 2')
    await waitFor(() => expect(taskApi.apply).toHaveBeenCalledWith('b', expect.anything(), 'c1', ['A-1']))
  })

  it('does nothing where the board has changed, and shows what would happen now', async () => {
    taskApi.apply.mockResolvedValueOnce(look({ code: 'c2', notes: ['Something else'] }))
    const bar = await select('A-1', 'A-3')
    fireEvent.click(within(bar).getByRole('button', { name: 'Merge' }))
    const box = await dialog()
    await press(box, 'Merge 2')
    await within(box).findByText(/has changed meanwhile/)
    expect(box).toHaveTextContent('Something else')
    await press(box, 'Merge 2')
    await waitFor(() => expect(taskApi.apply).toHaveBeenLastCalledWith('b', expect.anything(), 'c2', []))
  })

  it('tells what is in the way, and what nobody knows', async () => {
    taskApi.look.mockResolvedValueOnce(look({ code: undefined, problems: ['A-1 is closed'] }))
    const bar = await select('A-1', 'A-3')
    fireEvent.click(within(bar).getByRole('button', { name: 'Merge' }))
    const box = await dialog()
    expect(await within(box).findByRole('alert')).toHaveTextContent('A-1 is closed')
    expect(within(box).getByRole('button', { name: 'Merge 2' })).toBeDisabled()
    taskApi.apply.mockRejectedValue(new APIError('No answer in time.', 504, { error: 'No answer in time.', unsure: true }))
    fireEvent.click(within(box).getByRole('radio', { name: /A-3/ }))
    await press(box, 'Merge 2')
    expect(await within(box).findByText(/may have happened or not/)).toBeInTheDocument()
    expect(within(box).getByRole('button', { name: 'Merge 2' })).toBeDisabled()
    await press(box, 'Look again')
    await waitFor(() => expect(within(box).getByRole('button', { name: 'Merge 2' })).toBeEnabled())
  })

  it('begins with the open ticket, and finds the others', async () => {
    const box = await fromPanel('A-1', 'Merge with…')
    expect(box).toHaveTextContent('Choose the other tickets.')
    fireEvent.change(within(box).getByRole('searchbox'), { target: { value: 'third' } })
    expect(within(box).queryByRole('checkbox', { name: /A-2/ })).toBeNull()
    fireEvent.click(within(box).getByRole('checkbox', { name: /A-3/ }))
    await press(box, 'Merge 2')
    await waitFor(() => expect(taskApi.apply).toHaveBeenCalledWith('b', { merge: { keys: ['A-3'], into: 'A-1' } }, 'c1', []))
  })
})

describe('splitting', () => {
  it('offers the list of the text, and needs two where the ticket closes', async () => {
    taskApi.ticket.mockResolvedValue(detailOf(one, { text: 'Do:\n\n- **Read** it\n- [ ] Write it\n' }))
    taskApi.apply.mockResolvedValue(look({ done: true, created: [{ key: 'A-10' }, { key: 'A-11' }] }))
    const box = await fromPanel('A-1', 'Split…')
    fireEvent.change(within(box).getByRole('textbox', { name: 'Title of new ticket 1' }), { target: { value: 'Mine' } })
    fireEvent.keyDown(box, { key: 'Escape' })
    fireEvent.click(await screen.findByRole('button', { name: 'Stay' }))
    expect(within(box).getByRole('textbox', { name: 'Title of new ticket 1' })).toHaveValue('Mine')
    fireEvent.change(within(box).getByRole('textbox', { name: 'Title of new ticket 1' }), { target: { value: 'Read it' } })
    const title = (n: number) => within(box).getByRole('textbox', { name: `Title of new ticket ${n}` })
    expect(title(1)).toHaveValue('Read it')
    fireEvent.change(title(2), { target: { value: ' ' } })
    expect(box).toHaveTextContent('Name at least 2 new tickets.')
    fireEvent.click(within(box).getByRole('radio', { name: /Keep it/ }))
    await waitFor(() => expect(taskApi.look).toHaveBeenLastCalledWith('b', { split: { key: 'A-1', original: 'keep', parts: [{ title: 'Read it' }] } }))
    fireEvent.click(within(box).getByRole('button', { name: 'Leave out new ticket 2' }))
    fireEvent.click(within(box).getByRole('button', { name: 'One more' }))
    fireEvent.change(title(2), { target: { value: 'Test it' } })
    fireEvent.click(within(box).getByRole('radio', { name: 'Make it the epic of the new ones' }))
    await press(box, 'Split into 2')
    await waitFor(() => expect(taskApi.apply).toHaveBeenCalledWith('b', { split: { key: 'A-1', original: 'hold', parts: [{ title: 'Read it' }, { title: 'Test it' }] } }, 'c1', []))
    await waitFor(() => expect(world.toast).toHaveBeenCalledWith({ title: 'A-1 split into A-10, A-11' }))
  })
})

describe('epics', () => {
  it('takes tickets in and out', async () => {
    const bar = await select('A-1', 'A-3')
    openMenu(within(bar).getByRole('button', { name: 'More…' }))
    expect(await screen.findByRole('menuitem', { name: 'Area…' })).toBeInTheDocument()
    await choose('Move to epic…')
    const box = await dialog()
    fireEvent.click(within(box).getByRole('radio', { name: 'Out of its epic' }))
    await waitFor(() => expect(taskApi.look).toHaveBeenLastCalledWith('b', { move: { keys: ['A-1', 'A-3'], to: '' } }))
    fireEvent.click(within(box).getByRole('radio', { name: /A-9/ }))
    await press(box, 'Move')
    await waitFor(() => expect(taskApi.apply).toHaveBeenCalledWith('b', { move: { keys: ['A-1', 'A-3'], to: 'A-9' } }, 'c1', []))
  })

  it('makes a new one for the selected tickets', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf('A-20', { title: 'New', is_epic: true }), lost: [] })
    const bar = await select('A-1', 'A-3')
    openMenu(within(bar).getByRole('button', { name: 'More…' }))
    await choose('New epic of these…')
    const form = await dialog()
    fireEvent.change(within(form).getByLabelText('Title'), { target: { value: 'New' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(taskApi.create).toHaveBeenCalledWith('b', { title: ['New'], type: ['Epic'] }))
    await waitFor(() => expect(taskApi.look).toHaveBeenCalledWith('b', { move: { keys: ['A-1', 'A-3'], to: 'A-20' } }))
  })

  it('moves nothing into a new one that is not on the board, and keeps what was typed', async () => {
    taskApi.create.mockResolvedValue({ ticket: taskOf('', { title: 'New' }), lost: [], unread: true })
    const bar = await select('A-1', 'A-3')
    openMenu(within(bar).getByRole('button', { name: 'More…' }))
    await choose('New epic of these…')
    const form = await dialog()
    fireEvent.change(within(form).getByLabelText('Title'), { target: { value: 'New' } })
    fireEvent.click(within(form).getByRole('button', { name: 'Create' }))
    await waitFor(() => expect(world.toast).toHaveBeenCalledWith(expect.objectContaining({ title: 'The ticket is created, but it is not on this board.', description: 'What you wrote is still in the form for a new ticket.' })))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(taskApi.look).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'New ticket' }))
    expect(within(await dialog()).getByLabelText('Title')).toHaveValue('New')
  })

  const holding = (...holds: string[]) => look({ holders: [{ ...ref(epic), holds }] })
  const openEpic = async () => {
    taskApi.ticket.mockResolvedValue(detailOf(epic, { members: [ref(one), ref(two), ref(three)] }))
    openPage('?ticket=A-9')
    return screen.findByRole('region', { name: 'Tickets in it' })
  }
  const order = (box: HTMLElement) => within(box).getAllByRole('link').map((link) => link.textContent)

  it('orders what one holds, and saves it once', async () => {
    taskApi.look.mockResolvedValue(holding('A-2', 'A-1', 'A-3'))
    const box = await openEpic()
    fireEvent.click(within(box).getByRole('button', { name: 'A-1 earlier' }))
    expect(within(box).queryByRole('button', { name: 'Save the order' })).toBeNull()
    fireEvent.click(within(box).getByRole('button', { name: 'A-2 earlier' }))
    expect(order(box).map((text) => text?.includes('A-2'))).toEqual([true, false, false])
    expect(taskApi.look).not.toHaveBeenCalled()
    fireEvent.click(within(box).getByRole('button', { name: 'Save the order' }))
    await waitFor(() => expect(taskApi.apply).toHaveBeenCalledWith('b', { move: { keys: ['A-2', 'A-1'], from: 'A-9', to: 'A-9', before: 'A-3' } }, 'c1'))
  })

  it('asks before an order that is not saved is left for another ticket', async () => {
    const box = await openEpic()
    fireEvent.click(within(box).getByRole('button', { name: 'A-1 later' }))
    fireEvent.click(within(box).getByRole('link', { name: /Third/ }))
    const asked = await screen.findByRole('dialog', { name: 'Leave without saving?' })
    fireEvent.click(within(asked).getByRole('button', { name: 'Stay' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(within(box).getByRole('button', { name: 'Save the order' })).toBeInTheDocument()
  })

  it('has a search of tickets that a finger can hit', async () => {
    const box = await openEpic()
    fireEvent.click(within(box).getByRole('button', { name: 'Add a ticket…' }))
    expect(within(await dialog()).getByRole('searchbox', { name: 'Find a ticket' })).toHaveClass('min-tap-44', 'text-base', 'md:text-sm')
  })

  it('says why an order was not saved, and takes it back', async () => {
    taskApi.look.mockResolvedValue(look({ code: undefined, problems: ['Not like this'] }))
    const box = await openEpic()
    fireEvent.click(within(box).getByRole('button', { name: 'A-1 later' }))
    fireEvent.click(within(box).getByRole('button', { name: 'Save the order' }))
    expect(await within(box).findByRole('alert')).toHaveTextContent('Not like this')
    taskApi.look.mockResolvedValue(holding('A-2', 'A-1', 'A-3'))
    taskApi.apply.mockRejectedValueOnce(new APIError('Too late.', 504, { error: 'Too late.', unsure: true })).mockResolvedValueOnce(look())
    fireEvent.click(within(box).getByRole('button', { name: 'Save the order' }))
    await waitFor(() => expect(within(box).getByRole('alert')).toHaveTextContent('may have happened or not'))
    fireEvent.click(within(box).getByRole('button', { name: 'Save the order' }))
    await waitFor(() => expect(within(box).getByRole('alert')).toHaveTextContent('has changed meanwhile'))
    fireEvent.click(within(box).getByRole('button', { name: 'Undo' }))
    expect(order(box)[0]).toContain('A-1')
  })

  it('saves no order that is not on the screen', async () => {
    taskApi.look.mockResolvedValue(holding('A-7', 'A-2', 'A-1', 'A-3'))
    const box = await openEpic()
    fireEvent.click(within(box).getByRole('button', { name: 'A-1 later' }))
    fireEvent.click(within(box).getByRole('button', { name: 'Save the order' }))
    expect(await within(box).findByRole('alert')).toHaveTextContent('has changed meanwhile')
    expect(taskApi.apply).not.toHaveBeenCalled()
  })

  it('asks before what was typed for a new one is lost', async () => {
    const bar = await select('A-1', 'A-3')
    openMenu(within(bar).getByRole('button', { name: 'More…' }))
    await choose('New epic of these…')
    const form = await dialog()
    expect(within(within(form).getByLabelText('Type')).getAllByRole('option').map((o) => o.textContent)).toEqual(['Epic'])
    fireEvent.change(within(form).getByLabelText('Title'), { target: { value: 'New' } })
    fireEvent.keyDown(form, { key: 'Escape' })
    fireEvent.click(await screen.findByRole('button', { name: 'Stay' }))
    expect(screen.getByLabelText('Title')).toHaveValue('New')
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('adds tickets that are in no other list of it', async () => {
    const box = await openEpic()
    fireEvent.click(within(box).getByRole('button', { name: 'Add a ticket…' }))
    const add = await dialog()
    expect(within(add).queryByRole('checkbox', { name: /A-1/ })).toBeNull()
    fireEvent.click(within(add).getByRole('checkbox', { name: /A-3/ }))
    await press(add, 'Add 1')
    await waitFor(() => expect(taskApi.apply).toHaveBeenCalledWith('b', { move: { keys: ['A-3'], to: 'A-9' } }, 'c1', []))
  })
})

describe('what a board cannot do', () => {
  it('is not offered', async () => {
    serve([one, epic], readOnly())
    openPage('?ticket=A-1')
    openMenu(await screen.findByRole('button', { name: 'More for A-1' }))
    expect((await screen.findAllByRole('menuitem')).map((item) => item.textContent)).toEqual(['Copy the link'])
  })

  it('copies the link, or says that it could not', async () => {
    const writeText = vi.fn().mockResolvedValueOnce(undefined).mockRejectedValueOnce(new Error('no'))
    vi.stubGlobal('navigator', Object.assign(Object.create(navigator), { clipboard: { writeText } }))
    openPage('?ticket=A-1')
    for (const title of ['The link is copied', 'The link could not be copied']) {
      openMenu(await screen.findByRole('button', { name: 'More for A-1' }))
      await choose('Copy the link')
      await waitFor(() => expect(world.toast).toHaveBeenLastCalledWith(expect.objectContaining({ title })))
    }
  })
})

describe('the plans', () => {
  it('moves no more than an order needs', () => {
    expect(orderPlan('E', ['a', 'b', 'c', 'd'], ['a', 'c', 'b', 'd'])).toEqual({ move: { keys: ['c', 'b'], from: 'E', to: 'E', before: 'd' } })
    expect(orderPlan('E', ['a', 'b'], ['b', 'a'])).toEqual({ move: { keys: ['b', 'a'], from: 'E', to: 'E' } })
    expect(orderPlan('E', ['a', 'b'], ['a', 'b'])).toBeNull()
    expect(shifted(['a', 'b'], 1, 1)).toEqual(['a', 'b'])
  })

  it('finds the items of a text', () => {
    expect(partsIn('1. One\n2) `Two`\n  * [x] Three\n- Four\n- Five')).toEqual(['One', 'Two', 'Three', 'Four'])
    expect(partsIn('- only one')).toEqual([])
  })
})
