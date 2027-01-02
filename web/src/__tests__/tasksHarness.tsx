import { createMemoryHistory, type RouterHistory } from '@tanstack/react-router'
import { TasksPage } from '../routes/pages/TasksPage'
import { renderInRouter } from './renderInRouter'

/** The Tasks page where this history is. */
export const openPageIn = (history: RouterHistory) => ({ ...renderInRouter(TasksPage, '/tasks', '/tasks', history), history })

/** The Tasks page at an address. Gives the history, to go elsewhere. */
export const openPage = (search = '') => openPageIn(createMemoryHistory({ initialEntries: [`/tasks${search}`] }))
