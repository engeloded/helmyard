import { render, screen } from '@testing-library/react'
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

  it('marks what was chosen and can leave it to Helmyard again', async () => {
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
})
