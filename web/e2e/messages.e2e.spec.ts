import { expect, test } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { DEVICES, capturePane, launch, log, sessionURL, typeIn } from './chat-talk'
import { openSessionList, authenticate, kill, loadState, tmux } from './helpers'

// Messages between sessions, sent with the command line and typed into an agent's input box
// (fake-talk.py's box). A session gets none in its first 15 seconds, and is looked at every 3.
const DELIVERY = { timeout: 40_000 }

const sessionbay = (session: string, ...args: string[]) => {
  const { bin, env } = loadState()
  return cp.execFileSync(bin, args, { env: { ...env, SESSIONBAY_SESSION_ID: session } }).toString().trim()
}

function file(name: string, text: string) {
  const at = path.join(loadState().home, name)
  fs.writeFileSync(at, text)
  return at
}

for (const [device, options] of DEVICES) {
  test.describe(`a message from another session, on a ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })
    test.setTimeout(150_000)

    test('waits while there is a draft, and then arrives as what it is', async ({ page }) => {
      const [from, to] = [await launch('claude'), await launch('claude')]
      try {
        sessionbay(from.id, 'label', 'The planner')
        for (const s of [from, to]) typeIn(s.tmux_session, 'box')
        await expect.poll(() => capturePane(to.tmux_session)).toContain('? for shortcuts')
        tmux('send-keys', '-t', to.tmux_session, '-l', 'my draft')

        const id = sessionbay(from.id, 'send', to.id, file('letter', 'please look\nat two lines'))
        await authenticate(page)
        await openSessionList(page)
        await expect(page.getByRole('main').locator(`[data-session="${to.id}"]`)).toContainText('1 message waits')
        await expect.poll(() => sessionbay(from.id, 'message', 'status', id), DELIVERY).toContain('something is typed in its input box')

        await page.goto(sessionURL(to.id))
        await page.getByRole('button', { name: 'Chat', exact: true }).click()
        await page.getByRole('button', { name: '1 message waits' }).click()
        const list = page.getByRole('list', { name: 'Messages that wait' })
        await expect(list).toContainText('From The planner')
        await list.getByRole('button', { name: 'Show text' }).click()
        await expect(list).toContainText('at two lines')
        await page.keyboard.press('Escape')
        expect(capturePane(to.tmux_session)).not.toContain('please look')

        tmux('send-keys', '-t', to.tmux_session, 'C-u')
        expect(sessionbay(from.id, 'message', 'wait', id)).toContain('delivered')
        const row = log(page).locator('[data-others-message]')
        await expect(row).toContainText('Message from The planner', DELIVERY)
        await expect(row).toContainText('please look')
        await expect(log(page).locator('[data-user-message]')).toHaveCount(0)
        await expect(page.getByRole('button', { name: '1 message waits' })).toHaveCount(0)

        // The sender is told by a message, and nobody is told of that one.
        await page.goto(sessionURL(from.id))
        await page.getByRole('button', { name: 'Chat', exact: true }).click()
        await expect(log(page).locator('[data-others-message]')).toContainText('Message from SessionBay', DELIVERY)
        await expect(log(page).locator('[data-others-message]')).toContainText(id)
      } finally {
        await kill(from.id)
        await kill(to.id)
      }
    })

    test('can be taken back by the user from Terminal', async ({ page }) => {
      const to = await launch('claude')
      try {
        typeIn(to.tmux_session, 'box')
        await expect.poll(() => capturePane(to.tmux_session)).toContain('? for shortcuts')
        tmux('send-keys', '-t', to.tmux_session, '-l', 'my draft')
        const id = sessionbay('', 'send', to.id, file('letter', 'never mind'))
        await page.goto(`${sessionURL(to.id)}?view=terminal`)
        await expect(page.locator('.xterm')).toBeVisible()
        if (device !== 'desktop') await page.getByRole('button', { name: 'Session actions' }).click()
        await page.getByRole('button', { name: '1 message waits' }).click()
        await page.getByRole('button', { name: 'Cancel message' }).click()
        await expect.poll(() => sessionbay('', 'message', 'status', id)).toContain('cancelled')
        const mail = page.getByRole('dialog', { name: 'Messages from other sessions' })
        await expect(mail.getByText('Nothing waits any more.')).toBeVisible()
        expect(capturePane(to.tmux_session)).not.toContain('never mind')
      } finally {
        await kill(to.id)
      }
    })
  })
}

for (const [device, options] of DEVICES) {
  test.describe(`a message that Claude holds back, on a ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })

    // Nobody has written to the first session yet, so it has no conversation.
    for (const [choice, written] of [['Deliver this message to Claude', false], ['Deny — drop it and tell the sender it was declined', true]] as const) {
      test(`is answered in Chat: ${choice}`, async ({ page }) => {
        test.setTimeout(90_000)
        const session = await launch('claude')
        const answers = path.join(loadState().home, 'held-answers')
        fs.rmSync(answers, { force: true })
        try {
          sessionbay(session.id, 'label', 'Holds one')
          typeIn(session.tmux_session, 'box')
          await expect.poll(() => capturePane(session.tmux_session)).toContain('? for shortcuts')
          if (written) typeIn(session.tmux_session, 'hello')
          await page.waitForTimeout(12_000) // its start is over
          tmux('send-keys', '-t', session.tmux_session, 'F12') // the dialog takes the place of the box
          await authenticate(page)
          const needs = page.getByRole('main').getByRole('region', { name: 'Needs you now' })
          const wait = needs.getByRole('link', { name: 'Holds one' })
          await expect(wait).toHaveAccessibleDescription(/message from another Claude session/, { timeout: 15_000 })
          await expect(needs.locator(`[data-session="${session.id}"]`).getByText('Response needed', { exact: true })).toBeVisible()
          await expect(wait).toHaveAttribute('href', /view=chat/)
          await wait.click()
          const card = page.getByRole('region', { name: 'Message from another session' })
          await expect(card).toContainText('hello')
          await page.waitForTimeout(3000)
          expect(fs.existsSync(answers)).toBe(false) // nobody answered it
          await card.getByRole('button', { name: choice }).click()
          await expect.poll(() => (fs.existsSync(answers) ? fs.readFileSync(answers, 'utf8') : '')).toMatch(new RegExp(`^\\S+ ${choice}\\n$`))
          await expect(card).toHaveCount(0)
          await authenticate(page)
          await expect(wait).toHaveCount(0, { timeout: 15_000 })
        } finally {
          await kill(session.id)
        }
      })
    }
  })
}
