import { test, expect } from '@playwright/test'
import { authenticate, loadState } from './helpers'

// Only the content scrolls. Something positioned inside a long list, outside a positioned scroll
// area, would lengthen the whole page by the height of the content.

test('a long list does not scroll the page past its end', async ({ page }) => {
  const items = Array.from({ length: 60 }, (_, i) => ({
    id: `s${i}`, name: `chat ${i}`, agent: 'claude', harness: 'claude', permission_mode: 'ask', cwd: '/w', state: 'dead',
    tmux_session: '', attach_command: '', session_id: `s${i}`, agent_exited: false, resumable: false, group_key: 'folder:/w',
    created_at: '2026-01-01T00:00:00Z', updated_at: '2026-01-01T00:00:00Z',
  }))
  await page.route(/\/api\/sessions\?/, (route) => route.fulfill({ json: { items, page: 1, limit: 100, total: 60, groups: {} } }))
  await authenticate(page)
  await page.goto(loadState().baseURL + '/history?show=ended')
  await expect(page.getByRole('link', { name: /chat 59/ })).toBeAttached()

  const longer = await page.evaluate(() => {
    const found: string[] = []
    for (let box = document.getElementById('main-content')?.parentElement; box; box = box.parentElement) {
      if (box.scrollHeight > box.clientHeight) found.push(`${box.tagName}: ${box.scrollHeight} > ${box.clientHeight}`)
    }
    return found
  })
  expect(longer).toEqual([])
})
