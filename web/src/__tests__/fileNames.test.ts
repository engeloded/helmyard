import { execFileSync } from 'node:child_process'
import { describe, expect, it } from 'vitest'

/** Paths that a file system which ignores case, as a Mac's does, takes for one another. */
function collisions(files: string[]): string[] {
  const seen = new Map<string, Set<string>>()
  const add = (path: string) => {
    const key = path.toLowerCase()
    seen.set(key, (seen.get(key) ?? new Set()).add(path))
  }
  for (const file of files) {
    const parts = file.split('/')
    // Folders too, and modules without their ending, since imports leave it out.
    parts.forEach((_, i) => add(parts.slice(0, i + 1).join('/')))
    if (/\.[cm]?[jt]sx?$/.test(file)) add(file.replace(/(\.d)?\.[cm]?[jt]sx?$/, ''))
  }
  return [...seen.values()].filter((paths) => paths.size > 1).map((paths) => [...paths].sort().join(' and '))
}

describe('file names', () => {
  it('finds files, folders and modules that differ only in case', () => {
    expect(collisions(['a/B.md', 'a/b.md'])).toEqual(['a/B.md and a/b.md'])
    expect(collisions(['Docs/x.md', 'docs/y.md'])).toEqual(['Docs and docs'])
    expect(collisions(['a/Plan.tsx', 'a/plan.ts'])).toEqual(['a/Plan and a/plan'])
    expect(collisions(['a/plan.ts', 'a/plan.css', 'b/Plan.tsx'])).toEqual([])
  })

  it('never differ only in case in this repository', () => {
    const git = (cwd: string, ...args: string[]) => execFileSync('git', args, { cwd, encoding: 'utf8' })
    const root = git('.', 'rev-parse', '--show-toplevel').trim()
    const files = git(root, 'ls-files', '-z').split('\0').filter(Boolean)
    expect(files.length).toBeGreaterThan(0)
    expect(collisions(files)).toEqual([])
  })
})
