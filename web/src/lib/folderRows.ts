import type { FolderChoice } from '@/api/folderChoice'
import { folderName } from '@/lib/folderName'

export const isPath = (text: string) => text.startsWith('/') || text === '~' || text.startsWith('~/')

/** Two ways to write one folder give the same. `home` is '' where it is not known. */
export const placeOf = (folder: string, home: string) => folder.trim().replace(/^~(?=\/|$)/, home || '~').replace(/(.)\/+$/, '$1')

export interface FolderRow {
  path: string
  name: string
  /** Where it is, shortened. Empty where the name is the whole path. */
  where: string
  choice?: FolderChoice
  /** `where` is the whole path, since another row would look the same. */
  full?: boolean
}

export interface FolderSection {
  /** '' for the one without a heading. */
  title: string
  rows: FolderRow[]
}

export const withTilde = (path: string, home: string) => (home && (path === home || path.startsWith(`${home}/`)) ? `~${path.slice(home.length)}` : path)

function shortParent(path: string, home: string): string {
  const parts = withTilde(path, home).split('/').slice(0, -1)
  if (parts.length <= 3) return parts.join('/') || '/'
  return [parts[0], '…', ...parts.slice(-2)].join('/')
}

export function folderRow(path: string, home: string, choice?: FolderChoice): FolderRow {
  if (choice?.bare) return { path, name: path, where: '', choice }
  return { path, name: choice?.home ? 'Home' : folderName(path), where: choice?.home ? path : shortParent(path, home), choice }
}

/** Gives the rows that would look alike their whole path. */
export function tellApart(sections: FolderSection[], home: string): FolderSection[] {
  const seen = new Map<string, number>()
  const look = (row: FolderRow) => `${row.name}\n${row.where}`
  for (const { rows } of sections) for (const row of rows) seen.set(look(row), (seen.get(look(row)) ?? 0) + 1)
  return sections.map(({ title, rows }) => ({
    title,
    rows: rows.map((row) => (seen.get(look(row))! > 1 ? { ...row, where: withTilde(row.path, home), full: true } : row)),
  }))
}

const byUse = (a: FolderRow, b: FolderRow) => Date.parse(b.choice!.last_used!) - Date.parse(a.choice!.last_used!)
const byName = (a: FolderRow, b: FolderRow) => a.name.localeCompare(b.name) || a.path.localeCompare(b.path)
const used = (rows: FolderRow[]) => rows.filter((row) => row.choice!.last_used).sort(byUse)
const unused = (rows: FolderRow[]) => rows.filter((row) => !row.choice!.last_used).sort(byName)

/** The known folders in the order of the list: those of the chosen project, other recent ones, then home. With words only
 *  those that have all of them in their name, path or project, and then also the unused ones of other projects. With
 *  `only` just those of the project are listed, unless the server says of no folder which project it is of. */
export function folderSections(choices: FolderChoice[], project: string | null, words = '', only = false): FolderSection[] {
  const home = choices.find((one) => one.home)?.path ?? ''
  const wanted = words.toLowerCase().split(/\s+/).filter(Boolean)
  const narrowed = only && choices.some((one) => one.project)
  const fits = (row: FolderRow) => {
    if (narrowed && row.choice!.project !== project) return false
    const text = [row.name, row.path, withTilde(row.path, home), row.choice?.project ?? ''].join('\n').toLowerCase()
    return wanted.every((word) => text.includes(word))
  }
  const rows = choices.map((choice) => folderRow(choice.path, home, choice))
  const homes = rows.filter((row) => row.choice!.home)
  const rest = rows.filter((row) => !row.choice!.home)
  const own = rest.filter((row) => project && row.choice!.project === project)
  const others = rest.filter((row) => !own.includes(row))
  // An older server says nothing about its folders: its order stays.
  const sections = choices.some((one) => one.bare)
    ? [{ title: '', rows }]
    : [
        { title: project ?? '', rows: [...used(own), ...unused(own)] },
        { title: project ? 'Other recent folders' : 'Recent folders', rows: [...used(others), ...unused(others).filter((row) => !row.choice!.project)] },
        // Of other projects, those that were not used yet are found by typing, and listed when no project is chosen.
        { title: project ? 'Other projects' : 'Not used yet', rows: !project || wanted.length ? unused(others).filter((row) => row.choice!.project) : [] },
        { title: '', rows: homes },
      ]
  return tellApart(
    sections.map(({ title, rows }) => ({ title, rows: rows.filter(fits) })).filter(({ rows }) => rows.length > 0),
    home,
  )
}
