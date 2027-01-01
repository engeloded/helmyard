import { test, expect } from '@playwright/test'
import { openSessionList, authenticate, daemonApi, kill, launch, loadState, showTerminal } from './helpers'

// The short road of each agent: started, in the list, on its terminal, and resumed after its end.

test('@small the app starts and shows a live terminal of a shell', async ({ page }) => {
  const session = await launch('shell', 'first shell')
  // The terminal adds style elements and draws on a canvas: nothing of it may be refused.
  const refused: string[] = []
  page.on('console', (message) => /content security policy/i.test(message.text()) && refused.push(message.text()))
  await authenticate(page)
  await openSessionList(page)
  await page.locator(`main [data-session="${session.id}"] a`).click()
  await showTerminal(page)
  await page.locator('.xterm-screen').click()
  await page.keyboard.type('echo ran-$((40+2))\n')
  await expect.poll(() => page.evaluate(() => {
    const { buffer, rows } = (window as any).__sessionbayXterm
    return Array.from({ length: rows }, (_, n) => buffer.active.getLine(buffer.active.viewportY + n)?.translateToString(true))
  })).toContain('ran-42')
  expect(refused).toEqual([])
  await kill(session.id)
})

for (const agent of ['claude', 'codex']) {
  test(`@small a ${agent} session is resumed in its conversation after it ended`, async ({ page }) => {
    const session = await launch(agent, `${agent} to resume`)
    const read = () => daemonApi().get<{ session: { session_id: string; resumable: boolean; state: string } }>(`/sessions/${session.id}`)
    // A Codex that was started without a prompt is looked at only by the daemon's next round, every
    // 10 s (reconcileEvery): 3.0 to 9.4 s after the launch in 20 runs, and more on a busy host.
    await expect.poll(async () => (await read()).session.session_id, { timeout: 20_000 }).not.toBe('')
    const conversation = (await read()).session.session_id
    await authenticate(page)
    await page.goto(`${loadState().baseURL}/sessions/${session.id}`)
    await showTerminal(page)
    await kill(session.id)
    await expect(page.getByText(/^This session has ended/)).toBeVisible({ timeout: 25_000 })
    await page.getByRole('button', { name: 'Resume', exact: true }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Resume', exact: true }).click()
    await expect.poll(async () => (await read()).session.state, { timeout: 20_000 }).toBe('running')
    expect((await read()).session.session_id).toBe(conversation)
    await kill(session.id)
  })
}
