import { change, get, sessionPath } from './client'
import { APIError } from './types'

export interface SessionPull {
  url?: string
  source?: 'manual' | 'transcript' | 'unavailable' | 'checking'
  ambiguous?: boolean
}

export async function getSessionPull(id: string): Promise<SessionPull | null> {
  try {
    return await get(`${sessionPath(id)}/git/pull`)
  } catch (error) {
    // A connected server from before this route still serves the rest of the Git panel.
    if (error instanceof APIError && (error.body.reason === 'not_forwarded' || (error.status === 404 && error.message === 'there is no such route'))) return null
    throw error
  }
}

export const setSessionPull = (id: string, url: string): Promise<SessionPull> => change('PUT', `${sessionPath(id)}/git/pull`, { url })
export const removeSessionPull = (id: string): Promise<SessionPull> => change('DELETE', `${sessionPath(id)}/git/pull`)
