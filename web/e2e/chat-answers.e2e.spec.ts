import { expect, test } from '@playwright/test'
import {
  PHONE,
  DEVICES,
  QUESTIONS,
  asksOnScreen,
  chatOfEachTest,
  claudeTalk,
  log,
  needsPermission,
  sessionURL,
  smallTargets,
} from './chat-talk'
import { STORAGE_ENV } from './state'
import { kill, tmux } from './helpers'

// What the agent asks is answered in Chat, by the user and only for what they saw.

for (const [device, options] of DEVICES) {
  test.describe(`answers on a ${device}`, () => {
    // A request of the service worker would pass the test by.
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()

    test('questions are answered where they are asked', async ({ page }, info) => {
      const talk = await claudeTalk()
      talk.user('Refund it')
      talk.agent('I need to know more.\n\n'.repeat(12))
      const answered = await asksOnScreen(talk, { questions: QUESTIONS })
      talk.line('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'AskUserQuestion', input: { questions: QUESTIONS } }])
      await open(page, talk)
      const card = page.getByRole('region', { name: 'Waiting for your choice' })
      await expect(card.getByText('Which way?')).toBeInViewport()
      await expect(page.getByText('Waiting for your answer')).toBeVisible()
      await expect(page.getByRole('textbox', { name: 'Message' })).toHaveCount(0)
      if (device === 'phone') expect(await smallTargets(page)).toEqual([])
      await page.screenshot({ path: info.outputPath('question.png') })
      await card.getByRole('radio', { name: /Left/ }).click()
      await card.getByRole('button', { name: /1 of 3 answered/ }).click()
      await card.getByText('Shop owner').click()
      await card.getByText('Customer', { exact: true }).click()
      await card.getByText('Something else').nth(2).click()
      const own = card.getByRole('textbox', { name: 'Your own answer to: How often?' })
      await expect(own).toBeFocused()
      await own.fill('Twice, at noon')
      // A look at the terminal loses nothing.
      await page.getByRole('button', { name: 'Terminal', exact: true }).first().click()
      await expect(page.locator('.xterm-screen')).toBeVisible()
      await page.getByRole('button', { name: 'Chat', exact: true }).click()
      await expect(own).toHaveValue('Twice, at noon')
      await page.screenshot({ path: info.outputPath('question-filled.png') })
      await card.getByRole('button', { name: 'Send 3 answers' }).click()
      await expect.poll(answered, { timeout: 15_000 }).toEqual([['Left'], ['Customer', 'Shop owner'], ['Twice, at noon']])
      // The agent's screen is no proof.
      await expect(page.getByRole('region', { name: 'Sending your answer' })).toBeVisible()
      talk.entry('user', { content: [{ type: 'tool_result', tool_use_id: 'toolu_1', content: 'ok' }] }, { toolUseResult: { questions: QUESTIONS, answers: { 'Which way?': 'Left', 'Who should hear of it?': 'Customer, Shop owner', 'How often?': 'Twice, at noon' } } })
      await expect(page.locator('[data-asks]')).toHaveCount(0)
      await expect(log(page).getByText('Customer, Shop owner')).toBeVisible()
    })

    test('a question can be left without an answer, and another one gets none', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('Refund it')
      const answered = await asksOnScreen(talk, { questions: QUESTIONS.slice(1, 2) })
      talk.line('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'AskUserQuestion', input: { questions: QUESTIONS.slice(0, 1) } }])
      await open(page, talk)
      const card = page.getByRole('region', { name: 'Waiting for your choice' })
      await card.getByText('The long one').click()
      await card.getByRole('button', { name: 'Send answer' }).click()
      await expect(card.getByRole('alert')).toContainText('not on the agent’s screen now', { timeout: 15_000 })
      expect(answered()).toBeUndefined()
      await expect(card.getByRole('radio', { name: /Right/ })).toBeChecked()
      talk.line('assistant', [{ type: 'tool_use', id: 'toolu_2', name: 'AskUserQuestion', input: { questions: QUESTIONS.slice(1, 2) } }])
      const next = card.filter({ hasText: 'Who should hear of it?' })
      await next.getByRole('button', { name: 'Don’t answer' }).click()
      await expect.poll(answered).toBeNull()
    })

    test('a permission request is answered on its card', async ({ page }, info) => {
      const talk = await claudeTalk()
      talk.user('Clean up')
      const answered = await asksOnScreen(talk, { permission: 'rm -r build' })
      needsPermission(talk)
      await open(page, talk)
      const card = page.getByRole('region', { name: 'Permission request' })
      await expect(card.getByText('Claude needs your permission to use Bash')).toBeVisible({ timeout: 15_000 })
      const screen = card.getByLabel("The agent's screen")
      await expect(screen).toContainText('rm -r build')
      await expect(screen).not.toContainText('an earlier message')
      await expect(card.getByRole('heading', { name: 'Permission request' })).toBeInViewport({ ratio: 1 })
      if (device === 'phone') expect(await smallTargets(page)).toEqual([])
      await expect(card.getByRole('button', { name: 'Cancel' })).toHaveAttribute('aria-disabled', 'false')
      await page.screenshot({ path: info.outputPath('permission.png') })
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true)
      await expect(card.getByText('Esc', { exact: true })).toBeVisible({ visible: device === 'desktop' })
      await page.keyboard.press('ArrowDown')
      expect(answered()).toBeUndefined()
      await card.getByRole('button', { name: '2. Yes, and don\'t ask again' }).click()
      await expect.poll(answered).toBe(2)
      await expect(screen).toHaveCount(0)
      // The marker stays until the agent goes on, and is of a second later than now.
      await page.waitForTimeout(1500)
      talk.agent('Cleaned up')
      await expect(card).toHaveCount(0, { timeout: 15_000 })
      await expect(page.locator('.xterm')).toHaveCount(0)
    })

    test('a tap chooses its line also while the cursor is in a field for text', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('Clean up')
      const answered = await asksOnScreen(talk, { permission: 'make clean' })
      needsPermission(talk)
      await open(page, talk)
      const card = page.getByRole('region', { name: 'Permission request' })
      await expect(card.getByLabel("The agent's screen")).toContainText('make clean', { timeout: 15_000 })
      tmux('send-keys', '-t', talk.tmux, 'Down')
      const screen = () => tmux('capture-pane', '-p', '-t', talk.tmux)
      await expect.poll(screen).toContain("❯ 2. Yes, and don't ask again for: make *")
      // A digit is text there.
      tmux('send-keys', '-t', talk.tmux, '7')
      const no = card.getByRole('button', { name: '3. No' })
      await expect(card.getByRole('button', { name: /make \*7/ })).toBeVisible()
      await expect(no).toHaveAttribute('aria-disabled', 'false')
      await no.click()
      await expect.poll(answered).toBe(3)
    })

    test('the message box is back once the dialog has left the screen', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('Clean up')
      talk.entry('assistant', { stop_reason: 'end_turn', content: [{ type: 'text', text: 'A helper does it' }] })
      await open(page, talk)
      const box = page.getByRole('textbox', { name: 'Message' })
      const send = page.getByRole('button', { name: 'Send', exact: true })
      await expect(box).toBeVisible()
      const card = page.getByRole('region', { name: 'Permission request' })
      for (const [command, key, draft] of [['rm -r build', 'Yes', ''], ['rm -r dist', 'Esc', 'And then'], ['rm -r cache', 'in the terminal', 'And then']]) {
        await box.fill(draft)
        const answered = await asksOnScreen(talk, { permission: command, box: true })
        needsPermission(talk)
        await expect(card.getByLabel("The agent's screen")).toContainText(command, { timeout: 15_000 })
        if (draft) {
          await expect(box).toHaveValue(draft)
          await expect(send).toBeDisabled()
        } else await expect(box).toHaveCount(0)
        if (key === 'Yes') await card.getByRole('button', { name: '1. Yes', exact: true }).click()
        else if (key === 'Esc') await card.getByRole('button', { name: 'Cancel' }).click()
        else tmux('send-keys', '-t', talk.tmux, '3')
        await expect.poll(answered).not.toBeUndefined()
        await expect(card).toHaveCount(0, { timeout: 4_000 })
        await expect(box).toHaveValue(draft)
        if (draft) await expect(send).toBeEnabled()
      }
    })

    test('a dialog that nobody announces is found on the screen', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('Clean up')
      talk.entry('assistant', { stop_reason: 'end_turn', content: [{ type: 'text', text: 'Done' }] })
      await open(page, talk)
      await expect(page.getByRole('textbox', { name: 'Message' })).toBeVisible()
      const answered = await asksOnScreen(talk, { permission: 'rm -r build', box: true })
      const card = page.getByRole('region', { name: 'Waiting on the agent’s screen' })
      await expect(card.getByLabel("The agent's screen")).toContainText('rm -r build', { timeout: 15_000 })
      await expect(page.getByRole('textbox', { name: 'Message' })).toHaveCount(0)
      await expect(card.getByRole('button', { name: '1. Yes', exact: true })).toHaveAttribute('aria-disabled', 'false')
      await card.getByRole('button', { name: '1. Yes', exact: true }).click()
      await expect.poll(answered).toBe(1)
      await expect(card).toHaveCount(0, { timeout: 6_000 })
      await expect(page.getByRole('textbox', { name: 'Message' })).toBeVisible()
    })

    test('no key goes to a dialog that the user has not seen', async ({ page }) => {
      const talk = await claudeTalk()
      talk.user('Clean up')
      const first = await asksOnScreen(talk, { permission: 'rm -r build' })
      needsPermission(talk)
      await open(page, talk)
      const yes = page.getByRole('button', { name: '1. Yes', exact: true })
      await expect(yes).toBeEnabled({ timeout: 15_000 })
      // The page keeps the first dialog while the agent has the next one.
      await page.route(/chat\/screen/, () => {})
      // An earlier look can still be on its way. Once there is a new one, the page ignores it.
      await page.waitForRequest(/chat\/screen/)
      tmux('send-keys', '-t', talk.tmux, '3')
      await expect.poll(first).toBe(3)
      const second = await asksOnScreen(talk, { permission: 'rm -r everything' })
      await yes.click()
      await expect(page.getByText('The screen has changed, so nothing was chosen. Look again.')).toBeVisible()
      expect(second()).toBeUndefined()
    })

    test('a command that is taller than the screen is answered in the terminal', async ({ page }, info) => {
      const talk = await claudeTalk()
      talk.user('Clean up')
      const answered = await asksOnScreen(talk, { permission: Array.from({ length: 90 }, (_, i) => `rm -r part-${i}`).join('\n') })
      needsPermission(talk)
      await open(page, talk)
      const card = page.getByRole('region', { name: 'Permission request' })
      await expect(card.getByText(/Not all of this is on the agent’s screen/)).toBeVisible({ timeout: 15_000 })
      await expect(page.getByRole('button', { name: /Yes/ })).toHaveCount(0)
      await expect(card.getByRole('button', { name: 'Cancel' })).toHaveCount(0)
      await page.screenshot({ path: info.outputPath('permission-cut-off.png') })
      await card.getByRole('button', { name: 'Answer in Terminal' }).click()
      await expect(page.locator('.xterm-screen')).toBeVisible()
      expect(answered()).toBeUndefined()
    })
  })
}

for (const engine of ['webkit', 'chromium'] as const) {
  test(`questions and permissions answer to a finger in ${engine}`, async ({ playwright }) => {
    test.setTimeout(120_000)
    const talk = await claudeTalk()
    talk.user('Refund it')
    const answered = await asksOnScreen(talk, { questions: QUESTIONS.slice(0, 1) })
    talk.line('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'AskUserQuestion', input: { questions: QUESTIONS.slice(0, 1) } }])
    const browser = await playwright[engine].launch()
    try {
      const context = await browser.newContext({ ...PHONE, storageState: process.env[STORAGE_ENV], serviceWorkers: 'block' })
      context.setDefaultTimeout(15_000)
      const page = await context.newPage()
      await page.addInitScript((id) => localStorage.setItem('sessionbay-session-views', JSON.stringify([[id, 'terminal']])), talk.id)
      // As from an alert.
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      const asks = page.locator('[data-asks]')
      await asks.getByText('The long one').tap()
      await expect(asks.getByRole('radio', { name: /Right/ })).toBeChecked()
      await asks.getByText('Something else').tap()
      await expect(asks.getByRole('textbox')).toBeFocused()
      await page.keyboard.type('Around')
      await asks.getByRole('button', { name: 'Send answer' }).tap()
      await expect.poll(answered).toEqual([['Around']])
      talk.entry('user', { content: [{ type: 'tool_result', tool_use_id: 'toolu_1', content: 'ok' }] }, { toolUseResult: { answers: { 'Which way?': 'Around' } } })
      await expect(asks).toHaveCount(0)

      const first = await asksOnScreen(talk, { permission: 'rm -r build' })
      needsPermission(talk)
      const yes = page.getByRole('button', { name: '1. Yes', exact: true })
      await yes.tap()
      await expect.poll(first).toBe(1)
      // The next one is there at once, in the same place.
      const second = await asksOnScreen(talk, { permission: 'rm -r everything' })
      await expect(asks).toContainText('rm -r everything')
      await expect(yes).toHaveAttribute('aria-disabled', 'true')
      const at = (await yes.boundingBox())!
      for (let n = 0; n < 3; n++) await page.touchscreen.tap(at.x + 40, at.y + 10)
      expect(second()).toBeUndefined()
      await asks.getByRole('button', { name: '3. No' }).tap()
      await expect.poll(second).toBe(3)

      // A key that is held repeats. It is one press all the same.
      for (const key of ['Enter', 'Space']) {
        const seen = await asksOnScreen(talk, { permission: `ls ${key}` })
        await expect(asks).toContainText(`ls ${key}`)
        await expect(yes).toHaveAttribute('aria-disabled', 'false')
        await yes.focus()
        await page.keyboard.down(key)
        if (key === 'Space') await page.keyboard.up(key)
        await expect.poll(seen).toBe(1)
        const unseen = await asksOnScreen(talk, { permission: `rm -rf ${key}` })
        await expect(asks).toContainText(`rm -rf ${key}`)
        await yes.focus()
        if (key === 'Space') await page.keyboard.down(key)
        await expect(yes).toHaveAttribute('aria-disabled', 'false')
        for (let n = 0; n < 5; n++) await page.keyboard.down(key)
        await page.keyboard.up(key)
        await page.waitForTimeout(500)
        expect(unseen()).toBeUndefined()
        await page.keyboard.press(key)
        await expect.poll(unseen).toBe(1)
      }
    } finally {
      await browser.close()
      await kill(talk.id)
    }
  })
}
