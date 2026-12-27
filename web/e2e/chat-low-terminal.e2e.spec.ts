import { expect, test } from '@playwright/test'
import * as cp from 'node:child_process'
import * as path from 'node:path'
import { capturePane, sessionURL } from './chat-talk'
import { kill } from './helpers'
import { SCREENS, SHOTS, start } from './model-talk'
import { STORAGE_ENV, loadState } from './state'

// A terminal that is open somewhere else can be too low for the agent's message box.

test('claude: a terminal that is too low is named, and the text waits for it', async ({ playwright }) => {
  test.setTimeout(90_000)
  const talk = await start('claude')
  const browser = await playwright.webkit.launch()
  let terminal: cp.ChildProcess | undefined
  try {
    const ctx = await browser.newContext({ ...SCREENS.phone, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })
    ctx.setDefaultTimeout(20_000)
    const page = await ctx.newPage()
    // Until the daemon has seen the message box once, the agent counts as starting.
    const looked = page.waitForResponse((r) => r.url().includes('/chat/screen'))
    await page.goto(`${sessionURL(talk.id)}?view=chat`)
    await looked
    const box = page.getByRole('textbox', { name: 'Message' })
    const send = page.getByRole('button', { name: 'Send', exact: true })
    await box.fill('Paint the door')
    await expect(send).toBeEnabled()

    const { socket, env } = loadState()
    const attach = ['tmux', '-S', socket, 'attach-session', '-t', `=${talk.tmux}`].map((arg) => `'${arg}'`).join(' ')
    terminal = cp.spawn('script', ['-qec', `stty rows 7 cols 80; exec ${attach}`, '/dev/null'], { env: { ...env, TERM: 'xterm-256color' }, stdio: ['pipe', 'ignore', 'ignore'] })
    const card = page.getByRole('region', { name: 'The terminal is too low' })
    await expect(card).toContainText('Make that terminal larger or close it.', { timeout: 20_000 })
    await expect(card.getByRole('button')).toHaveText(['Open Terminal'])
    await expect(send).toBeDisabled()
    await expect(box).toHaveValue('Paint the door')
    if (SHOTS) await page.screenshot({ path: path.join(SHOTS, 'low-terminal.png') })

    terminal.kill()
    await expect(card).toHaveCount(0, { timeout: 20_000 })
    await expect(box).toHaveValue('Paint the door')
    await send.tap()
    await expect.poll(() => capturePane(talk.tmux), { timeout: 20_000 }).toContain('Paint the door')
    await expect(box).toHaveValue('')
  } finally {
    terminal?.kill()
    await browser.close()
    await kill(talk.id)
  }
})
