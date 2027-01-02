import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { FolderList } from '../components/FolderList'

const screenOf = vi.hoisted(() => ({ phone: false }))
vi.mock('@/lib/useCoarsePointer', () => ({ useCoarsePointer: () => screenOf.phone }))
vi.mock('@/api/client', () => ({ getFolders: () => Promise.resolve({ path: '/', folders: [], truncated: false }), getPlaces: () => Promise.resolve([]) }))

const written = vi.fn()
function Harness({ first = [] as string[] }) {
  const [folders, setFolders] = useState(first)
  return (
    <>
      <FolderList
        folders={folders}
        besides={['~/work/shop']}
        choices={[{ path: '/home/u', home: true }, { path: '/home/u/code/api', last_used: '2027-01-01T00:00:00Z' }]}
        rowLabel={(at) => `Folder ${at + 2} of shop`}
        onChange={(next) => {
          written(next)
          setFolders(next)
        }}
      />
      <button type="button" onClick={() => setFolders(['/other'])}>Outside</button>
    </>
  )
}
const row = (n: number) => screen.getByLabelText(`Folder ${n} of shop`)
const type = (input: HTMLElement, value: string) => fireEvent.change(input, { target: { value } })
const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))

describe('FolderList', () => {
  it('leaves a path as it is typed, and writes no slash at its end', () => {
    written.mockReset()
    render(<Harness />)
    press('Add a folder')
    const input = row(2)
    for (const path of ['/', '/home', '/home/u', '/home/u/']) {
      type(input, path)
      expect(input).toHaveValue(path)
    }
    expect(written).toHaveBeenLastCalledWith(['/home/u'])
    type(input, '/home/u/c')
    expect(input).toHaveValue('/home/u/c')
    expect(input).toHaveAttribute('aria-expanded', 'true')
    type(input, '~/code/')
    expect(input).toHaveValue('~/code/')
    expect(written).toHaveBeenLastCalledWith(['~/code'])
    expect(screen.getByRole('button', { name: 'Remove ~/code' })).toBeInTheDocument()
    // The daemon takes no ~ alone.
    type(input, '~/')
    expect(written).toHaveBeenLastCalledWith(['~/'])
  })

  it('leaves ~/ as it is when another row goes', () => {
    written.mockReset()
    render(<Harness first={['~/', '/x']} />)
    press('Remove /x')
    expect(written).toHaveBeenLastCalledWith(['~/'])
  })

  it('writes a picked folder below home with ~', () => {
    written.mockReset()
    render(<Harness />)
    press('Add a folder')
    fireEvent.click(row(2))
    fireEvent.click(screen.getAllByRole('option').find((one) => one.title.startsWith('/home/u/'))!)
    expect(written.mock.lastCall![0][0]).toMatch(/^~\/./)
    expect(row(2)).toHaveValue(written.mock.lastCall![0][0])
  })

  it('leaves a folder of the file as it is until it is changed', () => {
    written.mockReset()
    render(<Harness first={['/a/']} />)
    press('Add a folder')
    expect(written).not.toHaveBeenCalled()
    expect(row(2)).toHaveValue('/a/')
    expect(row(3)).toHaveValue('')
  })

  it('has the browsing only in the list on a phone', async () => {
    screenOf.phone = true
    render(<Harness first={['/a']} />)
    expect(screen.queryByRole('button', { name: 'Browse' })).toBeNull()
    fireEvent.click(row(2))
    fireEvent.click(screen.getByRole('option', { name: 'Browse folders…' }))
    expect(await screen.findByRole('dialog', { name: /folder/i })).toBeInTheDocument()
    screenOf.phone = false
  })

  it('has a name as a whole', () => {
    render(<FolderList label="More folders of shop" folders={[]} choices={[]} rowLabel={() => 'row'} onChange={() => {}} />)
    expect(screen.getByRole('group', { name: 'More folders of shop' })).toBeInTheDocument()
  })

  it('adds an empty row with the focus, which is not written, and keeps the row while it is typed and emptied', () => {
    written.mockReset()
    render(<Harness />)
    press('Add a folder')
    const input = row(2)
    expect(input).toHaveFocus()
    expect(written).not.toHaveBeenCalled()
    type(input, '~/a')
    expect(written).toHaveBeenLastCalledWith(['~/a'])
    type(input, '~/My ')
    expect(written).toHaveBeenLastCalledWith(['~/My'])
    expect(input).toHaveValue('~/My ')
    type(input, '')
    expect(written).toHaveBeenLastCalledWith([])
    expect(row(2)).toBe(input)
    expect(input).toHaveFocus()
    expect(input).toHaveAttribute('aria-expanded', 'true')
  })

  it('removes a row by its folder, and keeps the other fields', () => {
    written.mockReset()
    render(<Harness first={['/a', '/b', '/c']} />)
    const last = row(4)
    press('Remove /b')
    expect(written).toHaveBeenLastCalledWith(['/a', '/c'])
    expect(row(3)).toBe(last)
    press('Add a folder')
    press('Remove Folder 4 of shop')
    expect(screen.queryByLabelText('Folder 4 of shop')).toBeNull()
    expect(written).toHaveBeenCalledTimes(1)
  })

  it('says of a folder that is in the list already, written in another way too', () => {
    render(<Harness first={['/home/u/work/shop/', '/x', '/x']} />)
    expect(screen.getAllByText('This is in the list already.')).toHaveLength(2)
  })

  it('follows folders that change from outside', () => {
    render(<Harness first={['/a', '/b']} />)
    press('Outside')
    expect(row(2)).toHaveValue('/other')
    expect(screen.queryByLabelText('Folder 3 of shop')).toBeNull()
  })
})
