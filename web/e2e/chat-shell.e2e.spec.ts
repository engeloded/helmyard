import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { SCREENS, SHOTS, start } from './model-talk'
import { sessionURL } from './chat-talk'
import { kill, tmux } from './helpers'
import { STORAGE_ENV } from './state'

// A line that begins with "!" runs in a shell, as in the agent's terminal. The stand-in for the agent
// really runs it, and notes each run.

for (const agent of ['claude', 'codex'] as const) {
  for (const [screen, engine] of [['phone', 'webkit'], ['phone', 'chromium'], ['desktop', 'chromium']] as const) {
    test(`${agent}: a command runs from the message box on a ${screen} in ${engine}`, async ({ playwright }) => {
      test.setTimeout(240_000)
      const talk = await start(agent)
      const ran = () => (fs.existsSync(`${talk.file}.ran`) ? fs.readFileSync(`${talk.file}.ran`, 'utf8').trim().split('\n').map((line) => JSON.parse(line)) : [])
      const browser = await playwright[engine].launch()
      try {
        const ctx = await browser.newContext({ ...SCREENS[screen], serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })
        ctx.setDefaultTimeout(20_000)
        const page = await ctx.newPage()
        await page.goto(`${sessionURL(talk.id)}?view=chat`)
        const box = page.getByRole('textbox', { name: 'Message' })
        const button = (name: string) => page.getByRole('button', { name, exact: true })
        const press = (what: ReturnType<Page['getByRole']>) => (screen === 'phone' ? what.tap() : what.click())
        const sign = page.getByText('Runs as a command in the session’s folder')
        const log = page.getByRole('log')
        const output = page.getByRole('region', { name: 'Output of your command' })
        const shot = async (what: string) => {
          if (SHOTS) await page.screenshot({ path: path.join(SHOTS, `shell-${agent}-${screen}-${engine}-${what}.png`) })
        }
        const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= document.documentElement.clientWidth)

        // The box says it before anything is sent.
        await box.fill('echo hi')
        await expect(sign).toHaveCount(0)
        await expect(button('Send')).toBeVisible()
        await box.fill('!for n in $(seq 40); do echo "bike $n <ok>"; done')
        await expect(sign).toBeVisible()
        await expect(button('Send')).toHaveCount(0)
        const { height } = (await button('Run').boundingBox())!
        expect(height).toBeGreaterThanOrEqual(36)
        await shot('sign')
        await press(button('Run'))
        await expect(log.getByText('! for n in $(seq 40)')).toBeVisible()
        await expect(output).toContainText('bike 40 <ok>')
        await expect(output).not.toContainText('bike 7 <ok>')
        await expect(output.getByRole('button', { name: 'Copy this output' })).toBeVisible()
        await expect(page.getByRole('status', { name: 'Your command runs' })).toHaveCount(0)
        await press(output.getByRole('button', { name: 'Show all 40 lines' }))
        await expect(output).toContainText('bike 7 <ok>')
        await shot('output')
        expect(await fits()).toBe(true)

        await box.fill('!echo "no such bike" >&2; exit 3')
        await press(button('Run'))
        await expect(output.last()).toContainText('no such bike')
        await expect(output.last()).toContainText(agent === 'codex' ? 'Failed with exit code 3' : 'Failed')
        await shot('failed')

        // With a space before it, it is a message.
        await box.fill(' !echo no')
        await expect(sign).toHaveCount(0)
        await press(button('Send'))
        await expect(log.getByText('Answer to !echo no')).toBeVisible()
        expect(ran()).toHaveLength(2)

        // One that hangs shows, has the next one wait, and ends with Stop. That one does not run then.
        await box.fill('!sleep 600')
        await press(button('Run'))
        const running = page.getByRole('status', { name: 'Your command runs' })
        await expect(running).toContainText('!sleep 600')
        await box.fill('!echo later')
        await press(button('Run'))
        const waiting = page.getByRole('status', { name: 'Your command waits' })
        await expect(waiting).toContainText('!echo later')
        await expect(waiting).toContainText('Runs when the agent is done.')
        await expect(running).toBeVisible()
        await shot('runs')
        expect(await fits()).toBe(true)
        await page.waitForTimeout(6000) // it does not go by itself
        await expect(running).toBeVisible()
        await press(button('Stop'))
        await expect(running).toHaveCount(0)
        await expect(page.getByText('Your command was stopped.')).toBeVisible()
        await expect(button('Stop')).toHaveCount(0)
        await expect(box).toHaveValue('!echo later')
        await shot('stopped')
        await press(button('Run'))
        await expect(output.last()).toContainText('later')
        expect(ran()).toEqual([expect.stringContaining('seq 40'), expect.stringContaining('exit 3'), 'sleep 600', 'echo later'])

        // While the agent works a command waits, on every page that is open.
        const cancel = 'Cancel this command'
        const work = async (seconds: number) => {
          await box.fill(`work ${seconds}`)
          await press(button('Send'))
          await expect(button('Stop')).toBeVisible()
        }
        await work(600)
        await box.fill('!echo waited')
        await press(button('Run'))
        await expect(waiting).toContainText('!echo waited')
        await expect(box).toHaveValue('')
        await shot('waits')
        const elsewhere = await browser.newContext({ ...SCREENS.desktop, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })
        const other = await elsewhere.newPage()
        await other.goto(`${sessionURL(talk.id)}?view=chat`)
        const waitingThere = other.getByRole('status', { name: 'Your command waits' })
        await expect(waitingThere).toContainText('!echo waited')
        await other.getByRole('button', { name: cancel }).click()
        await expect(waitingThere).toHaveCount(0)
        await expect(waiting).toHaveCount(0)
        await expect(box).toHaveValue('!echo waited')
        await expect(other.getByRole('textbox', { name: 'Message' })).toHaveValue('!echo waited')
        await elsewhere.close()

        // Stop ends the turn, and the command is back in the box.
        await press(button('Run'))
        await expect(waiting).toBeVisible()
        await press(button('Stop'))
        await expect(waiting).toHaveCount(0)
        await expect(button('Stop')).toHaveCount(0)
        await expect(box).toHaveValue('!echo waited')
        await page.waitForTimeout(5000)
        expect(ran()).toHaveLength(4)

        // It runs once when the turn is over, also when the page was loaded again meanwhile.
        await work(12)
        await box.fill('!echo waited')
        await press(button('Run'))
        await expect(waiting).toBeVisible()
        await page.reload()
        await expect(waiting).toContainText('!echo waited')
        await expect(output.last()).toContainText('waited', { timeout: 40_000 })
        await expect(waiting).toHaveCount(0)
        expect(ran().slice(4)).toEqual(['echo waited'])

        // A text in the terminal's box is the user's: the command waits for that too.
        await work(6)
        await box.fill('!echo after mine')
        await press(button('Run'))
        const type = (...keys: string[]) => tmux('send-keys', '-t', talk.tmux, ...keys)
        type('mine')
        await expect(waiting).toContainText('Runs when the message box in Terminal is empty.', { timeout: 30_000 })
        await shot('waits-for-terminal')
        expect(tmux('capture-pane', '-p', '-t', talk.tmux)).toMatch(/\n[❯›] mine\s*\n─/)
        type('C-u')
        await expect(output.last()).toContainText('after mine', { timeout: 30_000 })
        expect(ran().slice(5)).toEqual(['echo after mine'])

        // What cannot be read back in full does not run, and neither does the message after it.
        const long = `!echo ${'bike '.repeat(220)}`.trim()
        await box.fill(long)
        await press(button('Run'))
        await expect(page.getByText('Nothing ran: SessionBay could not read the whole line back')).toBeVisible({ timeout: 30_000 })
        await expect(box).toHaveValue(long)
        await shot('too-long')
        expect(tmux('capture-pane', '-p', '-t', talk.tmux)).toMatch(/\n[❯›]\s*\n─/)
        await box.fill('touch it')
        await press(button('Send'))
        await expect(log.getByText('Answer to touch it')).toBeVisible()
        expect(ran()).toHaveLength(6)
      } finally {
        await browser.close()
        await kill(talk.id)
      }
    })
  }
}
