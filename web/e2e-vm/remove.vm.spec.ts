import { expect, test } from '@playwright/test'
import { answers, DESKTOP, home, inMachine, SECURE, visitor } from './machine'

test('after a power cut the address and the login are still good', async ({ browser }) => {
  const { context, page } = await visitor(browser, DESKTOP)
  await page.goto(SECURE)
  await expect(home(page)).toBeVisible()
  await context.close()
})

test('without the address its name is turned away, also with a login', async ({ browser }) => {
  inMachine('sessionbay remote off --yes')
  await expect.poll(() => answers(browser, SECURE, DESKTOP), { timeout: 60_000 }).toBe(403)
  expect(inMachine('sessionbay remote status')).not.toContain('sessionbay.test')
})
