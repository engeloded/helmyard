import { APIError, type Snapshot } from '@/api/types'
import { serverOf, splitRef } from './serverRef'

/** The choice that asks for the name of a new group. */
export const NEW_GROUP = 'new'

/** What the user chose for a session: '' leaves it to the server, 'none' is no group, else the key of a group. */
export interface GroupChoice {
  key: string
  name: string
}

export const AUTOMATIC: GroupChoice = { key: '', name: '' }

/** The groups of that server, each by the key that the server itself knows. */
export const groupChoices = (snapshot: Snapshot | null | undefined, server: string) =>
  (snapshot?.groups ?? []).filter((group) => serverOf(group.key) === server).map(({ key, title }) => ({ key: splitRef(key).id, title }))

/** What to send as `join`, null while a new group has no name. */
export const joinOf = ({ key, name }: GroupChoice): string | null => {
  if (key !== NEW_GROUP) return key
  return name.trim() ? `name:${name.trim()}` : null
}

/** An older SessionBay refuses the field that it does not know, which says nothing to the user. */
export const groupError = (error: unknown, machine: string): unknown =>
  error instanceof APIError && error.status === 400 && error.message.includes('unknown field "join"')
    ? new Error(`The SessionBay on ${machine} is older and cannot choose groups. Update it first.`)
    : error
