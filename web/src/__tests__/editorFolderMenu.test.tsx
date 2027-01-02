import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { EditorFolderMenu } from '../components/session/EditorFolderMenu'

const worktrees = [
  { folder: '/w/app', branch: 'develop', main: true },
  { folder: '/w/app-x', branch: 'feat/x' },
]

async function open(folder: string, chosen: boolean) {
  const choose = vi.fn()
  render(<EditorFolderMenu editor={{ data: { folder, chosen, worktrees }, choose }} />)
  await userEvent.click(screen.getByRole('button', { name: 'Choose the folder of the editor' }))
  return choose
}

describe('EditorFolderMenu', () => {
  it('lists the worktrees with their branches and keeps the one that is picked', async () => {
    const choose = await open('/w/app-x', false)
    expect(screen.getByRole('menuitemradio', { name: /Automatic.*app-x/ })).toBeChecked()
    expect(screen.getByRole('menuitemradio', { name: /develop.*main checkout/ })).not.toBeChecked()
    await userEvent.click(screen.getByRole('menuitemradio', { name: /feat\/x/ }))
    expect(choose).toHaveBeenCalledExactlyOnceWith('/w/app-x')
  })

  it('marks what was chosen and can leave it to SessionBay again', async () => {
    const choose = await open('/w/app', true)
    expect(screen.getByRole('menuitemradio', { name: /develop/ })).toBeChecked()
    await userEvent.click(screen.getByRole('menuitemradio', { name: 'Automatic' }))
    expect(choose).toHaveBeenCalledExactlyOnceWith('')
  })

  it('is not there without a second worktree, or before they are known', () => {
    const { container, rerender } = render(<EditorFolderMenu editor={{ choose: vi.fn() }} />)
    expect(container).toBeEmptyDOMElement()
    rerender(<EditorFolderMenu editor={{ data: { folder: '/w/app', chosen: false, worktrees: worktrees.slice(0, 1) }, choose: vi.fn() }} />)
    expect(container).toBeEmptyDOMElement()
  })

  const many = [
    { folder: '/w/app', branch: 'develop', main: true },
    ...Array.from({ length: 12 }, (_, i) => ({ folder: `/w/app-${i}`, branch: `feat/n${i}` })),
  ]
  const names = () => screen.getAllByRole('menuitemradio').map((item) => item.textContent)

  it('keeps the current one and the main checkout on top', async () => {
    render(<EditorFolderMenu editor={{ data: { folder: '/w/app-7', chosen: true, worktrees: many }, choose: vi.fn() }} />)
    await userEvent.click(screen.getByRole('button', { name: 'Choose the folder of the editor' }))
    expect(names().slice(0, 4)).toEqual(['Automatic', 'feat/n7app-7', 'developapp · main checkout', 'feat/n0app-0'])
  })

  it('filters many by branch or folder, and has no filter for a few', async () => {
    const choose = vi.fn()
    render(<EditorFolderMenu editor={{ data: { folder: '/w/app', chosen: false, worktrees: many }, choose }} />)
    await userEvent.click(screen.getByRole('button', { name: 'Choose the folder of the editor' }))
    await userEvent.type(screen.getByRole('textbox', { name: 'Filter the worktrees' }), 'N11')
    expect(names()).toEqual(['AutomaticNow app', 'feat/n11app-11'])
    await userEvent.click(screen.getByRole('menuitemradio', { name: /n11/ }))
    expect(choose).toHaveBeenCalledExactlyOnceWith('/w/app-11')
  })

  it('has no filter for a few', async () => {
    await open('/w/app', false)
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('puts the keyboard in the filter, goes down into the list and back', async () => {
    const choose = vi.fn()
    render(<EditorFolderMenu editor={{ data: { folder: '/w/app', chosen: false, worktrees: many }, choose }} />)
    screen.getByRole('button', { name: 'Choose the folder of the editor' }).focus()
    await userEvent.keyboard('{Enter}')
    const filter = screen.getByRole('textbox', { name: 'Filter the worktrees' })
    await waitFor(() => expect(filter).toHaveFocus())
    await userEvent.keyboard('n3{ArrowDown}')
    expect(screen.getByRole('menuitemradio', { name: /Automatic/ })).toHaveFocus()
    await userEvent.keyboard('{ArrowUp}')
    expect(filter).toHaveFocus()
    fireEvent.keyDown(filter, { key: 'ArrowDown' })
    fireEvent.keyDown(screen.getByRole('menuitemradio', { name: /Automatic/ }), { key: 'ArrowDown' })
    const match = screen.getByRole('menuitemradio', { name: /n3/ })
    expect(match).toHaveFocus()
    fireEvent.keyDown(match, { key: 'Enter' })
    expect(choose).toHaveBeenCalledExactlyOnceWith('/w/app-3')
  })

  it('goes on taking what is typed while the mouse moves over the list', async () => {
    render(<EditorFolderMenu editor={{ data: { folder: '/w/app', chosen: false, worktrees: many }, choose: vi.fn() }} />)
    await userEvent.click(screen.getByRole('button', { name: 'Choose the folder of the editor' }))
    const filter = screen.getByRole('textbox', { name: 'Filter the worktrees' })
    await waitFor(() => expect(filter).toHaveFocus())
    const item = screen.getByRole('menuitemradio', { name: /n5/ })
    await userEvent.hover(item)
    await userEvent.hover(screen.getByRole('menuitemradio', { name: /n6/ }))
    expect(filter).toHaveFocus()
  })
})
