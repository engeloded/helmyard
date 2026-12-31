import type { ConfigField } from '@/api/types'
import { NAMED, same, type Group } from './configText'
import { sectionOfKey, type SectionId } from './sections'

// Which section of the Settings a part of the configuration file is in.

const isDescribed = (key: string, fields: ConfigField[]) => fields.some(({ path }) => path.split('.')[0] === key)

/** The section whose form shows the path, or the file for what no form shows. */
export function placeOf(path: string | undefined, fields: ConfigField[]): SectionId {
  if (!path) return 'file'
  const words = path.split('.')
  const isNamed = (NAMED as readonly string[]).includes(words[0])
  const isShown =
    (isNamed && words.length <= 2) ||
    fields.some((field) => {
      const pattern = field.path.split('.')
      return field.type !== 'group' && pattern.length <= words.length && pattern.every((word, i) => word === '*' || word === words[i])
    })
  return isShown ? sectionOfKey(path) : 'file'
}

/** The sections with changes. What no form shows, such as a comment, is a change of the file. */
export function changedSections(before: Group | null, after: Group | null, fields: ConfigField[]): Set<SectionId> {
  if (!before || !after) return new Set(['file'])
  const keys = [...new Set([...before.keys(), ...after.keys()])].filter((key) => !same(before.get(key), after.get(key)))
  if (keys.length === 0) return new Set(['file'])
  const changedPaths = keys.flatMap((key) => {
    if (key !== 'updates') return [key]
    const old = before.get(key)
    const next = after.get(key)
    if ((old !== undefined && !(old instanceof Map)) || (next !== undefined && !(next instanceof Map))) return [key]
    const paths = [...new Set([...old?.keys() ?? [], ...next?.keys() ?? []])]
    const changed = paths.filter((name) => !same(old?.get(name), next?.get(name)))
    return changed.length ? changed.map((name) => `updates.${name}`) : [key]
  })
  return new Set(changedPaths.map((path) => isDescribed(path.split('.')[0], fields) ? sectionOfKey(path) : 'file'))
}
