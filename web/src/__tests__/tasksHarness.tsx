import { TasksPage } from '../routes/pages/TasksPage'
import { renderInRouter } from './renderInRouter'

/** The Tasks page at an address. */
export const openPage = (search = '') => renderInRouter(TasksPage, '/tasks', `/tasks${search}`)
