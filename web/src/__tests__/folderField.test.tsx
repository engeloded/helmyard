import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { FolderChoice } from '@/api/folderChoice'
import { FolderField } from '@/components/FolderField'
import { folderSections } from '@/lib/folderRows'

const screenOf = vi.hoisted(() => ({ phone: false }))
vi.mock('@/lib/useCoarsePointer', () => ({ useCoarsePointer: () => screenOf.phone }))
const getFolders = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({ getFolders, getPlaces: () => Promise.resolve([]) }))

const hang = () => new Promise(() => {})
getFolders.mockImplementation(hang)
afterEach(() => {
  screenOf.phone = false
  getFolders.mockReset().mockImplementation(hang)
})

const at = (day: number) => `2026-01-0${day}T00:00:00Z`
const choices: FolderChoice[] = [
  { path: '/h/code/shop', project: 'shop' },
  { path: '/h/code/shop/web', project: 'shop', last_used: at(1) },
  { path: '/h/code/shop/api', project: 'shop', last_used: at(2) },
  { path: '/h/code/site', project: 'site' },
  { path: '/h/tmp/x', last_used: at(3) },
  { path: '/h', home: true },
]
const titles = (project: string | null, words = '') => folderSections(choices, project, words).map((s) => [s.title, ...s.rows.map((r) => r.path)])

describe('the list of folders', () => {
  it('has the chosen project by last use and then by name, other recent ones, then home', () => {
    expect(titles('shop')).toEqual([
      ['shop', '/h/code/shop/api', '/h/code/shop/web', '/h/code/shop'],
      ['Other recent folders', '/h/tmp/x'],
      ['', '/h'],
    ])
    expect(titles('shop', 'SITE')).toEqual([['Other projects', '/h/code/site']])
    expect(titles(null, 'shop web')).toEqual([['Recent folders', '/h/code/shop/web']])
  })

  it('shortens the parent with ~, and gives the whole path to rows that would look alike', () => {
    const rows = folderSections([{ path: '/h/a/x/y/app' }, { path: '/h/b/x/y/app' }, { path: '/h/code/one', last_used: at(1) }, { path: '/h', home: true }], null).flatMap((s) => s.rows)
    expect(rows.map((r) => r.where)).toContain('~/code')
    expect(folderSections([{ path: '/h/a/x/y/app', last_used: at(1) }, { path: '/h/b/x/y/app', last_used: at(2) }, { path: '/h', home: true }], null)[0].rows.map((r) => r.where)).toEqual(['~/b/x/y/app', '~/a/x/y/app'])
  })

  it('keeps the order of an older server and shows its paths', () => {
    const old = ['/b', '/a'].map((path) => ({ path, bare: true }))
    expect(folderSections(old, 'shop')[0].rows.map((r) => [r.name, r.where])).toEqual([
      ['/b', ''],
      ['/a', ''],
    ])
  })

  it('says that no folder was used yet', () => {
    render(<FolderField aria-label="Folder" value="/h" choices={[{ path: '/h', home: true }]} onPick={() => {}} />)
    fireEvent.click(screen.getByRole('combobox'))
    expect(screen.getByRole('listbox')).toHaveTextContent('No folders used yet. Type a path or browse.')
  })

  it('fills the screen of a phone, with no keyboard until the search is tapped', () => {
    screenOf.phone = true
    const onPick = vi.fn()
    render(<FolderField aria-label="Folder" value="/h" choices={choices} onPick={onPick} />)
    fireEvent.click(screen.getByRole('combobox', { name: 'Folder' }))
    const sheet = screen.getByRole('dialog', { name: 'Folders' })
    const search = within(sheet).getByLabelText('Search folders')
    expect(search).not.toHaveFocus()
    fireEvent.change(search, { target: { value: '/new/one' } })
    expect(onPick).not.toHaveBeenCalled()
    fireEvent.click(within(sheet).getByRole('option', { name: 'Use /new/one' }))
    expect(onPick).toHaveBeenCalledWith('/new/one')
    expect(screen.queryByRole('dialog')).toBeNull()
  })
})

/** The field with a parent that keeps its value. */
function setup(known: FolderChoice[] = choices) {
  const onPick = vi.fn()
  function Parent() {
    const [value, setValue] = useState('/h')
    return <FolderField aria-label="Folder" value={value} choices={known} onPick={(next) => (onPick(next), setValue(next))} />
  }
  render(<Parent />)
  const field = screen.getByRole('combobox', { name: 'Folder' })
  const type = (value: string) => fireEvent.change(field, { target: { value } })
  return { onPick, field, type }
}
const has = (names: string[], truncated = false) => async (path: string) => ({ path: path.replace(/^~/, '/h').replace(/(.)\/$/, '$1'), folders: names.map((name) => ({ name })), truncated })
const option = (name: string | RegExp) => screen.findByRole('option', { name })

describe('typing a folder', () => {
  const sheet = () => {
    screenOf.phone = true
    const all = setup()
    fireEvent.click(all.field)
    return { ...all, search: screen.getByLabelText('Search folders') }
  }

  it('takes a path that ends in a slash with Enter on a phone', () => {
    const { onPick, search } = sheet()
    fireEvent.change(search, { target: { value: '/new/one/' } })
    fireEvent.keyDown(search, { key: 'Enter' })
    expect(onPick).toHaveBeenCalledWith('/new/one/')
  })

  it.each([
    ['/new/one', '/new/one'],
    ['/new/on', '/new/'],
  ])('browses from %s, typed on a phone, in %s', async (typed, start) => {
    getFolders.mockImplementation(has(['one']))
    const { search } = sheet()
    fireEvent.change(search, { target: { value: typed } })
    await option(/^one/)
    getFolders.mockClear()
    fireEvent.click(screen.getByRole('option', { name: 'Browse folders…' }))
    await act(async () => {})
    expect(getFolders.mock.calls[0][0]).toBe(start)
  })

  it('takes a pasted path without the space before it', () => {
    const { onPick, field, type } = setup()
    type('  /new/one')
    fireEvent.blur(field)
    expect(onPick).toHaveBeenCalledWith('/new/one')
    expect(field).toHaveValue('/new/one')
  })

  it('prefers the folder in the typed case', async () => {
    getFolders.mockImplementation(has(['Code', 'code']))
    const { field, type } = setup()
    type('/h/code')
    await option(/^code/)
    fireEvent.keyDown(field, { key: 'Enter' })
    expect(field).toHaveValue('/h/code')
  })

  it('keeps the folder when a search word is deleted, and clears it when its own text is', () => {
    const { onPick, field, type } = setup()
    type('s')
    type('')
    expect(onPick).not.toHaveBeenCalled()
    expect(field).toHaveValue('')
    fireEvent.blur(field)
    expect(field).toHaveValue('/h')
    type('')
    expect(onPick).toHaveBeenCalledWith('')
  })

  it('leaves the keys to an input method while it composes', () => {
    const { onPick, field, type } = setup()
    type('site')
    expect(fireEvent.keyDown(field, { key: 'Enter', isComposing: true })).toBe(true)
    fireEvent.keyDown(field, { key: 'Escape', isComposing: true })
    expect(onPick).not.toHaveBeenCalled()
    expect(field).toHaveAttribute('aria-expanded', 'true')
  })

  it('asks once for a pause in typing, and gives up what is no longer wanted', async () => {
    const { type } = setup()
    for (const text of ['/a/n', '/a/na', '/a/nam']) type(text)
    await waitFor(() => expect(getFolders).toHaveBeenCalled())
    expect(getFolders.mock.calls.map(([path, , , prefix]) => [path, prefix])).toEqual([['/a/', 'nam']])
    const signal = getFolders.mock.calls[0][4] as AbortSignal
    expect(signal.aborted).toBe(false)
    type('/b/')
    expect(signal.aborted).toBe(true)
  })

  it('asks again for more letters only when the list was cut, and says that it was', async () => {
    getFolders.mockImplementation(has(['one'], true))
    const { type } = setup()
    type('/a/')
    await option(/^one/)
    expect(screen.getByRole('listbox')).toHaveTextContent('Not all folders are listed.')
    getFolders.mockImplementation(has(['zoo', 'zulu']))
    type('/a/z')
    await option(/^zoo/)
    expect(screen.getByRole('listbox')).not.toHaveTextContent('Not all')
    type('/a/zu')
    expect(screen.getByRole('option', { name: /^zulu/ })).toBeInTheDocument()
    expect(getFolders).toHaveBeenCalledTimes(2)
  })

  it('reads the folders again once the list was closed', async () => {
    getFolders.mockImplementation(has(['old']))
    const { field, type } = setup()
    type('/a/')
    await option(/^old/)
    fireEvent.blur(field)
    getFolders.mockImplementation(has(['new']))
    type('/a/n')
    type('/a/')
    await option(/^new/)
    expect(screen.queryByRole('option', { name: /^old/ })).toBeNull()
  })

  it('completes ~ to the whole path for an older server, which would not know it', async () => {
    getFolders.mockImplementation(has(['code']))
    const { field, type } = setup([{ path: '/h', bare: true }])
    type('~/co')
    await option(/^code/)
    fireEvent.keyDown(field, { key: 'Tab' })
    expect(field).toHaveValue('/h/code/')
  })
})
