import { expect, test } from '@playwright/test'
import * as cp from 'node:child_process'
import * as path from 'node:path'
import { DEVICES, QUESTIONS, asksOnScreen, capturePane, chatOfEachTest, claudeTalk, sessionURL } from './chat-talk'
import { kill, tmux } from './helpers'
import { SCREENS, SHOTS, start } from './model-talk'
import { STORAGE_ENV, loadState } from './state'

// A terminal that is open somewhere else can be too low for the agent's message box, or for a question.

function openTerminal(session: string, rows: number, cols: number) {
  const { socket, env } = loadState()
  const attach = ['tmux', '-S', socket, 'attach-session', '-t', `=${session}`].map((arg) => `'${arg}'`).join(' ')
  return cp.spawn('script', ['-qec', `stty rows ${rows} cols ${cols}; exec ${attach}`, '/dev/null'], { env: { ...env, TERM: 'xterm-256color' }, stdio: ['pipe', 'ignore', 'ignore'] })
}

for (const [device, options] of DEVICES) {
  test.describe(`a low terminal beside a ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()

    test('long answers arrive, and the terminal has its size again', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('Refund it')
      const answered = await asksOnScreen(talk, { questions: QUESTIONS })
      talk.line('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'AskUserQuestion', input: { questions: QUESTIONS } }])
      const terminal = openTerminal(talk.tmux, 20, 45)
      const size = () => tmux('display-message', '-p', '-t', talk.tmux, '#{window_width}x#{window_height}').trim()
      try {
        await expect.poll(size).toMatch(/^45x(19|20)$/)
        const before = size()
        await open(page, talk)
        const card = page.getByRole('region', { name: 'Waiting for your choice' })
        const long = 'Some made up words of an answer that goes on. '.repeat(14).trim()
        for (const [i, name] of ['Which way?', 'Who should hear of it?', 'How often?'].entries()) {
          await card.getByText('Something else').nth(i).click()
          await card.getByRole('textbox', { name: `Your own answer to: ${name}` }).fill(long)
        }
        await card.getByRole('button', { name: 'Send 3 answers' }).click()
        await expect.poll(answered, { timeout: 20_000 }).toEqual([[long], [long], [long]])
        await expect.poll(size).toBe(before)
      } finally {
        terminal.kill()
      }
    })
  })
}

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

    terminal = openTerminal(talk.tmux, 7, 80)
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
