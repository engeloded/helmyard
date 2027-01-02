import { boundToSite, NO_TASKS, withSite, type TasksChoice } from '@/lib/setupText'
import { setValue, valueAt, type Group, type Path, type Value } from './configText'

/** The logins that were entered on the page, by project. */
export type Logins = Map<string, TasksChoice['login']>

const words = (value: Value | undefined) => (typeof value === 'string' ? value : '')

/** What the text says of a project's Jira, with the login that was entered for it. */
export function ticketsOf(root: Group | null, name: string, logins?: Logins): TasksChoice {
  const at = (key: string) => valueAt(root, ['projects', name, 'tasks', key])
  return { ...NO_TASKS, site: words(at('site')), cloudId: words(at('cloud_id')), token: at('token'), login: logins?.get(name) }
}

const namesOf = (root: Group | null) => {
  const projects = valueAt(root, ['projects'])
  return projects instanceof Map ? [...projects.keys()].map(String) : []
}

/** The key of a Jira login that the path is, "" for any other. */
export function loginKey(path: Path): '' | 'site' | 'token' | 'cloud_id' {
  const key = path[0] === 'projects' && path.length === 4 && path[2] === 'tasks' ? path[3] : ''
  return key === 'site' || key === 'token' || key === 'cloud_id' ? key : ''
}

/** From then on the login of the project is for the site that is there. */
export const bindLogin = (root: Group, name: string, logins: Logins) => void logins.set(name, boundToSite(ticketsOf(root, name, logins)).login)

/** Changes one key of a login in the text. A token and a cloud ID do not follow to another site. */
export function changeLogin(text: string, root: Group, saved: Group | null, logins: Logins, path: Path, next: Value | undefined): string {
  const name = String(path[1])
  const was = ticketsOf(root, name, logins)
  const made = setValue(text, path, next)
  const key = loginKey(path)
  if (key !== 'site') {
    logins.set(name, boundToSite({ ...was, [key === 'token' ? 'token' : 'cloudId']: key === 'token' ? next : words(next) }).login)
    return made
  }
  const others = [...namesOf(saved).map((one) => ticketsOf(saved, one)), ...namesOf(root).filter((one) => one !== name).map((one) => ticketsOf(root, one))]
  const now = withSite(was, words(next), others)
  logins.set(name, now.login)
  const at = (last: string) => ['projects', name, 'tasks', last]
  const withToken = now.token === was.token ? made : setValue(made, at('token'), now.token)
  return now.cloudId === was.cloudId ? withToken : setValue(withToken, at('cloud_id'), now.cloudId || undefined)
}
