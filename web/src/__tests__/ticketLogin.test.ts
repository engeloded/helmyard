import { expect, it } from 'vitest'
import { readConfig, valueAt } from '../lib/config/configText'
import { bindLogin, changeLogin, type Logins } from '../lib/config/ticketLogin'
import type { Value } from '../lib/config/configText'

const SAVED = 'projects:\n  shop:\n    folder: /w\n    tasks:\n      mode: jira\n      site: https://one.example\n      cloud_id: c1\n      token: { env: ONE }\n'
const NEW = 'projects:\n  shop:\n    folder: /w\n    tasks:\n      mode: jira\n'

function page(from: string) {
  const saved = readConfig(from)
  const logins: Logins = new Map()
  let text = from
  return {
    set: (key: string, next: Value | undefined) => (text = changeLogin(text, readConfig(text)!, saved, logins, ['projects', 'shop', 'tasks', key], next)),
    leave: () => bindLogin(readConfig(text)!, 'shop', logins),
    has: (key: string) => valueAt(readConfig(text), ['projects', 'shop', 'tasks', key]),
  }
}

it('keeps a saved login from another site, and gives it back to its own', () => {
  const at = page(SAVED)
  for (const site of ['https://one.exampl', 'https://two.example']) at.set('site', site)
  expect([at.has('token'), at.has('cloud_id')]).toEqual([undefined, undefined])
  at.set('site', 'https://one.example')
  expect([at.has('token'), at.has('cloud_id')]).toEqual([new Map([['env', 'ONE']]), 'c1'])
})

it('does the same for a login that is in no file yet', () => {
  const at = page(NEW)
  at.set('token', new Map([['env', 'NEW']]))
  for (const site of ['https://o', 'https://one.example']) at.set('site', site)
  expect(at.has('token')).toEqual(new Map([['env', 'NEW']]))
  at.leave()
  at.set('site', 'https://two.example')
  expect(at.has('token')).toBeUndefined()
  at.set('token', new Map([['env', 'TWO']]))
  at.set('site', 'https://two.example/')
  expect(at.has('token')).toEqual(new Map([['env', 'TWO']]))
})
