import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, screen, fireEvent, within, waitFor } from '@testing-library/react'
import { ElsewhereNotes, ReadAnew } from '../components/tasks/ElsewhereNotes'
import { keptTyped, tellOrigin } from '../lib/tasks/origins'
import { resetWorld, snapshotOf, world } from './homeWorld'
import { onScreen, serve, taskApi, taskOf } from './tasksWorld'
import { openPage } from './tasksHarness'

vi.mock('../api/tasks', async () => (await import('./tasksWorld')).taskClient)
vi.mock('../api/client', async () => (await import('./tasksWorld')).taskClient)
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

describe('tickets that come from somewhere else now', () => {
  it('are read anew at once, unless something typed is unsaved', async () => {
    tellOrigin('P', 'first')
    openPage('?ticket=A-1')
    await screen.findByRole('region', { name: 'Ticket A-1' })
    serve([taskOf('A-1', { title: 'Of the second source' })])
    await act(async () => tellOrigin('P', 'second'))
    expect(await screen.findByRole('heading', { name: 'Of the second source' })).toBeInTheDocument()

    const comment = await screen.findByRole('textbox', { name: 'New comment' })
    fireEvent.change(comment, { target: { value: 'Half a thought' } })
    serve([taskOf('A-1', { title: 'Of the third source' })])
    const asked = taskApi.ticket.mock.calls.length
    await act(async () => tellOrigin('P', 'third'))
    expect(screen.getByRole('textbox', { name: 'New comment' })).toHaveValue('Half a thought')
    expect(taskApi.ticket).toHaveBeenCalledTimes(asked)
    // Gone, the text holds nothing any more.
    fireEvent.change(screen.getByRole('textbox', { name: 'New comment' }), { target: { value: '' } })
    expect(await screen.findByRole('heading', { name: 'Of the third source' })).toBeInTheDocument()
  })

  it('shows what was typed after the page was loaded anew, until it is closed', async () => {
    sessionStorage.setItem('sessionbay.kept-typed', JSON.stringify([{ project: 'P', label: 'A-1, comment', text: 'Half a thought' }]))
    const { renderInRouter } = await import('./renderInRouter')
    renderInRouter(() => (
      <>
        <ElsewhereNotes />
        <ReadAnew />
      </>
    ))
    const dialog = await screen.findByRole('dialog', { name: 'What you had typed' })
    expect(dialog).toHaveTextContent('Half a thought')
    // Enter at once does not drop the only copy.
    expect(within(dialog).getByRole('button', { name: 'Copy all' })).toHaveFocus()
    // Nothing but its own button closes it.
    expect(within(dialog).queryByRole('button', { name: 'Close' })).toBeNull()
    fireEvent.keyDown(dialog, { key: 'Escape' })
    expect(keptTyped()).toHaveLength(1)
    fireEvent.click(within(dialog).getByRole('button', { name: 'Close and drop it' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(keptTyped()).toHaveLength(0)
  })
})
