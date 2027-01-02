import { createMemoryHistory } from '@tanstack/react-router'
import { TasksPage } from '../routes/pages/TasksPage'
import { renderInRouter } from './renderInRouter'

/** The Tasks page at an address. Gives the history, to go elsewhere. */
export const openPage = (search = '') => {
  const history = createMemoryHistory({ initialEntries: [`/tasks${search}`] })
  return { ...renderInRouter(TasksPage, '/tasks', `/tasks${search}`, history), history }
}
