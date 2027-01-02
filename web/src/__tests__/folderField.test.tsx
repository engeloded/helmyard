import { fireEvent, render, screen, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { FolderChoice } from '@/api/folderChoice'
import { FolderField } from '@/components/FolderField'
import { folderSections } from '@/lib/folderRows'

const screenOf = vi.hoisted(() => ({ phone: false }))
vi.mock('@/lib/useCoarsePointer', () => ({ useCoarsePointer: () => screenOf.phone }))
vi.mock('@/api/client', () => ({ getFolders: () => new Promise(() => {}), getPlaces: () => Promise.resolve([]) }))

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
    screenOf.phone = false
  })
})
