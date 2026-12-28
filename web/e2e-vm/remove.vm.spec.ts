import { expect, test } from '@playwright/test'
import { answers, DESKTOP, inMachine, SECURE } from './machine'

test('without the address its name is turned away, also with a login', async ({ browser }) => {
  expect(await answers(browser, SECURE, DESKTOP)).toBe(200)
  inMachine('helmyard remote off --yes')
  await expect.poll(() => answers(browser, SECURE, DESKTOP), { timeout: 60_000 }).toBeGreaterThanOrEqual(400)
  expect(inMachine('helmyard remote status')).not.toContain('helmyard.test')
})
