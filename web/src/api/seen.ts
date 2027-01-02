import { call, sessionPath } from './client'

function markTurn(ref: string, key: string, action: 'seen' | 'unread') {
  return call(`${sessionPath(ref)}/${action}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ key }),
  })
}

/** Acknowledges the finished turn shown on the page. */
export async function markSeen(ref: string, key: string): Promise<void> {
  await markTurn(ref, key, 'seen')
}

/** Puts a previously read turn back in Finished. */
export async function markUnread(ref: string, key: string): Promise<void> {
  await markTurn(ref, key, 'unread')
}
