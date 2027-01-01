import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { DEVICES, capturePane, chatOfEachTest, claudeTalk, codexTalk, log, sessionURL, typeIn } from './chat-talk'
import { authenticate, daemonApi, kill, launch, loadState, showTerminal, tmux } from './helpers'

// An agent that asks something before its first conversation, such as whether to trust the folder.
// There is no conversation file then, and nothing but its screen tells that it waits.

const yes = { claude: 'Yes, I trust this folder', codex: 'Trust and continue' }
const message = (page: Page) => page.getByRole('textbox', { name: 'Message' })

for (const [device, options] of DEVICES) {
  test.describe(`a start that waits, on a ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })

    for (const { recipe, title, choice, answer } of [
      { recipe: 'claude-asks-repository', title: 'Trust this repository?', choice: /Yes, I trust this repository/, answer: 'claude Yes, I trust this repository' },
      { recipe: 'codex-asks-limit', title: 'Usage paused', choice: /Go back/, answer: 'codex Go back' },
      { recipe: 'claude-asks-framed', title: 'What should happen next?', choice: /Change settings/, answer: 'claude Change settings' },
      { recipe: 'claude-asks-inline', title: 'What should happen next?', choice: /Change settings/, answer: 'claude Change settings' },
      { recipe: 'claude-asks-account-switch', title: 'This session belongs to another account', choice: /Copy to another account and continue/, answer: 'claude Copy to another account and continue' },
    ]) {
      test(`@small ${recipe} answers ${title} in Chat`, async ({ page }) => {
        const answers = path.join(loadState().home, 'start-answers')
        fs.rmSync(answers, { force: true })
        const session = await launch(recipe, title)
        try {
          await authenticate(page)
          await page.getByRole('region', { name: 'Needs you now' }).getByRole('link', { name: `Open session ${title}`, exact: true }).click()
          const card = log(page).getByRole('region', { name: 'Permission request' })
          await expect(card).toContainText(title)
          if (recipe === 'claude-asks-framed') {
            await expect(card.getByLabel("The agent's screen")).toContainText('Continue using the current settings')
            await expect(card).not.toContainText('The report is long')
          }
          if (recipe === 'claude-asks-inline') {
            await expect(card.getByLabel("The agent's screen")).not.toContainText('A helper is still working in the background')
            await expect(card).not.toContainText('Earlier output was shortened')
          }
          if (recipe === 'codex-asks-limit') await expect(card.getByRole('button', { name: /Keep waiting until the current limit resets/ })).toBeVisible()
          await expect(message(page)).toHaveCount(0)
          expect(fs.existsSync(answers)).toBe(false)
          const option = card.getByRole('button', { name: choice })
          await expect(option).toHaveAttribute('aria-disabled', 'false')
          await option.click()
          await expect.poll(() => fs.existsSync(answers) && fs.readFileSync(answers, 'utf8')).toBe(`${answer}\n`)
          await expect(message(page)).toBeVisible()
          await expect(page.locator('.xterm-screen')).toHaveCount(0)
        } finally {
          await kill(session.id)
        }
      })
    }

    const { open } = chatOfEachTest()
    for (const [agent, layout, talkFor] of [
      ['Claude', 'inline', claudeTalk],
      ['Claude', 'short-caption', claudeTalk],
      ['Codex', 'unframed', codexTalk],
    ] as const) {
      test(`@small answers the ${layout} ${agent} screen choice during a conversation`, async ({ page }, info) => {
        const talk = await talkFor()
        talk.user('Check the report')
        talk.agent('I am checking the report.')
        await open(page, talk)
        await expect(log(page).getByText('I am checking the report.')).toBeVisible()
        const answers = info.outputPath('answer')
        fs.mkdirSync(path.dirname(answers), { recursive: true })
        typeIn(talk.tmux, `choice ${answers} ${layout}`)
        const screen = log(page).getByRole('group', { name: "The agent's screen" })
        await expect(screen).toContainText('What should happen next?')
        if (layout === 'inline') await expect(screen).not.toContainText('A helper is still working in the background')
        if (layout === 'short-caption') await expect(screen).toContainText('Continue using the current setti…')
        await expect(screen).not.toContainText('The report is long')
        expect(await daemonApi().get<{ start: boolean }>(`/sessions/${talk.id}/chat/screen`)).toMatchObject({ start: false })
        const choice = screen.getByRole('button', { name: agent === 'Claude' ? '3. Change settings' : 'Change settings', exact: true })
        await expect(choice).toHaveAttribute('aria-disabled', 'false')
        await choice.click()
        await expect.poll(() => fs.existsSync(answers) && fs.readFileSync(answers, 'utf8')).toBe('Change settings')
        await expect(message(page)).toBeVisible()
        await expect(page.locator('.xterm-screen')).toHaveCount(0)
      })
    }

    for (const agent of ['claude', 'codex'] as const) {
      for (const where of ['Chat', 'Terminal']) {
        test(`@small ${agent} is listed, needs the user and is answered in ${where}`, async ({ page }) => {
          const answers = path.join(loadState().home, 'start-answers')
          fs.rmSync(answers, { force: true })
          const session = await launch(`${agent}-asks`, `${agent} at its start`)
          try {
            await authenticate(page)
            await expect(page.locator(`main a[href="/sessions/${session.id}"]`).first()).toBeVisible()
            const wait = page.getByRole('main').getByRole('region', { name: 'Needs you now' }).getByRole('link', { name: `${agent} at its start` })
            await expect(wait).toHaveAccessibleDescription(/trust this folder\?/, { timeout: 15_000 })
            await wait.click()
            await expect(page).toHaveURL(sessionURL(session.id))
            const card = log(page).getByRole('region', { name: 'Permission request' })
            await expect(card).toContainText(`Folder: ${loadState().work}`)
            const { session: row } = await daemonApi().get<{ session: { state: string } }>(`/sessions/${session.id}`)
            expect(row.state).toBe('running')
            // Nothing is answered by itself, and nothing can be sent meanwhile.
            await expect(message(page)).toHaveCount(0)
            await page.waitForTimeout(3000)
            expect(capturePane(session.tmux_session)).toContain('rust this folder')
            expect(fs.existsSync(answers)).toBe(false)

            if (where === 'Chat') {
              await card.getByRole('button', { name: new RegExp(yes[agent]) }).click()
            } else {
              await showTerminal(page)
              tmux('send-keys', '-t', session.tmux_session, 'yes', 'Enter')
              await page.getByRole('button', { name: 'Chat', exact: true }).click()
            }
            await expect.poll(() => fs.existsSync(answers) && fs.readFileSync(answers, 'utf8')).toBe(`${agent} ${where === 'Chat' ? yes[agent] : 'yes'}\n`)

            // The agent is ready: the first message goes to it from here.
            await message(page).fill('hello')
            await page.getByRole('button', { name: 'Send' }).click({ timeout: 20_000 })
            await expect(log(page).getByText(/You wrote 5 characters/)).toBeVisible({ timeout: 20_000 })
            await authenticate(page)
            await expect(wait).toHaveCount(0)
          } finally {
            await kill(session.id)
          }
        })
      }
    }
  })
}
