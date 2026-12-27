import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { ChatPhotos } from '@/components/chat/ChatPhotos'

vi.mock('@/api/client', () => ({ getChatPhoto: vi.fn(async () => new Blob(['x'], { type: 'image/png' })) }))

const link = () => screen.findByRole('link', { name: 'Open the photo' })
const dialog = () => screen.queryByRole('dialog', { name: 'Photo' })
const closed = () => waitFor(() => expect(dialog()).toBeNull())

async function open() {
  render(<ChatPhotos conversation="c" entry="e" count={1} />)
  const a = await link()
  // fireEvent returns false when the default (a new tab) was prevented.
  expect(fireEvent.click(a)).toBe(false)
  expect(dialog()).toBeInTheDocument()
  return a
}

beforeEach(() => {
  URL.createObjectURL = vi.fn(() => 'blob:photo')
  URL.revokeObjectURL = vi.fn()
})

describe('a photo of the chat', () => {
  it('opens in the app, and the × closes it', async () => {
    const a = await open()
    expect(dialog()!.querySelector('img')).toHaveAttribute('src', 'blob:photo')
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    await closed()
    await waitFor(() => expect(a).toHaveFocus())
  })

  it('closes with Escape', async () => {
    await open()
    fireEvent.keyDown(document.activeElement!, { key: 'Escape' })
    await closed()
  })

  it('closes with a press on the dimmed area', async () => {
    await open()
    // Radix listens for outside presses from the next tick.
    await new Promise((r) => setTimeout(r))
    const dim = document.body.querySelector('.fixed.inset-0[data-state="open"]')!
    fireEvent.pointerDown(dim)
    fireEvent.pointerUp(dim)
    fireEvent.click(dim)
    await closed()
  })

  it('closes with Back', async () => {
    await open()
    window.history.back()
    await closed()
  })

  it.each([{ metaKey: true }, { ctrlKey: true }, { shiftKey: true }, { button: 1 }])('leaves %o to the browser', async (how) => {
    render(<ChatPhotos conversation="c" entry="e" count={1} />)
    const a = await link()
    expect(a).toHaveAttribute('target', '_blank')
    expect(fireEvent.click(a, how)).toBe(true)
    expect(dialog()).toBeNull()
  })
})
