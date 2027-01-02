import { useState } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { FolderList } from '../components/FolderList'

vi.mock('@/api/client', () => ({ getFolders: () => Promise.resolve({ path: '/', folders: [], truncated: false }), getPlaces: () => Promise.resolve([]) }))

const written = vi.fn()
function Harness({ first = [] as string[] }) {
  const [folders, setFolders] = useState(first)
  return (
    <>
      <FolderList
        folders={folders}
        besides={['~/work/shop']}
        choices={[{ path: '/home/u', home: true }]}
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
