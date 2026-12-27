import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { BrowseFolder } from '@/components/FolderPicker'

const calls = vi.hoisted(() => ({ getFolders: vi.fn(), getHome: vi.fn() }))
vi.mock('@/api/client', () => calls)

const folders: Record<string, { name: string; git?: boolean }[]> = { '/w': [{ name: 'app', git: true }, { name: 'docs' }], '/w/docs': [], '/': [{ name: 'w' }] }

beforeEach(() => {
  calls.getHome.mockResolvedValue({ projects: [{ folder: '/w/app' }] })
  calls.getFolders.mockImplementation(async (path: string) => {
    if (!folders[path]) throw new Error('there is no such folder')
    return { path, folders: folders[path], truncated: false }
  })
})

const open = (value: string) => {
  const onPick = vi.fn()
  const onSubmit = vi.fn((e) => e.preventDefault())
  render(
    <form onSubmit={onSubmit}>
      <BrowseFolder value={value} onPick={onPick} />
    </form>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Browse' }))
  return { onPick, onSubmit, dialog: screen.getByRole('dialog') }
}

describe('the folder picker', () => {
  it('walks into a filtered folder by keyboard and takes it', async () => {
    const { onPick, onSubmit, dialog } = open('/w')
    const filter = within(dialog).getByLabelText('Filter folders')
    await within(dialog).findByRole('button', { name: /^app ?git$/ })
    fireEvent.change(filter, { target: { value: 'DOC' } })
    expect(within(dialog).queryByRole('button', { name: /^app ?git$/ })).toBeNull()
    fireEvent.keyDown(filter, { key: 'Enter' })
    await within(dialog).findByText('No folders in here.')
    fireEvent.click(within(dialog).getByRole('button', { name: 'Use this folder' }))
    expect(onPick).toHaveBeenCalledWith('/w/docs')
    expect(onSubmit).not.toHaveBeenCalled()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('says why a folder cannot be read, and goes up from it', async () => {
    const { onPick, dialog } = open('/w/gone')
    expect(await within(dialog).findByRole('alert')).toHaveTextContent('there is no such folder')
    expect(within(dialog).getByRole('button', { name: 'Use this folder' })).toBeDisabled()
    fireEvent.click(within(dialog).getByRole('button', { name: 'Up' }))
    await within(dialog).findByRole('button', { name: /^app ?git$/ })
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }))
    expect(onPick).not.toHaveBeenCalled()
  })

  it('asks for the hidden ones when told to', async () => {
    const { dialog } = open('not a path')
    fireEvent.click(within(dialog).getByLabelText('Show hidden folders'))
    await waitFor(() => expect(calls.getFolders).toHaveBeenLastCalledWith('', true))
  })
})
