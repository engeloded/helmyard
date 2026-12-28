import { expect, test } from '@playwright/test'
import { answers, DESKTOP, home, PHONE, PLAIN, SECURE, visitor } from './machine'

test('after a boot nobody logged in at the machine: the address and the login are still good', async ({ browser }) => {
  const { context, page } = await visitor(browser, DESKTOP)
  await page.goto(SECURE)
  await expect(home(page)).toBeVisible()
  await context.close()
  expect(await answers(browser, `${PLAIN}/login`)).toBe('nothing')

  const ended = await visitor(browser, PHONE)
  await ended.page.goto(SECURE)
  await expect(ended.page).toHaveURL(`${SECURE}/login`)
  await ended.context.close()
})
