import { change, get } from './client'
import type { TasksSetup } from './setup'

/** Asks a Python on the daemon's machine, so only for who chose SessionBay Tasks. */
export function getTasksSetup(): Promise<TasksSetup> {
  return get('/setup/tasks')
}

/** Removes the ticket engine. Boards and tickets stay. */
export function uninstallTasks(): Promise<TasksSetup> {
  return change('POST', '/setup/tasks/uninstall')
}

/** Installs the ticket engine. It answers at once, and the install goes on. */
export function installTasks(): Promise<TasksSetup> {
  return change('POST', '/setup/tasks/install')
}
