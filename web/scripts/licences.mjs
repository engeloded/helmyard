// Writes dist/licences/npm-packages.txt: the licence of every npm package whose code can be in the
// built pages. The terms ask that it goes along, and packaging/release.sh puts it into the archives.
// It takes what the lock file says the pages depend on, and what the build itself adds to them.

import { mkdirSync, readFileSync, readdirSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'

const WEB = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..')
/** Development packages that leave code in the pages: the style sheet's base, the service worker's
 *  code, and the loaders of vite and its plugin. */
const LEAVES_CODE = ['tailwindcss', 'workbox-core', 'workbox-precaching', 'vite', 'rolldown', 'vite-plugin-pwa', 'workbox-window']
const IS_LICENCE = /^(licen[sc]e|copying|notice)/i

const { packages } = JSON.parse(readFileSync(path.join(WEB, 'package-lock.json'), 'utf8'))

/** Where node finds the package that one at `from` asks for. */
function placeOf(name, from) {
  for (let at = from; ; at = at.slice(0, Math.max(0, at.lastIndexOf('/node_modules/')))) {
    const place = `${at ? `${at}/` : ''}node_modules/${name}`
    if (packages[place]) return place
    if (!at) return undefined
  }
}

const found = new Set()
const add = (name, from, isDeep) => {
  const place = placeOf(name, from)
  if (!place || found.has(place)) return
  found.add(place)
  if (isDeep) for (const next of Object.keys(packages[place].dependencies ?? {})) add(next, place, true)
}
for (const name of Object.keys(packages[''].dependencies)) add(name, '', true)
for (const name of LEAVES_CODE) {
  if (!placeOf(name, '')) throw new Error(`licences: there is no package ${name}`)
  // Of the tools only their own code is in the pages.
  add(name, '', name.startsWith('workbox-'))
}

const parts = [...found].sort().map((place) => {
  const dir = path.join(WEB, place)
  const { name, version, license, author, repository } = JSON.parse(readFileSync(path.join(dir, 'package.json'), 'utf8'))
  if (!license) throw new Error(`licences: ${name} names no licence`)
  const texts = readdirSync(dir).filter((file) => IS_LICENCE.test(file)).sort().map((file) => readFileSync(path.join(dir, file), 'utf8').trim())
  // A few packages name their licence and leave its text out.
  if (texts.length === 0) {
    const by = typeof author === 'string' ? author : author?.name
    texts.push([`Licence: ${license}`, by && `Author: ${by}`, `Source: ${repository?.url ?? repository ?? `https://www.npmjs.com/package/${name}`}`].filter(Boolean).join('\n'))
  }
  return `${name} ${version} (${license})\n${'-'.repeat(60)}\n${texts.join('\n\n')}\n`
})
const out = path.join(WEB, 'dist', 'licences')
mkdirSync(out, { recursive: true })
writeFileSync(path.join(out, 'npm-packages.txt'), `The pages contain code of these npm packages.\n\n${parts.join('\n\n')}`)
